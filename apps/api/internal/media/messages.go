package media

import (
	"context"
	"database/sql"

	"bita.invalid/clinic/api/internal/identity"
)

// ValidateAttachmentIDs validates the ordered list before starting a domain write.
func ValidateAttachmentIDs(ids []string) error {
	if len(ids) > maxAttachments {
		return identity.ErrInvalid
	}
	unique := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !identity.ValidID(id) || unique[id] {
			return identity.ErrInvalid
		}
		unique[id] = true
	}
	return nil
}

// LinkMessage runs in the message transaction after the caller has locked the
// patient and authorized the sender. A failure rolls back the whole message.
func LinkMessage(ctx context.Context, tx *sql.Tx, patientID, conversationID, messageID, realm, uploaderID string, ids []string) error {
	for index, id := range ids {
		result, err := tx.ExecContext(ctx, `INSERT INTO message_attachments
			(patient_id,conversation_id,message_id,attachment_id,position)
			SELECT patient_id,conversation_id,$1,id,$2 FROM attachments
			WHERE id=$3 AND patient_id=$4 AND conversation_id=$5 AND uploader_realm=$6 AND uploader_id=$7
			AND upload_purpose='message' AND content_type IS NOT NULL AND expires_at>clock_timestamp()
			ON CONFLICT (attachment_id) DO NOTHING`, messageID, index+1, id, patientID, conversationID, realm, uploaderID)
		if err != nil {
			return err
		}
		inserted, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if inserted != 1 {
			return ErrNotReady
		}
	}
	return nil
}

func MessageAttachments(ctx context.Context, db rowQuerier, conversationID string, messageIDs []string) (map[string][]Attachment, error) {
	result := make(map[string][]Attachment)
	if len(messageIDs) == 0 {
		return result, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT l.message_id, a.id, a.filename, a.content_type, a.byte_size, COALESCE(a.voice_duration_ms,0)
		FROM message_attachments l JOIN attachments a ON a.id=l.attachment_id
		WHERE l.conversation_id=$1 AND l.message_id=ANY($2::uuid[]) ORDER BY l.message_id,l.position`,
		conversationID, messageIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var messageID string
		var file Attachment
		if err := rows.Scan(&messageID, &file.ID, &file.Filename, &file.ContentType, &file.ByteSize, &file.DurationMS); err != nil {
			return nil, err
		}
		result[messageID] = append(result[messageID], file)
	}
	return result, rows.Err()
}
