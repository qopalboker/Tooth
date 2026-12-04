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
	ID                string `json:"id"`
	Username          string `json:"username"`
	Role              Role   `json:"role"`
	Enabled           bool   `json:"enabled"`
	DoctorDisplayName string `json:"doctor_display_name,omitempty"`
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
	salt := randomBytes(16)
	hash, err := derivePassword(ctx, password, salt)
	if err != nil {
		return nil, err
	}
	return append(append([]byte{passwordVersion}, salt...), hash...), nil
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
	candidate, err := derivePassword(ctx, password, hash[1:17])
	if err != nil {
		return Staff{}, "", err
	}
	if subtle.ConstantTimeCompare(candidate, hash[17:]) != 1 || !found || !account.Enabled {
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
	err = tx.QueryRowContext(ctx, `SELECT username, role, enabled, password_hash FROM staff_accounts WHERE id = $1 FOR UPDATE`, account.ID).
		Scan(&account.Username, &account.Role, &account.Enabled, &currentHash)
	if err != nil {
		return Staff{}, "", err
	}
	if !account.Enabled || !bytes.Equal(hash, currentHash) {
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
	if !ValidToken(session) {
		return Staff{}, ErrUnauthenticated
	}
	var account Staff
	err := s.db.QueryRowContext(ctx, `SELECT a.id, a.username, a.role, a.enabled FROM staff_accounts a
		JOIN staff_sessions s ON s.staff_id = a.id WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > now() AND a.enabled`,
		sessionHash(session)).Scan(&account.ID, &account.Username, &account.Role, &account.Enabled)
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
	result, err := tx.ExecContext(ctx, `INSERT INTO staff_accounts (username, password_hash, role)
		SELECT $1,$2,'superadmin' WHERE NOT EXISTS (SELECT 1 FROM staff_accounts)`, username, hash)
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
	Enabled           *bool   `json:"enabled"`
	Password          *string `json:"password"`
	DoctorDisplayName *string `json:"doctor_display_name"`
}

type StaffAccountPage struct {
	Items     []Staff `json:"items"`
	NextAfter string  `json:"next_after,omitempty"`
}

func (s *Service) StaffAccounts(ctx context.Context, session, search, after string) (StaffAccountPage, error) {
	if _, err := s.AuthorizeStaff(ctx, session, StaffManage); err != nil {
		return StaffAccountPage{}, err
	}
	search = strings.TrimSpace(search)
	if utf8.RuneCountInString(search) > 120 || strings.ContainsRune(search, 0) ||
		(after != "" && !usernamePattern.MatchString(after)) {
		return StaffAccountPage{}, ErrInvalid
	}
	const pageSize = 25
	rows, err := s.db.QueryContext(ctx, `SELECT id,username,role,enabled,COALESCE(doctor_display_name,'')
		FROM staff_accounts WHERE username>$2
		AND ($1='' OR position(lower($1) in username)>0 OR position(lower($1) in lower(doctor_display_name))>0)
		ORDER BY username LIMIT $3`, search, after, pageSize+1)
	if err != nil {
		return StaffAccountPage{}, err
	}
	defer rows.Close()
	page := StaffAccountPage{Items: []Staff{}}
	for rows.Next() {
		var member Staff
		if err := rows.Scan(&member.ID, &member.Username, &member.Role, &member.Enabled, &member.DoctorDisplayName); err != nil {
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
	var actor string
	err = tx.QueryRowContext(ctx, `SELECT a.id FROM staff_accounts a JOIN staff_sessions s ON a.id=s.staff_id
		WHERE s.token_hash=$1 AND s.revoked_at IS NULL AND s.expires_at>now() AND a.enabled AND a.role='superadmin'
		FOR UPDATE OF a,s`, sessionHash(session)).Scan(&actor)
	if err != nil {
		tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return nil, "", ErrForbidden
		}
		return nil, "", err
	}
	return tx, actor, nil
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
	account := Staff{Username: username, Role: input.Role, Enabled: true, DoctorDisplayName: displayName}
	err = tx.QueryRowContext(ctx, `INSERT INTO staff_accounts (username,password_hash,role,doctor_display_name)
		VALUES ($1,$2,$3,NULLIF($4,'')) RETURNING id`, username, hash, input.Role, displayName).Scan(&account.ID)
	if err != nil {
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "23505" {
			return Staff{}, ErrStaffConflict
		}
		return Staff{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO staff_security_events (actor_id,target_id,action) VALUES ($1,$2,'account_created')`, actor, account.ID); err != nil {
		return Staff{}, err
	}
	return account, tx.Commit()
}

func (s *Service) UpdateStaff(ctx context.Context, session, id string, input StaffAccountUpdate) (Staff, error) {
	if !ValidID(id) || (input.Enabled == nil && input.Password == nil && input.DoctorDisplayName == nil) {
		return Staff{}, ErrInvalid
	}
	var hash []byte
	var err error
	if input.Password != nil {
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
	if id == actor && input.Enabled != nil && !*input.Enabled {
		return Staff{}, ErrStaffConflict
	}
	var displayName *string
	if input.DoctorDisplayName != nil {
		name := strings.TrimSpace(*input.DoctorDisplayName)
		if utf8.RuneCountInString(name) > 120 {
			return Staff{}, ErrInvalid
		}
		displayName = &name
	}
	var account Staff
	err = tx.QueryRowContext(ctx, `UPDATE staff_accounts SET enabled=coalesce($2,enabled),
		password_hash=coalesce($3,password_hash), doctor_display_name=CASE WHEN $4::text IS NULL
			THEN doctor_display_name ELSE NULLIF($4,'') END
		WHERE id=$1 RETURNING id,username,role,enabled,COALESCE(doctor_display_name,'')`,
		id, input.Enabled, hash, displayName).
		Scan(&account.ID, &account.Username, &account.Role, &account.Enabled, &account.DoctorDisplayName)
	var constraint *pgconn.PgError
	if errors.As(err, &constraint) && constraint.Code == "23514" && constraint.ConstraintName == "staff_doctor_display_name" {
		return Staff{}, ErrInvalid
	}
	if errors.Is(err, sql.ErrNoRows) {
		return Staff{}, ErrNotFound
	}
	if err != nil {
		return Staff{}, err
	}
	if !account.Enabled || input.Password != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE staff_sessions SET revoked_at=now() WHERE staff_id=$1 AND revoked_at IS NULL`, id); err != nil {
			return Staff{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO staff_security_events (actor_id,target_id,action) VALUES ($1,$2,'account_updated')`, actor, id); err != nil {
		return Staff{}, err
	}
	return account, tx.Commit()
}
