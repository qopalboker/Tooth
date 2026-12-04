package identity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

var ErrStaleVersion = errors.New("stale_version")

type ProfileUpdate struct {
	Version              int64   `json:"version"`
	FirstName            *string `json:"first_name,omitempty"`
	LastName             *string `json:"last_name,omitempty"`
	HasBooklet           *bool   `json:"has_booklet,omitempty"`
	Locale               *string `json:"locale,omitempty"`
	NotificationsEnabled *bool   `json:"notifications_enabled,omitempty"`
}

func (s *Service) UpdatePatientProfile(ctx context.Context, session, key string, update ProfileUpdate) (int64, error) {
	if !ValidToken(session) {
		return 0, ErrUnauthenticated
	}
	if update.Version < 1 || (update.FirstName == nil && update.LastName == nil && update.HasBooklet == nil &&
		update.Locale == nil && update.NotificationsEnabled == nil) {
		return 0, ErrInvalid
	}
	if update.Locale != nil && *update.Locale != "fa" && *update.Locale != "en" {
		return 0, ErrInvalid
	}
	for _, name := range []*string{update.FirstName, update.LastName} {
		if name == nil {
			continue
		}
		*name = strings.TrimSpace(*name)
		if _, _, err := cleanNames(*name, *name); err != nil {
			return 0, err
		}
	}
	payload, err := json.Marshal(update)
	if err != nil {
		return 0, err
	}
	digest := s.digest("patient-profile-edit-payload", string(payload))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var patient Patient
	err = tx.QueryRowContext(ctx, `SELECT p.id,p.blocked,p.profile_version FROM patient_sessions s
		JOIN patients p ON p.id=s.patient_id
		WHERE s.token_hash=$1 AND s.revoked_at IS NULL AND s.expires_at>now() FOR UPDATE OF p,s`,
		sessionHash(session)).Scan(&patient.ID, &patient.Blocked, &patient.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrUnauthenticated
	}
	if err != nil {
		return 0, err
	}
	if err := patient.Authorize(patient.ID, PatientUpdateSelf); err != nil {
		return 0, err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM patient_profile_edits WHERE patient_id=$1 AND expires_at <= now()`, patient.ID); err != nil {
		return 0, err
	}
	keyDigest := s.digest("patient-profile-edit-key", key)
	var replayDigest string
	var replayVersion int64
	err = tx.QueryRowContext(ctx, `SELECT payload_digest,resulting_version FROM patient_profile_edits WHERE patient_id=$1 AND key_digest=$2`,
		patient.ID, keyDigest).Scan(&replayDigest, &replayVersion)
	if err == nil {
		if replayDigest != digest {
			return 0, ErrConflict
		}
		return replayVersion, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if patient.Version != update.Version {
		return 0, ErrStaleVersion
	}
	var version int64
	err = tx.QueryRowContext(ctx, `UPDATE patients SET first_name=COALESCE($2,first_name),last_name=COALESCE($3,last_name),
		has_booklet=COALESCE($4,has_booklet),locale=COALESCE($5,locale),notifications_enabled=COALESCE($6,notifications_enabled),
		profile_version=profile_version+1 WHERE id=$1 RETURNING profile_version`,
		patient.ID, update.FirstName, update.LastName, update.HasBooklet, update.Locale, update.NotificationsEnabled).Scan(&version)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO patient_profile_edits (patient_id,key_digest,payload_digest,resulting_version,expires_at)
		VALUES ($1,$2,$3,$4,now()+interval '24 hours')`, patient.ID, keyDigest, digest, version); err != nil {
		return 0, err
	}
	return version, tx.Commit()
}
