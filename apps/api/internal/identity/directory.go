package identity

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

type PatientDirectoryItem struct {
	ID        string `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Mobile    string `json:"mobile"`
	Blocked   bool   `json:"blocked"`
}

type PatientDirectoryPage struct {
	Items      []PatientDirectoryItem `json:"items"`
	NextCursor string                 `json:"next_cursor,omitempty"`
}

func (s *Service) FindPatients(ctx context.Context, session, search, cursor string, limit int) (PatientDirectoryPage, error) {
	actor, err := s.AuthorizeStaff(ctx, session, PatientReadBase)
	if err != nil {
		return PatientDirectoryPage{}, err
	}
	search = strings.TrimSpace(search)
	if limit < 1 || limit > 100 || utf8.RuneCountInString(search) > 80 || strings.ContainsFunc(search, unicode.IsControl) {
		return PatientDirectoryPage{}, ErrInvalid
	}
	mobile := canonicalDigits(search)
	if normalized, err := NormalizeMobile(search); err == nil {
		mobile = normalized
	}
	after, err := s.directoryAfter(actor.ID, search, cursor)
	if err != nil {
		return PatientDirectoryPage{}, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id,first_name,last_name,mobile,blocked
		FROM patients
		WHERE id>$1 AND (
			$2='' OR strpos(lower(first_name || ' ' || last_name),lower($2))>0 OR strpos(mobile,$3)>0
		)
		ORDER BY id LIMIT $4`, after, search, mobile, limit+1)
	if err != nil {
		return PatientDirectoryPage{}, err
	}
	defer rows.Close()
	result := PatientDirectoryPage{Items: make([]PatientDirectoryItem, 0, limit)}
	for rows.Next() {
		var item PatientDirectoryItem
		if err := rows.Scan(&item.ID, &item.FirstName, &item.LastName, &item.Mobile, &item.Blocked); err != nil {
			return PatientDirectoryPage{}, err
		}
		if len(result.Items) == limit {
			last := result.Items[limit-1].ID
			result.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(last + "." + s.digest("directory-cursor", actor.ID, search, last)))
			break
		}
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}

func (s *Service) directoryAfter(actor, search, cursor string) (string, error) {
	if cursor == "" {
		return "00000000-0000-0000-0000-000000000000", nil
	}
	if len(cursor) > 160 {
		return "", ErrInvalid
	}
	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	after, signature, ok := strings.Cut(string(decoded), ".")
	if err != nil || !ok || !ValidID(after) ||
		subtle.ConstantTimeCompare([]byte(signature), []byte(s.digest("directory-cursor", actor, search, after))) != 1 {
		return "", ErrInvalid
	}
	return after, nil
}

func (s *Service) PatientDirectoryRecord(ctx context.Context, session, id string) (PatientDirectoryItem, error) {
	if !ValidID(id) {
		return PatientDirectoryItem{}, ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PatientDirectoryItem{}, err
	}
	defer tx.Rollback()
	actor, err := s.lockStaffSession(ctx, tx, session, PatientReadBase)
	if err != nil {
		return PatientDirectoryItem{}, err
	}

	var item PatientDirectoryItem
	err = tx.QueryRowContext(ctx, `SELECT id,first_name,last_name,mobile,blocked FROM patients WHERE id=$1`, id).
		Scan(&item.ID, &item.FirstName, &item.LastName, &item.Mobile, &item.Blocked)
	if errors.Is(err, sql.ErrNoRows) {
		return PatientDirectoryItem{}, ErrNotFound
	}
	if err != nil {
		return PatientDirectoryItem{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO patient_staff_activity(patient_id,actor_id,actor_role,section,action)
		VALUES($1,$2,$3,'patient','record_viewed')`, id, actor.ID, actor.Role); err != nil {
		return PatientDirectoryItem{}, err
	}
	return item, tx.Commit()
}
