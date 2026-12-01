package identity

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var ErrPolicyPending = errors.New("policy_pending")

type Note struct {
	ID             string    `json:"id"`
	AuthorID       string    `json:"author_id"`
	AuthorUsername string    `json:"author_username"`
	Text           string    `json:"text"`
	CreatedAt      time.Time `json:"created_at"`
}

type NotePage struct {
	Items      []Note `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
}

func (s *Service) PatientNotes(ctx context.Context, session, id, cursor string) (NotePage, error) {
	if _, err := s.AuthorizeStaff(ctx, session, NoteRead); err != nil {
		return NotePage{}, err
	}
	if !ValidID(id) {
		return NotePage{}, ErrNotFound
	}
	if _, err := readAccountState(ctx, s.db, id, false); err != nil {
		return NotePage{}, err
	}
	var anchor *time.Time
	var after *string
	if cursor != "" {
		if !ValidID(cursor) {
			return NotePage{}, ErrInvalid
		}
		var at time.Time
		err := s.db.QueryRowContext(ctx, `SELECT created_at FROM patient_internal_notes WHERE patient_id=$1 AND id=$2`, id, cursor).Scan(&at)
		if errors.Is(err, sql.ErrNoRows) {
			return NotePage{}, ErrInvalid
		}
		if err != nil {
			return NotePage{}, err
		}
		anchor, after = &at, &cursor
	}
	const pageSize = 25
	rows, err := s.db.QueryContext(ctx, `SELECT n.id,n.author_id,a.username,n.body,n.created_at
		FROM patient_internal_notes n JOIN staff_accounts a ON a.id=n.author_id WHERE n.patient_id=$1
		AND ($2::timestamptz IS NULL OR (n.created_at,n.id)<($2,$3::uuid))
		ORDER BY n.created_at DESC,n.id DESC LIMIT $4`, id, anchor, after, pageSize+1)
	if err != nil {
		return NotePage{}, err
	}
	defer rows.Close()

	result := NotePage{Items: make([]Note, 0, pageSize)}
	for rows.Next() {
		var item Note
		if err := rows.Scan(&item.ID, &item.AuthorID, &item.AuthorUsername, &item.Text, &item.CreatedAt); err != nil {
			return NotePage{}, err
		}
		if len(result.Items) == pageSize {
			result.NextCursor = result.Items[pageSize-1].ID
			break
		}
		item.CreatedAt = item.CreatedAt.UTC()
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}

func (s *Service) CreatePatientNote(ctx context.Context, session, id, key, text string) (Note, error) {
	if !ValidID(id) {
		return Note{}, ErrNotFound
	}
	text = strings.TrimSpace(text)
	if n := utf8.RuneCountInString(text); n < 1 || n > 4000 || strings.ContainsFunc(text, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
	}) {
		return Note{}, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Note{}, err
	}
	defer tx.Rollback()
	actor, err := s.lockStaffSession(ctx, tx, session, NoteCreate)
	if err != nil {
		return Note{}, err
	}

	var patient string
	err = tx.QueryRowContext(ctx, `SELECT id FROM patients WHERE id=$1 FOR KEY SHARE`, id).Scan(&patient)
	if errors.Is(err, sql.ErrNoRows) {
		return Note{}, ErrNotFound
	}
	if err != nil {
		return Note{}, err
	}
	keyDigest := s.digest("patient-note-key", key)
	payload := s.digest("patient-note-payload", text)
	if _, err := tx.ExecContext(ctx, `INSERT INTO patient_internal_notes(patient_id,author_id,body,key_digest,payload_digest)
		VALUES($1,$2,$3,$4,$5) ON CONFLICT (patient_id,author_id,key_digest) DO NOTHING`, patient, actor.ID, text, keyDigest, payload); err != nil {
		return Note{}, err
	}

	item := Note{AuthorID: actor.ID, AuthorUsername: actor.Username}
	var prior string
	err = tx.QueryRowContext(ctx, `SELECT id,body,created_at,payload_digest FROM patient_internal_notes
		WHERE patient_id=$1 AND author_id=$2 AND key_digest=$3`, patient, actor.ID, keyDigest).Scan(&item.ID, &item.Text, &item.CreatedAt, &prior)
	if err != nil {
		return Note{}, err
	}
	if prior != payload {
		return Note{}, ErrConflict
	}
	item.CreatedAt = item.CreatedAt.UTC()
	return item, tx.Commit()
}
