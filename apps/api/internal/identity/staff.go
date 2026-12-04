package identity

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/argon2"
)

const StaffSessionTTL = 12 * time.Hour

type Role string

const (
	Doctor     Role = "doctor"
	Assistant  Role = "assistant"
	Secretary  Role = "secretary"
	Superadmin Role = "superadmin"
)

type Staff struct {
	ID                     string `json:"id"`
	Username               string `json:"username"`
	Role                   Role   `json:"role"`
	Enabled                bool   `json:"enabled"`
	DoctorDisplayName      string `json:"doctor_display_name,omitempty"`
	DisplayName            string `json:"display_name,omitempty"`
	ProfileComplete        bool   `json:"profile_complete"`
	ProfileRequired        bool   `json:"profile_required"`
	PasswordChangeRequired bool   `json:"password_change_required,omitempty"`
}

const staffColumns = `id,username,role,enabled,COALESCE(display_name,''),profile_complete,
	(onboarding_required AND role<>'superadmin' AND NOT profile_complete),password_change_required`
const staffSessionSQL = `SELECT a.* FROM staff_accounts a JOIN staff_sessions s ON a.id=s.staff_id
	WHERE s.token_hash=$1 AND s.revoked_at IS NULL AND s.expires_at>now() AND a.enabled`

type staffScanner interface{ Scan(...any) error }

func (account *Staff) scan(row staffScanner) error {
	err := row.Scan(&account.ID, &account.Username, &account.Role, &account.Enabled, &account.DisplayName,
		&account.ProfileComplete, &account.ProfileRequired, &account.PasswordChangeRequired)
	if account.Role == Doctor {
		account.DoctorDisplayName = account.DisplayName
	}
	return err
}

func (account Staff) setupRequired() bool {
	return account.PasswordChangeRequired || account.ProfileRequired
}

var (
	ErrForbidden     = errors.New("forbidden")
	ErrNotFound      = errors.New("not_found")
	ErrStaffConflict = errors.New("account_conflict")
	usernamePattern  = regexp.MustCompile(`^[a-z0-9._-]{3,48}$`)
	uuidPattern      = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	passwordSlots    = make(chan struct{}, 4)
)

func ValidID(id string) bool { return uuidPattern.MatchString(id) }

func (role Role) Valid() bool {
	switch role {
	case Doctor, Assistant, Secretary, Superadmin:
		return true
	default:
		return false
	}
}

func normalizeUsername(username string) string { return strings.ToLower(strings.TrimSpace(username)) }

const passwordVersion = byte(1)

func derivePassword(ctx context.Context, password string, salt []byte) ([]byte, error) {
	select {
	case passwordSlots <- struct{}{}:
		defer func() { <-passwordSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32), nil
}

func hashPassword(ctx context.Context, password string) ([]byte, error) {
	if len(password) < 12 || len(password) > 256 {
		return nil, ErrInvalid
	}
	return encodePassword(ctx, password)
}

func encodePassword(ctx context.Context, password string) ([]byte, error) {
	salt := randomBytes(16)
	hash, err := derivePassword(ctx, password, salt)
	if err != nil {
		return nil, err
	}
	return append(append([]byte{passwordVersion}, salt...), hash...), nil
}

func matchesPassword(ctx context.Context, password string, hash []byte) (bool, error) {
	if len(hash) != 49 || hash[0] != passwordVersion {
		return false, nil
	}
	candidate, err := derivePassword(ctx, password, hash[1:17])
	return subtle.ConstantTimeCompare(candidate, hash[17:]) == 1, err
}

func (s *Service) StaffLogin(ctx context.Context, username, password, previous, ip string) (Staff, string, error) {
	username = normalizeUsername(username)
	if !usernamePattern.MatchString(username) || len(password) == 0 || len(password) > 256 {
		return Staff{}, "", ErrUnauthenticated
	}
	if err := s.limit(ctx, "staff-login-ip", ip, 60, 15*time.Minute); err != nil {
		return Staff{}, "", err
	}
	if err := s.limit(ctx, "staff-login-account", username, 5, 15*time.Minute); err != nil {
		return Staff{}, "", err
	}

	var account Staff
	var hash []byte
	err := s.db.QueryRowContext(ctx, `SELECT id, username, role, enabled, password_hash FROM staff_accounts WHERE username = $1`, username).
		Scan(&account.ID, &account.Username, &account.Role, &account.Enabled, &hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Staff{}, "", err
	}
	found := err == nil && len(hash) == 49 && hash[0] == passwordVersion
	if !found {
		hash = append([]byte{passwordVersion}, []byte(s.digest("missing-staff-password"))[:48]...)
	}
	valid, err := matchesPassword(ctx, password, hash)
	if err != nil {
		return Staff{}, "", err
	}
	if !valid || !found || !account.Enabled {
		_, err := s.db.ExecContext(ctx, `INSERT INTO staff_security_events (action) VALUES ('login_failed')`)
		if err != nil {
			return Staff{}, "", err
		}
		return Staff{}, "", ErrUnauthenticated
	}

	session := token()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Staff{}, "", err
	}
	defer tx.Rollback()
	var currentHash []byte
	err = tx.QueryRowContext(ctx, `SELECT password_hash FROM staff_accounts WHERE id = $1 FOR UPDATE`, account.ID).Scan(&currentHash)
	if err != nil {
		return Staff{}, "", err
	}
	if err := account.scan(tx.QueryRowContext(ctx, `SELECT `+staffColumns+` FROM staff_accounts WHERE id=$1`, account.ID)); err != nil {
		return Staff{}, "", err
	}
	if !account.Enabled || account.Username != username || !bytes.Equal(hash, currentHash) {
		return Staff{}, "", ErrUnauthenticated
	}
	if ValidToken(previous) {
		if _, err := tx.ExecContext(ctx, `UPDATE staff_sessions SET revoked_at = now() WHERE token_hash = $1 AND revoked_at IS NULL`, sessionHash(previous)); err != nil {
			return Staff{}, "", err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO staff_sessions (staff_id, token_hash, expires_at) VALUES ($1,$2,$3)`,
		account.ID, sessionHash(session), time.Now().Add(StaffSessionTTL)); err != nil {
		return Staff{}, "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO staff_security_events (actor_id, action) VALUES ($1, 'login_succeeded')`, account.ID); err != nil {
		return Staff{}, "", err
	}
	if err := tx.Commit(); err != nil {
		return Staff{}, "", err
	}
	return account, session, nil
}

func (s *Service) StaffSession(ctx context.Context, session string) (Staff, error) {
	account, err := s.StaffSetupSession(ctx, session)
	if err == nil && account.setupRequired() {
		return Staff{}, ErrStaffSetupRequired
	}
	return account, err
}

// StaffSetupSession is for session status and account setup endpoints only.
func (s *Service) StaffSetupSession(ctx context.Context, session string) (Staff, error) {
	return staffAccountForSession(ctx, s.db, session, "")
}

func staffAccountForSession(ctx context.Context, db querier, session, lock string) (Staff, error) {
	if !ValidToken(session) {
		return Staff{}, ErrUnauthenticated
	}
	var account Staff
	err := account.scan(db.QueryRowContext(ctx, `SELECT `+staffColumns+` FROM (`+staffSessionSQL+lock+`) account`, sessionHash(session)))
	if errors.Is(err, sql.ErrNoRows) {
		return Staff{}, ErrUnauthenticated
	}
	return account, err
}

func (s *Service) StaffLogout(ctx context.Context, session string) error {
	_, err := s.db.ExecContext(ctx, `WITH revoked AS (
		UPDATE staff_sessions SET revoked_at = now() WHERE token_hash = $1 AND revoked_at IS NULL RETURNING staff_id
	) INSERT INTO staff_security_events (actor_id, action) SELECT staff_id, 'logout' FROM revoked`, sessionHash(session))
	return err
}

func BootstrapStaff(ctx context.Context, db *sql.DB, username, password string) error {
	return bootstrapStaff(ctx, db, username, password, false)
}

func BootstrapProductionStaff(ctx context.Context, db *sql.DB, username, password string) error {
	return bootstrapStaff(ctx, db, username, password, true)
}

func bootstrapStaff(ctx context.Context, db *sql.DB, username, password string, requireChange bool) error {
	username = normalizeUsername(username)
	if !usernamePattern.MatchString(username) {
		return ErrInvalid
	}
	hash, err := hashPassword(ctx, password)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `LOCK TABLE staff_accounts IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `WITH created AS (
		INSERT INTO staff_accounts (username,password_hash,role,password_change_required)
		SELECT $1,$2,'superadmin',$3 WHERE NOT EXISTS (SELECT 1 FROM staff_accounts)
		RETURNING id
	) INSERT INTO staff_security_events (target_id,action) SELECT id,'superadmin_bootstrapped' FROM created`, username, hash, requireChange)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return ErrStaffConflict
	}
	return tx.Commit()
}

type StaffAccountInput struct {
	Username          string `json:"username"`
	Password          string `json:"password"`
	Role              Role   `json:"role"`
	DoctorDisplayName string `json:"doctor_display_name,omitempty"`
}

type StaffAccountUpdate struct {
	Username          *string `json:"username"`
	Role              *Role   `json:"role"`
	Enabled           *bool   `json:"enabled"`
	Password          *string `json:"password"`
	DoctorDisplayName *string `json:"doctor_display_name"`
}

type StaffAccountPage struct {
	Items     []Staff `json:"items"`
	NextAfter string  `json:"next_after,omitempty"`
}

type StaffAccountFilters struct {
	Search, After, Role, Status, Profile string
}

func (s *Service) StaffAccounts(ctx context.Context, session string, filters StaffAccountFilters) (StaffAccountPage, error) {
	if _, err := s.AuthorizeStaff(ctx, session, StaffManage); err != nil {
		return StaffAccountPage{}, err
	}
	search := strings.TrimSpace(filters.Search)
	if utf8.RuneCountInString(search) > 120 || strings.ContainsRune(search, 0) ||
		(filters.After != "" && !usernamePattern.MatchString(filters.After)) ||
		(filters.Role != "" && !Role(filters.Role).Valid()) ||
		(filters.Status != "" && filters.Status != "active" && filters.Status != "inactive") ||
		(filters.Profile != "" && filters.Profile != "complete" && filters.Profile != "incomplete") {
		return StaffAccountPage{}, ErrInvalid
	}
	const pageSize = 25
	rows, err := s.db.QueryContext(ctx, `SELECT `+staffColumns+` FROM staff_accounts WHERE username>$2
		AND ($1='' OR position(lower($1) in username)>0 OR position(lower($1) in lower(display_name))>0)
		AND ($3='' OR role=$3) AND ($4='' OR enabled=($4='active'))
		AND ($5='' OR profile_complete=($5='complete'))
		ORDER BY username LIMIT $6`, search, filters.After, filters.Role, filters.Status, filters.Profile, pageSize+1)
	if err != nil {
		return StaffAccountPage{}, err
	}
	defer rows.Close()
	page := StaffAccountPage{Items: []Staff{}}
	for rows.Next() {
		var member Staff
		if err := member.scan(rows); err != nil {
			return StaffAccountPage{}, err
		}
		if len(page.Items) == pageSize {
			page.NextAfter = page.Items[pageSize-1].Username
			break
		}
		page.Items = append(page.Items, member)
	}
	return page, rows.Err()
}

func (s *Service) staffAdministration(ctx context.Context, session string) (*sql.Tx, string, error) {
	if !ValidToken(session) {
		return nil, "", ErrUnauthenticated
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", err
	}
	// Serialize staff account changes so admins acting on each other cannot deadlock.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(734199611)`); err != nil {
		tx.Rollback()
		return nil, "", err
	}
	actor, err := staffAccountForSession(ctx, tx, session, " FOR UPDATE OF a,s")
	if err == nil && !actor.Allows(StaffManage) {
		err = ErrForbidden
	}
	if err != nil {
		tx.Rollback()
		return nil, "", err
	}
	return tx, actor.ID, nil
}

func (s *Service) CreateStaff(ctx context.Context, session string, input StaffAccountInput) (Staff, error) {
	username := normalizeUsername(input.Username)
	displayName := strings.TrimSpace(input.DoctorDisplayName)
	if !usernamePattern.MatchString(username) || !input.Role.Valid() ||
		displayName != "" && (input.Role != Doctor || utf8.RuneCountInString(displayName) > 120 || strings.EqualFold(displayName, username)) {
		return Staff{}, ErrInvalid
	}
	hash, err := hashPassword(ctx, input.Password)
	if err != nil {
		return Staff{}, err
	}
	tx, actor, err := s.staffAdministration(ctx, session)
	if err != nil {
		return Staff{}, err
	}
	defer tx.Rollback()
	var account Staff
	err = account.scan(tx.QueryRowContext(ctx, `INSERT INTO staff_accounts (username,password_hash,role,display_name)
		VALUES ($1,$2,$3,NULLIF($4,'')) RETURNING `+staffColumns, username, hash, input.Role, displayName))
	if err != nil {
		return Staff{}, staffWriteError(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO staff_security_events (actor_id,target_id,action) VALUES ($1,$2,'account_created')`, actor, account.ID); err != nil {
		return Staff{}, err
	}
	return account, tx.Commit()
}

func (s *Service) UpdateStaff(ctx context.Context, session, id string, input StaffAccountUpdate) (Staff, error) {
	if !ValidID(id) || (input.Enabled == nil && input.Password == nil && input.DoctorDisplayName == nil &&
		input.Username == nil && input.Role == nil) {
		return Staff{}, ErrInvalid
	}
	if input.Username != nil {
		name := normalizeUsername(*input.Username)
		if !usernamePattern.MatchString(name) {
			return Staff{}, ErrInvalid
		}
		input.Username = &name
	}
	if input.Role != nil && !input.Role.Valid() {
		return Staff{}, ErrInvalid
	}
	var hash []byte
	if input.Password != nil {
		var err error
		hash, err = hashPassword(ctx, *input.Password)
		if err != nil {
			return Staff{}, err
		}
	}
	tx, actor, err := s.staffAdministration(ctx, session)
	if err != nil {
		return Staff{}, err
	}
	defer tx.Rollback()
	var previous Staff
	err = previous.scan(tx.QueryRowContext(ctx, `SELECT `+staffColumns+` FROM staff_accounts WHERE id=$1 FOR UPDATE`, id))
	if err != nil {
		return Staff{}, staffWriteError(err)
	}
	roleChanged := input.Role != nil && *input.Role != previous.Role
	if id == actor && (input.Enabled != nil && !*input.Enabled || roleChanged) {
		return Staff{}, ErrStaffConflict
	}
	role, username := previous.Role, previous.Username
	if input.Role != nil {
		role = *input.Role
	}
	if input.Username != nil {
		username = *input.Username
	}
	displayName := previous.DisplayName
	if input.DoctorDisplayName != nil {
		displayName = strings.TrimSpace(*input.DoctorDisplayName)
		if role != Doctor || !validProfileText(displayName, 120) {
			return Staff{}, ErrInvalid
		}
	}
	var account Staff
	err = account.scan(tx.QueryRowContext(ctx, `UPDATE staff_accounts SET enabled=coalesce($2,enabled),
		password_hash=coalesce($3,password_hash), display_name=NULLIF($4,''), username=$5, role=$6,
		onboarding_required=onboarding_required OR $7
		WHERE id=$1 RETURNING `+staffColumns, id, input.Enabled, hash, displayName, username, role, roleChanged))
	if err != nil {
		return Staff{}, staffWriteError(err)
	}
	if !account.Enabled || input.Password != nil || roleChanged || account.Username != previous.Username {
		if err := revokeStaffSessions(ctx, tx, id); err != nil {
			return Staff{}, err
		}
	}
	actions := []string{"account_updated"}
	if account.Username != previous.Username {
		actions = append(actions, "username_changed")
	}
	if input.Password != nil {
		actions = append(actions, "password_reset")
	}
	if roleChanged {
		actions = append(actions, "role_changed")
	}
	if account.DisplayName != previous.DisplayName {
		actions = append(actions, "display_name_changed")
	}
	if err := auditStaff(ctx, tx, actor, id, actions); err != nil {
		return Staff{}, err
	}
	return account, tx.Commit()
}

func staffWriteError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	var constraint *pgconn.PgError
	if errors.As(err, &constraint) {
		switch {
		case constraint.Code == "23505":
			return ErrStaffConflict
		case constraint.ConstraintName == "staff_display_name":
			return ErrInvalid
		}
	}
	return err
}

func auditStaff(ctx context.Context, tx *sql.Tx, actor, target string, actions []string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO staff_security_events (actor_id,target_id,action)
		SELECT $1,$2,unnest($3::text[])`, actor, target, actions)
	return err
}

func revokeStaffSessions(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `UPDATE staff_sessions SET revoked_at=now() WHERE staff_id=$1 AND revoked_at IS NULL`, id)
	return err
}
