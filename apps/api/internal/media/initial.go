package media

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"bita.invalid/clinic/api/internal/identity"
)

type Attachment struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversation_id,omitempty"`
	Filename       string `json:"filename"`
	ContentType    string `json:"content_type"`
	ByteSize       int64  `json:"byte_size"`
	DurationMS     int    `json:"duration_ms,omitempty"`
}

type Attachments struct {
	Items      []Attachment `json:"items"`
	NextCursor string       `json:"next_cursor,omitempty"`
}

type rowQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func listInitial(ctx context.Context, db rowQuerier, id string) (Attachments, error) {
	rows, err := db.QueryContext(ctx, `SELECT a.id,a.filename,a.content_type,a.byte_size
		FROM consultation_attachments l JOIN attachments a ON a.id=l.attachment_id
		WHERE l.conversation_id=$1 ORDER BY l.position`, id)
	if err != nil {
		return Attachments{}, err
	}
	defer rows.Close()
	result := Attachments{Items: []Attachment{}}
	for rows.Next() {
		var item Attachment
		if err := rows.Scan(&item.ID, &item.Filename, &item.ContentType, &item.ByteSize); err != nil {
			return Attachments{}, err
		}
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}

func (s *Service) LinkInitial(ctx context.Context, actor Actor, id, key string, attachmentIDs []string) (Attachments, error) {
	if actor.Realm != "patient" {
		return Attachments{}, identity.ErrForbidden
	}
	if len(attachmentIDs) == 0 {
		return Attachments{}, identity.ErrInvalid
	}
	if err := ValidateAttachmentIDs(attachmentIDs); err != nil {
		return Attachments{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Attachments{}, err
	}
	defer tx.Rollback()
	_, patientID, err := s.writeScope(ctx, tx, actor, id, "initial")
	if err != nil {
		return Attachments{}, err
	}
	var created bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM consultation_submissions
		WHERE patient_id=$1 AND conversation_id=$2 AND request_key=$3 AND outcome='created')`,
		patientID, id, key).Scan(&created)
	if err != nil {
		return Attachments{}, err
	}
	if !created {
		return Attachments{}, identity.ErrNotFound
	}
	existing, err := listInitial(ctx, tx, id)
	if err != nil {
		return Attachments{}, err
	}
	if len(existing.Items) != 0 {
		ids := make([]string, len(existing.Items))
		for i, item := range existing.Items {
			ids[i] = item.ID
		}
		if !slices.Equal(ids, attachmentIDs) {
			return Attachments{}, identity.ErrConflict
		}
		return existing, tx.Commit()
	}

	for index, attachmentID := range attachmentIDs {
		result, err := tx.ExecContext(ctx, `INSERT INTO consultation_attachments
			(patient_id,conversation_id,attachment_id,position)
			SELECT patient_id,conversation_id,id,$4 FROM attachments
			WHERE id=$1 AND patient_id=$2 AND conversation_id=$3 AND uploader_realm='patient'
			AND uploader_id=$2 AND upload_purpose='initial' AND content_type IS NOT NULL AND expires_at>clock_timestamp()`,
			attachmentID, patientID, id, index+1)
		if err != nil {
			return Attachments{}, err
		}
		inserted, err := result.RowsAffected()
		if err != nil {
			return Attachments{}, err
		}
		if inserted != 1 {
			return Attachments{}, ErrNotReady
		}
	}
	attachments, err := listInitial(ctx, tx, id)
	if err != nil {
		return Attachments{}, err
	}
	return attachments, tx.Commit()
}

type readActor struct {
	patientID string
	staff     identity.Staff
}

func (s *Service) reader(ctx context.Context, actor Actor, capability identity.Capability) (readActor, error) {
	switch actor.Realm {
	case "patient":
		patient, err := s.accounts.PatientSession(ctx, actor.Session)
		return readActor{patientID: patient.ID}, err
	case "staff":
		staff, err := s.accounts.AuthorizeStaff(ctx, actor.Session, capability)
		return readActor{staff: staff}, err
	default:
		return readActor{}, identity.ErrForbidden
	}
}

func (s *Service) ListInitial(ctx context.Context, actor Actor, id string) (Attachments, error) {
	reader, err := s.reader(ctx, actor, identity.ConversationRead)
	if err != nil {
		return Attachments{}, err
	}
	if !identity.ValidID(id) {
		return Attachments{}, identity.ErrNotFound
	}
	var exists bool
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM conversations
		WHERE id=$1 AND ($2='' OR patient_id=NULLIF($2,'')::uuid))`, id, reader.patientID).Scan(&exists)
	if err != nil {
		return Attachments{}, err
	}
	if !exists {
		return Attachments{}, identity.ErrNotFound
	}
	return listInitial(ctx, s.db, id)
}

func (s *Service) ListPatientRecord(ctx context.Context, actor Actor, patientID, cursor string) (Attachments, error) {
	if actor.Realm != "staff" {
		return Attachments{}, identity.ErrForbidden
	}
	reader, err := s.reader(ctx, actor, identity.AttachmentRead)
	if err != nil {
		return Attachments{}, err
	}
	if !identity.ValidID(patientID) {
		return Attachments{}, identity.ErrNotFound
	}
	if cursor != "" && !identity.ValidID(cursor) {
		return Attachments{}, identity.ErrInvalid
	}
	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM patients WHERE id=$1)`, patientID).Scan(&exists); err != nil {
		return Attachments{}, err
	}
	if !exists {
		return Attachments{}, identity.ErrNotFound
	}
	const pageSize = 25
	rows, err := s.db.QueryContext(ctx, `SELECT a.id,a.conversation_id,a.filename,a.content_type,a.byte_size,COALESCE(a.voice_duration_ms,0)
		FROM attachments a JOIN linked_chat_attachments l ON a.id=l.attachment_id
		WHERE a.patient_id=$1 AND (a.voice_duration_ms IS NULL OR $4)
		AND ($2='' OR (a.created_at,a.id)<(SELECT created_at,id FROM attachments
			WHERE patient_id=$1 AND id=NULLIF($2,'')::uuid))
		ORDER BY a.created_at DESC,a.id DESC LIMIT $3`, patientID, cursor, pageSize+1, reader.staff.Allows(identity.ConversationRead))
	if err != nil {
		return Attachments{}, err
	}
	defer rows.Close()
	result := Attachments{Items: []Attachment{}}
	for rows.Next() {
		var item Attachment
		if err := rows.Scan(&item.ID, &item.ConversationID, &item.Filename, &item.ContentType, &item.ByteSize, &item.DurationMS); err != nil {
			return Attachments{}, err
		}
		if len(result.Items) == pageSize {
			result.NextCursor = result.Items[len(result.Items)-1].ID
			break
		}
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return identity.ErrNotFound
	}
	return err
}
