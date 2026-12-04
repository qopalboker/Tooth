package identity

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"
)

type Patient struct {
	ID                   string `json:"id"`
	FirstName            string `json:"first_name"`
	LastName             string `json:"last_name"`
	Blocked              bool   `json:"blocked"`
	HasBooklet           bool   `json:"has_booklet"`
	Locale               string `json:"locale"`
	NotificationsEnabled bool   `json:"notifications_enabled"`
	Version              int64  `json:"version"`
}

type PatientLogin struct {
	Patient      *Patient `json:"patient,omitempty"`
	ProfileProof string   `json:"profile_proof,omitempty"`
	Session      string   `json:"-"`
}

const PatientSessionTTL = 30 * 24 * time.Hour

func (s *Service) VerifyLogin(ctx context.Context, id, code, key string) (PatientLogin, error) {
	mobile, err := s.verifyOTP(ctx, id, code, "login", key, "")
	if err != nil {
		return PatientLogin{}, err
	}
	proof := s.digest("profile-proof", id, key)
	proofKey := "identity:profile:" + s.digest("proof-key", proof)
	patient, err := s.patientByMobile(ctx, s.db, mobile)
	if errors.Is(err, sql.ErrNoRows) {
		_, err := s.cache.SetNX(ctx, proofKey, mobile, 10*time.Minute).Result()
		return PatientLogin{ProfileProof: proof}, err
	}
	if err != nil {
		return PatientLogin{}, err
	}
	if exists, err := s.cache.Exists(ctx, proofKey).Result(); err != nil || exists != 0 {
		return PatientLogin{ProfileProof: proof}, err
	}
	return s.issuePatientSession(ctx, s.db, patient, s.digest("patient-login", id, key))
}

var consumeProfile = redis.NewScript(`
local mobile = redis.call('GET', KEYS[1])
if not mobile then return {'challenge_expired'} end
local replay = redis.call('GET', KEYS[2])
if replay and replay ~= ARGV[1] then return {'idempotency_conflict'} end
if not replay then redis.call('SET', KEYS[2], ARGV[1], 'PX', redis.call('PTTL', KEYS[1])) end
return {'ok', mobile}
`)

func (s *Service) CompleteProfile(ctx context.Context, proof, first, last, key string) (PatientLogin, error) {
	first, last, err := cleanNames(first, last)
	if err != nil || !ValidToken(proof) {
		return PatientLogin{}, ErrInvalid
	}
	proofKey := "identity:profile:" + s.digest("proof-key", proof)
	out, err := consumeProfile.Run(ctx, s.cache, []string{proofKey, proofKey + ":used"},
		s.digest("profile-payload", key, first, last)).StringSlice()
	if err != nil {
		return PatientLogin{}, err
	}
	switch out[0] {
	case "challenge_expired":
		return PatientLogin{}, ErrExpired
	case "idempotency_conflict":
		return PatientLogin{}, ErrConflict
	}
	return s.createPatientSession(ctx, out[1], first, last, s.digest("patient-profile", proof, key))
}

func cleanNames(first, last string) (string, string, error) {
	first, last = strings.TrimSpace(first), strings.TrimSpace(last)
	for _, name := range []string{first, last} {
		if length := utf8.RuneCountInString(name); length < 1 || length > 80 ||
			strings.ContainsFunc(name, unicode.IsControl) {
			return "", "", ErrInvalid
		}
	}
	return first, last, nil
}

type querier interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) patientByMobile(ctx context.Context, db querier, mobile string) (Patient, error) {
	var patient Patient
	err := db.QueryRowContext(ctx, `SELECT id, first_name, last_name, blocked, has_booklet, locale, notifications_enabled, profile_version FROM patients WHERE mobile = $1`, mobile).
		Scan(&patient.ID, &patient.FirstName, &patient.LastName, &patient.Blocked, &patient.HasBooklet, &patient.Locale, &patient.NotificationsEnabled, &patient.Version)
	return patient, err
}

func (s *Service) createPatientSession(ctx context.Context, mobile, first, last, session string) (PatientLogin, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PatientLogin{}, err
	}
	defer tx.Rollback()
	if err := s.allowOTP(ctx, tx, mobile); err != nil {
		return PatientLogin{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO patients (mobile, first_name, last_name) VALUES ($1, $2, $3)
		ON CONFLICT (mobile) DO NOTHING`, mobile, first, last); err != nil {
		return PatientLogin{}, err
	}
	patient, err := s.patientByMobile(ctx, tx, mobile)
	if err != nil {
		return PatientLogin{}, err
	}
	login, err := s.issuePatientSession(ctx, tx, patient, session)
	if err != nil {
		return PatientLogin{}, err
	}
	return login, tx.Commit()
}

func (s *Service) issuePatientSession(ctx context.Context, db querier, patient Patient, session string) (PatientLogin, error) {
	_, err := db.ExecContext(ctx, `INSERT INTO patient_sessions (token_hash, patient_id, expires_at)
		VALUES ($1, $2, $3) ON CONFLICT (token_hash) DO NOTHING`, sessionHash(session), patient.ID, time.Now().Add(PatientSessionTTL))
	return PatientLogin{Patient: &patient, Session: session}, err
}

func sessionHash(session string) []byte {
	hash := sha256.Sum256([]byte(session))
	return hash[:]
}

func (s *Service) PatientSession(ctx context.Context, session string) (Patient, error) {
	if !ValidToken(session) {
		return Patient{}, ErrUnauthenticated
	}
	var patient Patient
	err := s.db.QueryRowContext(ctx, `SELECT p.id, p.first_name, p.last_name, p.blocked, p.has_booklet, p.locale, p.notifications_enabled, p.profile_version
		FROM patient_sessions s JOIN patients p ON p.id = s.patient_id
		WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > now()`, sessionHash(session)).
		Scan(&patient.ID, &patient.FirstName, &patient.LastName, &patient.Blocked, &patient.HasBooklet, &patient.Locale, &patient.NotificationsEnabled, &patient.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return Patient{}, ErrUnauthenticated
	}
	return patient, err
}

func (s *Service) PatientLogout(ctx context.Context, session string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE patient_sessions SET revoked_at = now()
		WHERE token_hash = $1 AND revoked_at IS NULL`, sessionHash(session))
	return err
}

func (s *Service) CSRF(realm, session string) string {
	return s.digest("csrf", realm, session)
}

// LockPatientSession reloads and locks the patient for a domain write.
// Block, consultation and later message/booking writes share this patient lock.
func (s *Service) LockPatientSession(ctx context.Context, tx *sql.Tx, session string, capability Capability) (Patient, error) {
	if !ValidToken(session) {
		return Patient{}, ErrUnauthenticated
	}
	var patient Patient
	err := tx.QueryRowContext(ctx, `SELECT p.id,p.blocked FROM patient_sessions s
		JOIN patients p ON p.id=s.patient_id
		WHERE s.token_hash=$1 AND s.revoked_at IS NULL AND s.expires_at>now() FOR UPDATE OF p,s`,
		sessionHash(session)).Scan(&patient.ID, &patient.Blocked)
	if errors.Is(err, sql.ErrNoRows) {
		return Patient{}, ErrUnauthenticated
	}
	if err != nil {
		return Patient{}, err
	}
	return patient, patient.Authorize(patient.ID, capability)
}
