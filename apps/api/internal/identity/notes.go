package identity

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Note struct {
	ID             string    `json:"id"`
	AuthorID       string    `json:"author_id"`
	AuthorUsername string    `json:"author_username"`
	Text           string    `json:"text"`
	CreatedAt      time.Time `json:"created_at"`
	Version        int64     `json:"version"`
}

type NoteEdit struct {
	Text    string `json:"text"`
	Version int64  `json:"version"`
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
	rows, err := s.db.QueryContext(ctx, `SELECT n.id,n.author_id,a.username,n.body,n.created_at,n.version
		FROM patient_internal_notes n JOIN staff_accounts a ON a.id=n.author_id WHERE n.patient_id=$1
		AND n.body IS NOT NULL
		AND ($2::timestamptz IS NULL OR (n.created_at,n.id)<($2,$3::uuid))
		ORDER BY n.created_at DESC,n.id DESC LIMIT $4`, id, anchor, after, pageSize+1)
	if err != nil {
		return NotePage{}, err
	}
	defer rows.Close()

	result := NotePage{Items: make([]Note, 0, pageSize)}
	for rows.Next() {
		var item Note
		if err := rows.Scan(&item.ID, &item.AuthorID, &item.AuthorUsername, &item.Text, &item.CreatedAt, &item.Version); err != nil {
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

func validNoteText(text string) bool {
	n := utf8.RuneCountInString(text)
	return n >= 1 && n <= 4000 && !strings.ContainsFunc(text, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
	})
}

func (s *Service) CreatePatientNote(ctx context.Context, session, id, key, text string) (Note, error) {
	if !ValidID(id) {
		return Note{}, ErrNotFound
	}
	text = strings.TrimSpace(text)
	if !validNoteText(text) {
		return Note{}, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Note{}, err
	}
	defer tx.Rollback()
	actor, err := s.LockStaffSession(ctx, tx, session, NoteCreate)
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
	var body sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT id,body,created_at,version,payload_digest FROM patient_internal_notes
		WHERE patient_id=$1 AND author_id=$2 AND key_digest=$3`, patient, actor.ID, keyDigest).
		Scan(&item.ID, &body, &item.CreatedAt, &item.Version, &prior)
	if err != nil {
		return Note{}, err
	}
	if prior != payload {
		return Note{}, ErrConflict
	}
	if !body.Valid {
		return Note{}, ErrNotFound
	}
	item.Text = body.String
	item.CreatedAt = item.CreatedAt.UTC()
	return item, tx.Commit()
}

func (s *Service) EditPatientNote(ctx context.Context, session, patientID, noteID, key string, input NoteEdit) (Note, error) {
	text := strings.TrimSpace(input.Text)
	if !validNoteText(text) {
		return Note{}, ErrInvalid
	}
	return s.changePatientNote(ctx, session, patientID, noteID, key, input.Version, &text)
}

func (s *Service) DeletePatientNote(ctx context.Context, session, patientID, noteID, key string, version int64) error {
	_, err := s.changePatientNote(ctx, session, patientID, noteID, key, version, nil)
	return err
}

func (s *Service) changePatientNote(ctx context.Context, session, patientID, noteID, key string, version int64, text *string) (Note, error) {
	if !ValidID(patientID) || !ValidID(noteID) {
		return Note{}, ErrNotFound
	}
	if version < 1 {
		return Note{}, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Note{}, err
	}
	defer tx.Rollback()
	actor, err := s.LockStaffSession(ctx, tx, session, NoteManage)
	if err != nil {
		return Note{}, err
	}

	item := Note{ID: noteID}
	var active bool
	err = tx.QueryRowContext(ctx, `SELECT n.author_id,a.username,n.body IS NOT NULL,n.created_at,n.version
		FROM patient_internal_notes n JOIN staff_accounts a ON a.id=n.author_id
		WHERE n.patient_id=$1 AND n.id=$2 FOR UPDATE OF n`, patientID, noteID).
		Scan(&item.AuthorID, &item.AuthorUsername, &active, &item.CreatedAt, &item.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return Note{}, ErrNotFound
	}
	if err != nil {
		return Note{}, err
	}
	item.CreatedAt = item.CreatedAt.UTC()

	operation := "Delete"
	if text != nil {
		operation = "Edit"
		item.Text = *text
	}
	keyDigest := s.digest("patient-note-command-key", actor.ID, key)
	payload := s.digest("patient-note-command-payload", operation, strconv.FormatInt(version, 10), item.Text)
	if _, err := tx.ExecContext(ctx, `DELETE FROM patient_internal_note_commands WHERE note_id=$1 AND expires_at<=now()`, noteID); err != nil {
		return Note{}, err
	}
	var storedDigest string
	var resultingVersion int64
	err = tx.QueryRowContext(ctx, `SELECT payload_digest,resulting_version FROM patient_internal_note_commands WHERE note_id=$1 AND key_digest=$2`,
		noteID, keyDigest).Scan(&storedDigest, &resultingVersion)
	if err == nil {
		if storedDigest != payload {
			return Note{}, ErrConflict
		}
		if text != nil {
			if !active {
				return Note{}, ErrNotFound
			}
			if item.Version != resultingVersion {
				return Note{}, ErrStaleVersion
			}
		}
		return item, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Note{}, err
	}
	if !active {
		return Note{}, ErrNotFound
	}
	if item.Version != version {
		return Note{}, ErrStaleVersion
	}

	err = tx.QueryRowContext(ctx, `UPDATE patient_internal_notes SET body=$2,version=version+1 WHERE id=$1 RETURNING version`,
		noteID, text).Scan(&item.Version)
	if err != nil {
		return Note{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO patient_internal_note_audit(operation,actor_id) VALUES($1,$2)`,
		operation, actor.ID); err != nil {
		return Note{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO patient_internal_note_commands(note_id,key_digest,payload_digest,resulting_version,expires_at)
		VALUES($1,$2,$3,$4,now()+interval '24 hours')`, noteID, keyDigest, payload, item.Version); err != nil {
		return Note{}, err
	}
	return item, tx.Commit()
}
