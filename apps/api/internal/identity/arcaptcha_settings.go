package identity

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
)

type ArCaptchaSettings struct {
	db     *sql.DB
	cipher cipher.AEAD
	legacy ArCaptcha
}

func NewArCaptchaSettings(db *sql.DB, keyHex string, legacy ArCaptcha) *ArCaptchaSettings {
	settings := &ArCaptchaSettings{db: db, legacy: legacy}
	key, err := hex.DecodeString(keyHex)
	defer clear(key)
	if err == nil && len(key) == 32 {
		block, _ := aes.NewCipher(key)
		settings.cipher, _ = cipher.NewGCMWithRandomNonce(block)
	}
	return settings
}

type ArCaptchaStatus struct {
	Version      int64  `json:"version"`
	Status       string `json:"status"`
	Verification string `json:"verification"`
	KeyAvailable bool   `json:"key_available"`
}

type ArCaptchaUpdate struct {
	Version   *int64 `json:"version"`
	SiteKey   string `json:"site_key"`
	SecretKey string `json:"secret_key"`
	Clear     bool   `json:"clear"`
}

func (s *ArCaptchaSettings) load(ctx context.Context) (ArCaptcha, ArCaptchaStatus, error) {
	status := ArCaptchaStatus{KeyAvailable: s.cipher != nil, Status: "unconfigured"}
	var siteKey string
	var sealed []byte
	err := s.db.QueryRowContext(ctx, `SELECT version, site_key, secret_key, verification
		FROM arcaptcha_settings WHERE singleton`).Scan(&status.Version, &siteKey, &sealed, &status.Verification)
	if err != nil {
		return ArCaptcha{}, status, err
	}
	if status.Version == 0 && s.legacy.SiteKey != "" && s.legacy.SecretKey != "" {
		status.Status = "configured"
		return s.legacy, status, nil
	}
	if len(sealed) == 0 {
		return ArCaptcha{}, status, nil
	}
	if s.cipher != nil {
		secret, err := s.cipher.Open(nil, nil, sealed, arCaptchaScope(siteKey))
		if err == nil {
			defer clear(secret)
			status.Status = "configured"
			return ArCaptcha{SiteKey: siteKey, SecretKey: string(secret)}, status, nil
		}
	}
	status.Status = "validation_error"
	return ArCaptcha{}, status, nil
}

func (s *ArCaptchaSettings) SiteKey(ctx context.Context) (string, error) {
	configured, _, err := s.load(ctx)
	return configured.SiteKey, err
}

func (s *ArCaptchaSettings) Verify(ctx context.Context, challenge string) error {
	configured, _, err := s.load(ctx)
	if err != nil {
		return ErrUpstream
	}
	return configured.Verify(ctx, challenge)
}

func (s *ArCaptchaSettings) Read(ctx context.Context, accounts *Service, session string) (ArCaptchaStatus, error) {
	if _, err := accounts.AuthorizeStaff(ctx, session, ArCaptchaSettingsManage); err != nil {
		return ArCaptchaStatus{}, err
	}
	_, status, err := s.load(ctx)
	return status, err
}

func (s *ArCaptchaSettings) Update(ctx context.Context, accounts *Service, session string, input ArCaptchaUpdate) (ArCaptchaStatus, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ArCaptchaStatus{}, err
	}
	defer tx.Rollback()
	actor, err := accounts.LockStaffSession(ctx, tx, session, ArCaptchaSettingsManage)
	if err != nil {
		return ArCaptchaStatus{}, err
	}
	if input.Version == nil || *input.Version < 0 {
		return ArCaptchaStatus{}, ErrInvalid
	}
	status := ArCaptchaStatus{KeyAvailable: s.cipher != nil, Status: "unconfigured", Verification: "unchecked"}
	var sealed []byte
	if input.Clear {
		if input.SiteKey != "" || input.SecretKey != "" {
			return ArCaptchaStatus{}, ErrInvalid
		}
	} else {
		if !validArCaptchaKey(input.SiteKey) || !validArCaptchaKey(input.SecretKey) || input.SiteKey == input.SecretKey {
			return ArCaptchaStatus{}, ErrInvalid
		}
		if s.cipher == nil {
			return ArCaptchaStatus{}, ErrUpstream
		}
		sealed = s.cipher.Seal(nil, nil, []byte(input.SecretKey), arCaptchaScope(input.SiteKey))
		status.Status = "configured"
	}
	err = tx.QueryRowContext(ctx, `UPDATE arcaptcha_settings
		SET site_key=$1, secret_key=$2, verification='unchecked', version=version+1
		WHERE singleton AND version=$3 RETURNING version`, input.SiteKey, sealed, *input.Version).Scan(&status.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return ArCaptchaStatus{}, ErrStaleVersion
	}
	if err != nil {
		return ArCaptchaStatus{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO arcaptcha_settings_audit(version, actor_id)
		VALUES ($1, $2)`, status.Version, actor.ID); err != nil {
		return ArCaptchaStatus{}, err
	}
	return status, tx.Commit()
}

func (s *ArCaptchaSettings) Check(ctx context.Context, accounts *Service, session string, version *int64, challenge string) (ArCaptchaStatus, error) {
	actor, err := accounts.AuthorizeStaff(ctx, session, ArCaptchaSettingsManage)
	if err != nil {
		return ArCaptchaStatus{}, err
	}
	if version == nil || len(challenge) > 1024 || strings.TrimSpace(challenge) == "" {
		return ArCaptchaStatus{}, ErrInvalid
	}
	configured, status, err := s.load(ctx)
	if err != nil {
		return ArCaptchaStatus{}, err
	}
	if status.Version != *version {
		return ArCaptchaStatus{}, ErrStaleVersion
	}
	if status.Status != "configured" {
		return status, nil
	}
	if err := accounts.limit(ctx, "arcaptcha-settings-check", actor.ID, 10, draftTTL); err != nil {
		return ArCaptchaStatus{}, err
	}
	switch err := configured.Verify(ctx, challenge); {
	case err == nil:
		status.Verification = "verified"
	case errors.Is(err, ErrCaptcha):
		status.Verification = "challenge_rejected"
	default:
		status.Verification = "provider_unavailable"
	}
	if status.Version == 0 {
		return status, nil
	}
	result, err := s.db.ExecContext(ctx, `UPDATE arcaptcha_settings SET verification=$1
		WHERE singleton AND version=$2`, status.Verification, status.Version)
	if err != nil {
		return ArCaptchaStatus{}, err
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		return ArCaptchaStatus{}, ErrStaleVersion
	}
	return status, nil
}

func arCaptchaScope(siteKey string) []byte {
	return []byte("bita:arcaptcha-settings:v1:" + siteKey)
}

func validArCaptchaKey(value string) bool {
	return len(value) > 0 && len(value) <= 256 && !strings.ContainsFunc(value, func(r rune) bool {
		return r < '!' || r > '~'
	})
}
