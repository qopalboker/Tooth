package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"bita.invalid/clinic/api/internal/identity"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const MaxBytes int64 = 50_000_000
const uploadLease = 15 * time.Minute
const maxAttachments = 10

var (
	ErrTooLarge    = errors.New("file_too_large")
	ErrUnsupported = errors.New("unsupported_media")
	ErrNotReady    = errors.New("attachment_not_ready")
	ErrInactive    = errors.New("invalid_transition")
)

type Service struct {
	db       *sql.DB
	accounts *identity.Service
	storage  *s3.Client
	bucket   string
}

func New(db *sql.DB, accounts *identity.Service, storage *s3.Client, bucket string) *Service {
	return &Service{db: db, accounts: accounts, storage: storage, bucket: bucket}
}

type Actor struct {
	Realm   string
	Session string
}

type GrantInput struct {
	Filename string `json:"filename"`
	ByteSize int64  `json:"byte_size"`
	MIMEHint string `json:"mime_hint"`
	Purpose  string `json:"purpose,omitempty"`
}

type Upload struct {
	ID        string    `json:"upload_id"`
	State     string    `json:"state"`
	ExpiresAt time.Time `json:"expires_at"`
}

var allowedTypes = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true,
	"image/avif": true, "video/mp4": true, "video/webm": true,
}

func (input *GrantInput) normalize() error {
	input.Filename = strings.TrimSpace(input.Filename)
	input.MIMEHint = strings.TrimSpace(strings.ToLower(input.MIMEHint))
	if input.Purpose == "" {
		input.Purpose = "initial"
	}
	if input.Purpose != "initial" && input.Purpose != "message" {
		return identity.ErrInvalid
	}
	if input.ByteSize > MaxBytes {
		return ErrTooLarge
	}
	if input.ByteSize < 1 || input.MIMEHint == "" || input.Filename == "" || utf8.RuneCountInString(input.Filename) > 255 ||
		strings.ContainsAny(input.Filename, "/\\") || input.Filename == "." || input.Filename == ".." ||
		strings.ContainsFunc(input.Filename, unicode.IsControl) {
		return identity.ErrInvalid
	}
	isVoice := input.MIMEHint == audioWebM || input.MIMEHint == audioMP4
	if (isVoice && input.Purpose != "message") ||
		(!isVoice && input.MIMEHint != "application/octet-stream" && !allowedTypes[input.MIMEHint]) {
		return ErrUnsupported
	}
	return nil
}

// writeScope shares the patient row lock with conversation closure and account blocking.
func (s *Service) writeScope(ctx context.Context, tx *sql.Tx, actor Actor, conversationID, purpose string) (string, string, error) {
	if !identity.ValidID(conversationID) {
		return "", "", identity.ErrNotFound
	}
	var actorID, patientID string
	switch actor.Realm {
	case "patient":
		patient, err := s.accounts.LockPatientSession(ctx, tx, actor.Session, identity.MessageSend)
		if err != nil {
			return "", "", err
		}
		actorID, patientID = patient.ID, patient.ID
	case "staff":
		staff, err := s.accounts.LockStaffSession(ctx, tx, actor.Session, identity.AttachmentUpload)
		if err != nil {
			return "", "", err
		}
		if !staff.Allows(identity.ConversationRead) || !staff.Allows(identity.MessageSend) {
			return "", "", identity.ErrForbidden
		}
		actorID = staff.ID
		var blocked bool
		err = tx.QueryRowContext(ctx, `SELECT p.id,p.blocked FROM patients p JOIN conversations c ON c.patient_id=p.id
			WHERE c.id=$1 FOR UPDATE OF p`, conversationID).Scan(&patientID, &blocked)
		if errors.Is(err, sql.ErrNoRows) {
			return "", "", identity.ErrNotFound
		}
		if err != nil {
			return "", "", err
		}
		if blocked {
			return "", "", identity.ErrAccountBlocked
		}
	default:
		return "", "", identity.ErrForbidden
	}
	var status string
	var reopen bool
	err := tx.QueryRowContext(ctx, `SELECT status,reopen_on_patient_message FROM conversations WHERE id=$1 AND patient_id=$2`,
		conversationID, patientID).Scan(&status, &reopen)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", identity.ErrNotFound
	}
	if err != nil {
		return "", "", err
	}
	if status != "active" && !(actor.Realm == "patient" && purpose == "message" && reopen) {
		return "", "", ErrInactive
	}
	return actorID, patientID, nil
}

func (s *Service) Grant(ctx context.Context, actor Actor, conversationID, key string, input GrantInput) (Upload, error) {
	if err := input.normalize(); err != nil {
		return Upload{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Upload{}, err
	}
	defer tx.Rollback()
	actorID, patientID, err := s.writeScope(ctx, tx, actor, conversationID, input.Purpose)
	if err != nil {
		return Upload{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO attachments
		(patient_id,conversation_id,uploader_realm,uploader_id,upload_key,filename,byte_size,mime_hint,upload_purpose,expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (uploader_realm,uploader_id,upload_key) DO NOTHING`,
		patientID, conversationID, actor.Realm, actorID, key, input.Filename, input.ByteSize, input.MIMEHint, input.Purpose,
		time.Now().Add(uploadLease))
	if err != nil {
		return Upload{}, err
	}
	var result Upload
	var target string
	var request GrantInput
	var ready bool
	err = tx.QueryRowContext(ctx, `SELECT id,conversation_id,filename,byte_size,mime_hint,upload_purpose,expires_at,content_type IS NOT NULL
		FROM attachments WHERE uploader_realm=$1 AND uploader_id=$2 AND upload_key=$3`,
		actor.Realm, actorID, key).
		Scan(&result.ID, &target, &request.Filename, &request.ByteSize, &request.MIMEHint, &request.Purpose, &result.ExpiresAt, &ready)
	if err != nil {
		return Upload{}, err
	}
	result.State = "pending"
	if ready {
		result.State = "ready"
	}
	if target != conversationID || request != input {
		return Upload{}, identity.ErrConflict
	}
	if time.Now().After(result.ExpiresAt) {
		return Upload{}, identity.ErrExpired
	}
	return result, tx.Commit()
}

type uploadRow struct {
	Upload
	StorageID string
	ByteSize  int64
	MIMEHint  string
	Purpose   string
	Digest    []byte
}

func (s *Service) uploadOwner(ctx context.Context, actor Actor) (string, error) {
	switch actor.Realm {
	case "patient":
		patient, err := s.accounts.PatientSession(ctx, actor.Session)
		return patient.ID, err
	case "staff":
		staff, err := s.accounts.AuthorizeStaff(ctx, actor.Session, identity.AttachmentUpload)
		return staff.ID, err
	default:
		return "", identity.ErrForbidden
	}
}

func (s *Service) lockedUpload(ctx context.Context, tx *sql.Tx, actor Actor, id, uploaderID string) (uploadRow, error) {
	if !identity.ValidID(id) {
		return uploadRow{}, identity.ErrNotFound
	}
	var conversationID, purpose string
	err := tx.QueryRowContext(ctx, `SELECT conversation_id,upload_purpose FROM attachments WHERE id=$1 AND uploader_realm=$2 AND uploader_id=$3`,
		id, actor.Realm, uploaderID).Scan(&conversationID, &purpose)
	if errors.Is(err, sql.ErrNoRows) {
		return uploadRow{}, identity.ErrNotFound
	}
	if err != nil {
		return uploadRow{}, err
	}
	actorID, _, err := s.writeScope(ctx, tx, actor, conversationID, purpose)
	if err != nil {
		return uploadRow{}, err
	}
	row := uploadRow{Upload: Upload{ID: id, State: "pending"}, Purpose: purpose}
	err = tx.QueryRowContext(ctx, `SELECT storage_id,byte_size,mime_hint,expires_at,content_digest FROM attachments
		WHERE id=$1 AND uploader_realm=$2 AND uploader_id=$3`, id, actor.Realm, actorID).
		Scan(&row.StorageID, &row.ByteSize, &row.MIMEHint, &row.ExpiresAt, &row.Digest)
	if errors.Is(err, sql.ErrNoRows) {
		return uploadRow{}, identity.ErrNotFound
	}
	if err != nil {
		return uploadRow{}, err
	}
	if time.Now().After(row.ExpiresAt) {
		return uploadRow{}, identity.ErrExpired
	}
	if row.Digest != nil {
		row.State = "ready"
	}
	return row, nil
}

func (s *Service) Status(ctx context.Context, actor Actor, id string) (Upload, error) {
	uploaderID, err := s.uploadOwner(ctx, actor)
	if err != nil {
		return Upload{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Upload{}, err
	}
	defer tx.Rollback()
	row, err := s.lockedUpload(ctx, tx, actor, id, uploaderID)
	return row.Upload, err
}

func (s *Service) Store(ctx context.Context, actor Actor, id string, body io.Reader, declaredLength int64) (Upload, error) {
	uploaderID, err := s.uploadOwner(ctx, actor)
	if err != nil {
		return Upload{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Upload{}, err
	}
	row, err := s.lockedUpload(ctx, tx, actor, id, uploaderID)
	_ = tx.Rollback()
	if err != nil {
		return Upload{}, err
	}
	if declaredLength > MaxBytes {
		return Upload{}, ErrTooLarge
	}
	if declaredLength >= 0 && declaredLength != row.ByteSize {
		return Upload{}, identity.ErrInvalid
	}
	file, err := os.CreateTemp("", "bita-private-upload-*")
	if err != nil {
		return Upload{}, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	digest := sha256.New()
	size, err := io.Copy(io.MultiWriter(file, digest), io.LimitReader(body, row.ByteSize+1))
	if err != nil {
		return Upload{}, err
	}
	if size > MaxBytes {
		return Upload{}, ErrTooLarge
	}
	if size != row.ByteSize {
		return Upload{}, identity.ErrInvalid
	}
	payloadDigest := digest.Sum(nil)
	var contentType string
	var voiceDuration *int
	if row.Digest == nil {
		contentType, voiceDuration, err = inspectUpload(ctx, file)
		if err != nil {
			return Upload{}, err
		}
		if (voiceDuration != nil && row.Purpose != "message") ||
			(row.MIMEHint != "application/octet-stream" && row.MIMEHint != contentType) {
			return Upload{}, ErrUnsupported
		}
	}

	tx, err = s.db.BeginTx(ctx, nil)
	if err != nil {
		return Upload{}, err
	}
	defer tx.Rollback()
	row, err = s.lockedUpload(ctx, tx, actor, id, uploaderID)
	if err != nil {
		return Upload{}, err
	}
	if row.Digest != nil {
		if !bytes.Equal(row.Digest, payloadDigest) {
			return Upload{}, identity.ErrConflict
		}
		return row.Upload, tx.Commit()
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return Upload{}, err
	}
	storeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, err = s.storage.PutObject(storeCtx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(objectKey(row.StorageID)), Body: file,
		ContentLength: aws.Int64(size), ContentType: aws.String(contentType),
	})
	if err != nil {
		return Upload{}, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE attachments SET content_type=$2,content_digest=$3,voice_duration_ms=$4 WHERE id=$1`,
		id, contentType, payloadDigest, voiceDuration)
	if err != nil {
		return Upload{}, err
	}
	row.State = "ready"
	return row.Upload, tx.Commit()
}

func objectKey(storageID string) string { return "private-chat/" + storageID }

func sniffContent(file *os.File) (string, error) {
	var prefix [512]byte
	n, err := file.ReadAt(prefix[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	contentType := http.DetectContentType(prefix[:n])
	if n >= 16 && string(prefix[4:8]) == "ftyp" {
		switch string(prefix[8:12]) {
		case "avif", "avis":
			contentType = "image/avif"
		case "M4A ", "isom", "iso2", "iso5", "iso6":
			contentType = "video/mp4"
		}
	}
	if !allowedTypes[contentType] {
		return "", ErrUnsupported
	}
	return contentType, nil
}
