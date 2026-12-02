package chat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"bita.invalid/clinic/api/internal/identity"
)

type Service struct {
	db       *sql.DB
	identity *identity.Service
}

func New(db *sql.DB, accounts *identity.Service) *Service {
	return &Service{db: db, identity: accounts}
}

type ConsultationInput struct {
	ToothSelection string `json:"tooth_selection"`
	ToothIDs       []int  `json:"tooth_ids"`
	IssueType      string `json:"issue_type"`
	Description    string `json:"description,omitempty"`
	ConsentVersion string `json:"consent_version"`
	ConsentLocale  string `json:"consent_locale"`
	Consented      bool   `json:"consented"`
}

type ConsultationOutcome struct {
	Outcome        string `json:"outcome"`
	ConversationID string `json:"conversation_id"`
}

var titles = map[string]map[string]string{
	"tooth_pain":       {"fa": "درد دندان", "en": "Tooth pain"},
	"after_root_canal": {"fa": "ناراحتی پس از درمان ریشه", "en": "Discomfort after root canal treatment"},
	"other":            {"fa": "مشکل دیگر", "en": "Other concern"},
}

func (input *ConsultationInput) normalize() error {
	if input.ToothIDs == nil ||
		(input.ToothSelection != "selected" && input.ToothSelection != "unknown") ||
		(input.ToothSelection == "unknown") != (len(input.ToothIDs) == 0) ||
		!input.Consented || input.ConsentVersion != "consultation-v1" ||
		titles[input.IssueType][input.ConsentLocale] == "" {
		return identity.ErrInvalid
	}
	for _, tooth := range input.ToothIDs {
		quadrant, position := tooth/10, tooth%10
		if quadrant < 1 || quadrant > 4 || position < 1 || position > 8 {
			return identity.ErrInvalid
		}
	}
	slices.Sort(input.ToothIDs)
	input.ToothIDs = slices.Compact(input.ToothIDs)
	input.Description = strings.TrimSpace(input.Description)
	if utf8.RuneCountInString(input.Description) > 1000 || strings.ContainsFunc(input.Description, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
	}) {
		return identity.ErrInvalid
	}
	return nil
}

func (s *Service) CreateConsultation(ctx context.Context, session, key string, input ConsultationInput) (ConsultationOutcome, error) {
	if err := input.normalize(); err != nil {
		return ConsultationOutcome{}, err
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return ConsultationOutcome{}, err
	}
	digest := sha256.Sum256(payload)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ConsultationOutcome{}, err
	}
	defer tx.Rollback()
	patient, err := s.identity.LockPatientSession(ctx, tx, session, identity.ConsultationCreate)
	if err != nil {
		return ConsultationOutcome{}, err
	}
	var result ConsultationOutcome
	var storedDigest []byte
	err = tx.QueryRowContext(ctx, `SELECT outcome,conversation_id,payload_digest FROM consultation_submissions
		WHERE patient_id=$1 AND request_key=$2`, patient.ID, key).
		Scan(&result.Outcome, &result.ConversationID, &storedDigest)
	if err == nil {
		if !bytes.Equal(storedDigest, digest[:]) {
			return ConsultationOutcome{}, identity.ErrConflict
		}
		return result, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return ConsultationOutcome{}, err
	}

	err = tx.QueryRowContext(ctx, `INSERT INTO conversations
		(patient_id,tooth_selection,tooth_ids,issue_type,title,description,consent_version,consent_locale)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (patient_id,tooth_selection,tooth_ids,issue_type) WHERE status='active' DO NOTHING
		RETURNING id`, patient.ID, input.ToothSelection, input.ToothIDs, input.IssueType,
		titles[input.IssueType][input.ConsentLocale], input.Description, input.ConsentVersion, input.ConsentLocale).
		Scan(&result.ConversationID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		result.Outcome = "redirected"
		err = tx.QueryRowContext(ctx, `SELECT id FROM conversations WHERE patient_id=$1 AND tooth_selection=$2
			AND tooth_ids=$3 AND issue_type=$4 AND status='active'`,
			patient.ID, input.ToothSelection, input.ToothIDs, input.IssueType).Scan(&result.ConversationID)
	case err == nil:
		result.Outcome = "created"
		_, err = tx.ExecContext(ctx, `INSERT INTO outbox_events (dedupe_key,kind,payload)
			VALUES ('conversation.created:'||$1::text,'conversation.created',jsonb_build_object('conversation_id',$1::uuid,'version',1))`,
			result.ConversationID)
	}
	if err != nil {
		return ConsultationOutcome{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO consultation_submissions
		(patient_id,request_key,payload_digest,conversation_id,outcome) VALUES ($1,$2,$3,$4,$5)`,
		patient.ID, key, digest[:], result.ConversationID, result.Outcome)
	if err != nil {
		return ConsultationOutcome{}, err
	}
	return result, tx.Commit()
}
