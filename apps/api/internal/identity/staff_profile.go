package identity

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var ErrStaffSetupRequired = errors.New("staff_setup_required")

type StaffProfile struct {
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	DisplayName  string `json:"display_name"`
	ContactEmail string `json:"contact_email"`
	Specialty    string `json:"specialty"`
	Complete     bool   `json:"profile_complete"`
}

type StaffProfileInput struct {
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	DisplayName  string `json:"display_name"`
	ContactEmail string `json:"contact_email"`
	Specialty    string `json:"specialty"`
	Finish       bool   `json:"finish"`
}

func validProfileText(text string, maxRunes int) bool {
	return utf8.RuneCountInString(text) <= maxRunes && !strings.ContainsFunc(text, unicode.IsControl)
}

func staffProfile(ctx context.Context, db querier, account Staff) (StaffProfile, error) {
	profile := StaffProfile{DisplayName: account.DisplayName, Complete: account.ProfileComplete}
	err := db.QueryRowContext(ctx, `SELECT first_name,last_name,contact_email,CASE WHEN role='doctor' THEN specialty ELSE '' END
		FROM staff_accounts WHERE id=$1`, account.ID).Scan(&profile.FirstName, &profile.LastName, &profile.ContactEmail, &profile.Specialty)
	return profile, err
}

func (s *Service) StaffProfile(ctx context.Context, session string) (StaffProfile, error) {
	account, err := s.StaffSetupSession(ctx, session)
	if err != nil {
		return StaffProfile{}, err
	}
	if account.PasswordChangeRequired {
		return StaffProfile{}, ErrStaffSetupRequired
	}
	return staffProfile(ctx, s.db, account)
}

func (s *Service) SaveStaffProfile(ctx context.Context, session string, input StaffProfileInput) (StaffProfile, error) {
	input.FirstName = strings.TrimSpace(input.FirstName)
	input.LastName = strings.TrimSpace(input.LastName)
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	input.ContactEmail = strings.TrimSpace(input.ContactEmail)
	input.Specialty = strings.TrimSpace(input.Specialty)
	if !validProfileText(input.FirstName, 80) || !validProfileText(input.LastName, 80) ||
		!validProfileText(input.DisplayName, 120) || !validProfileText(input.Specialty, 120) {
		return StaffProfile{}, ErrInvalid
	}
	if input.ContactEmail != "" {
		address, err := mail.ParseAddress(input.ContactEmail)
		if len(input.ContactEmail) > 254 || err != nil || address.Address != input.ContactEmail {
			return StaffProfile{}, ErrInvalid
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return StaffProfile{}, err
	}
	defer tx.Rollback()
	account, err := staffAccountForSession(ctx, tx, session, " FOR UPDATE OF a,s")
	if err != nil {
		return StaffProfile{}, err
	}
	if account.PasswordChangeRequired {
		return StaffProfile{}, ErrStaffSetupRequired
	}
	if input.Specialty != "" && account.Role != Doctor {
		return StaffProfile{}, ErrInvalid
	}
	var complete bool
	err = tx.QueryRowContext(ctx, `UPDATE staff_accounts SET first_name=$2,last_name=$3,display_name=NULLIF($4,''),
		contact_email=$5,specialty=CASE WHEN role='doctor' THEN $6 ELSE specialty END
		WHERE id=$1 RETURNING profile_complete`, account.ID, input.FirstName, input.LastName,
		input.DisplayName, input.ContactEmail, input.Specialty).Scan(&complete)
	if err != nil {
		return StaffProfile{}, staffWriteError(err)
	}
	if (input.Finish || account.ProfileComplete) && !complete {
		return StaffProfile{}, ErrInvalid
	}
	actions := []string{"profile_updated"}
	if account.DisplayName != input.DisplayName {
		actions = append(actions, "display_name_changed")
	}
	if err := auditStaff(ctx, tx, account.ID, account.ID, actions); err != nil {
		return StaffProfile{}, err
	}
	return StaffProfile{FirstName: input.FirstName, LastName: input.LastName, DisplayName: input.DisplayName,
		ContactEmail: input.ContactEmail, Specialty: input.Specialty, Complete: complete}, tx.Commit()
}

func (s *Service) ChangeStaffPassword(ctx context.Context, session, current, next, ip string) (string, error) {
	if !ValidToken(session) {
		return "", ErrUnauthenticated
	}
	if len(current) == 0 || len(current) > 256 || current == next || len(next) < 12 || len(next) > 256 {
		return "", ErrInvalid
	}
	account, err := s.StaffSetupSession(ctx, session)
	if err != nil {
		return "", err
	}
	if err := s.limit(ctx, "staff-password-ip", ip, 60, 15*time.Minute); err != nil {
		return "", err
	}
	if err := s.limit(ctx, "staff-password-account", account.ID, 5, 15*time.Minute); err != nil {
		return "", err
	}
	var stored []byte
	if err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM staff_accounts WHERE id=$1`, account.ID).Scan(&stored); err != nil {
		return "", err
	}
	valid, err := matchesPassword(ctx, current, stored)
	if err != nil {
		return "", err
	}
	if !valid {
		return "", ErrInvalid
	}
	hash, err := hashPassword(ctx, next)
	if err != nil {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	account, err = staffAccountForSession(ctx, tx, session, " FOR UPDATE OF a,s")
	if err != nil {
		return "", err
	}
	result, err := tx.ExecContext(ctx, `UPDATE staff_accounts SET password_hash=$2,password_change_required=false
		WHERE id=$1 AND password_hash=$3`, account.ID, hash, stored)
	if err != nil {
		return "", err
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		return "", ErrStaffConflict
	}
	if err := revokeStaffSessions(ctx, tx, account.ID); err != nil {
		return "", err
	}
	replacement := token()
	if _, err := tx.ExecContext(ctx, `INSERT INTO staff_sessions (staff_id,token_hash,expires_at) VALUES ($1,$2,$3)`,
		account.ID, sessionHash(replacement), time.Now().Add(StaffSessionTTL)); err != nil {
		return "", err
	}
	if err := auditStaff(ctx, tx, account.ID, account.ID, []string{"password_changed"}); err != nil {
		return "", err
	}
	return replacement, tx.Commit()
}
