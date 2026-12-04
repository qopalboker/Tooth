package payments

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"bita.invalid/clinic/api/internal/identity"
)

const sandbox = "sandbox"
const production = "production"

var ErrGatewayUnavailable = errors.New("payment gateway unavailable")

// ProviderSettings defines the credential rules and adapter for a registered
// provider. Database settings cannot define or replace its network endpoint.
type ProviderSettings struct {
	ValidMerchant  func(environment, merchant string) bool
	PaymentURL     func(providerID string) (string, error)
	SandboxGateway func(merchant string) (Gateway, error)
}

type Settings struct {
	db        *sql.DB
	identity  *identity.Service
	cipher    cipher.AEAD
	providers map[string]ProviderSettings
}

func NewSettings(db *sql.DB, accounts *identity.Service, keyHex string, providers map[string]ProviderSettings) (*Settings, error) {
	service := &Settings{db: db, identity: accounts, providers: providers}
	if keyHex == "" {
		return service, nil
	}
	key, err := hex.DecodeString(keyHex)
	if err != nil || len(key) != 32 {
		return nil, errors.New("invalid payment settings encryption key")
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	service.cipher, err = cipher.NewGCM(block)
	return service, err
}

type SettingsStatus struct {
	Provider              string     `json:"provider"`
	Version               int64      `json:"version"`
	ActiveEnvironment     string     `json:"active_environment"`
	Enabled               bool       `json:"enabled"`
	SandboxConfigured     bool       `json:"sandbox_configured"`
	ProductionConfigured  bool       `json:"production_configured"`
	ProductionAllowed     bool       `json:"production_allowed"`
	KeyAvailable          bool       `json:"key_available"`
	SandboxStatus         string     `json:"sandbox_status"`
	ProductionStatus      string     `json:"production_status"`
	LastSandboxVerifiedAt *time.Time `json:"last_sandbox_verified_at,omitempty"`
}

type SettingsUpdate struct {
	Version            int64   `json:"version"`
	Enabled            *bool   `json:"enabled"`
	SandboxMerchant    *string `json:"sandbox_merchant"`
	ProductionMerchant *string `json:"production_merchant"`
}

type storedSettings struct {
	SettingsStatus
	sandboxMerchant    []byte
	productionMerchant []byte
}

const readGatewaySettings = `SELECT provider,version,active_environment,enabled,sandbox_merchant,production_merchant
	FROM payment_gateway_settings WHERE provider=$1`

func readSettings(row *sql.Row) (storedSettings, error) {
	var settings storedSettings
	err := row.Scan(&settings.Provider, &settings.Version, &settings.ActiveEnvironment, &settings.Enabled,
		&settings.sandboxMerchant, &settings.productionMerchant)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	settings.SandboxConfigured = len(settings.sandboxMerchant) > 0
	settings.ProductionConfigured = len(settings.productionMerchant) > 0
	return settings, err
}

func (s *Settings) Read(ctx context.Context, session, provider string) (SettingsStatus, error) {
	if _, err := s.identity.AuthorizeStaff(ctx, session, identity.PaymentSettingsManage); err != nil {
		return SettingsStatus{}, err
	}
	spec, registered := s.providers[provider]
	if !registered {
		return SettingsStatus{}, identity.ErrNotFound
	}
	settings, err := readSettings(s.db.QueryRowContext(ctx, readGatewaySettings, provider))
	if err != nil {
		return SettingsStatus{}, err
	}
	return s.status(ctx, s.db, spec, settings)
}

func (s *Settings) Update(ctx context.Context, session, provider string, input SettingsUpdate) (SettingsStatus, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SettingsStatus{}, err
	}
	defer tx.Rollback()
	actor, err := s.identity.LockStaffSession(ctx, tx, session, identity.PaymentSettingsManage)
	if err != nil {
		return SettingsStatus{}, err
	}
	spec, registered := s.providers[provider]
	if !registered {
		return SettingsStatus{}, identity.ErrNotFound
	}
	if input.Version < 1 || input.Enabled == nil && input.SandboxMerchant == nil && input.ProductionMerchant == nil {
		return SettingsStatus{}, identity.ErrInvalid
	}
	if s.cipher == nil {
		return SettingsStatus{}, ErrGatewayUnavailable
	}
	settings, err := readSettings(tx.QueryRowContext(ctx, readGatewaySettings+" FOR UPDATE", provider))
	if err != nil {
		return SettingsStatus{}, err
	}
	if settings.Version != input.Version {
		return SettingsStatus{}, identity.ErrStaleVersion
	}
	if settings.ActiveEnvironment != sandbox {
		return SettingsStatus{}, ErrGatewayUnavailable
	}
	sandboxMerchant, err := s.updateCredential(spec, provider, sandbox, input.SandboxMerchant, settings.sandboxMerchant)
	if err != nil {
		return SettingsStatus{}, err
	}
	productionMerchant, err := s.updateCredential(spec, provider, production, input.ProductionMerchant, settings.productionMerchant)
	if err != nil {
		return SettingsStatus{}, err
	}
	if input.Enabled != nil {
		settings.Enabled = *input.Enabled
	}
	if settings.Enabled {
		if spec.SandboxGateway == nil {
			return SettingsStatus{}, ErrGatewayUnavailable
		}
		if len(sandboxMerchant) == 0 {
			return SettingsStatus{}, identity.ErrInvalid
		}
		merchant, err := s.merchant(spec, provider, sandbox, sandboxMerchant)
		if err != nil {
			return SettingsStatus{}, err
		}
		if _, err := spec.SandboxGateway(merchant); err != nil {
			return SettingsStatus{}, ErrGatewayUnavailable
		}
	}
	updated, err := readSettings(tx.QueryRowContext(ctx, `UPDATE payment_gateway_settings
		SET enabled=$2,sandbox_merchant=$3,production_merchant=$4,version=version+1 WHERE provider=$1
		RETURNING provider,version,active_environment,enabled,sandbox_merchant,production_merchant`,
		provider, settings.Enabled, sandboxMerchant, productionMerchant))
	if err != nil {
		return SettingsStatus{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO payment_gateway_settings_audit(provider,version,actor_id)
		VALUES($1,$2,$3)`, provider, updated.Version, actor.ID); err != nil {
		return SettingsStatus{}, err
	}
	status, err := s.status(ctx, tx, spec, updated)
	if err != nil {
		return SettingsStatus{}, err
	}
	return status, tx.Commit()
}

func (s *Settings) status(ctx context.Context, reader SettingsReader, spec ProviderSettings, data storedSettings) (SettingsStatus, error) {
	status := data.SettingsStatus
	status.KeyAvailable = s.cipher != nil
	status.SandboxStatus = "unconfigured"
	if spec.SandboxGateway == nil {
		status.SandboxStatus = "environment_locked"
	} else if data.SandboxConfigured {
		status.SandboxStatus = "credential_invalid"
		if merchant, err := s.merchant(spec, data.Provider, sandbox, data.sandboxMerchant); err == nil {
			status.SandboxStatus = "callback_invalid"
			if adapter, err := spec.SandboxGateway(merchant); err == nil && adapter != nil {
				status.SandboxStatus = "configured"
			}
		}
	}
	status.ProductionStatus = "unconfigured"
	if data.ProductionConfigured {
		status.ProductionStatus = "credential_invalid"
		if _, err := s.merchant(spec, data.Provider, production, data.productionMerchant); err == nil {
			status.ProductionStatus = "configured"
		}
	}
	err := reader.QueryRowContext(ctx, `SELECT max(verified_at) FROM payment_attempts
		WHERE provider=$1 AND sandbox_verified`, data.Provider).Scan(&status.LastSandboxVerifiedAt)
	return status, err
}

func (s *Settings) updateCredential(spec ProviderSettings, provider, environment string, value *string, stored []byte) ([]byte, error) {
	if value == nil {
		return stored, nil
	}
	if *value == "" {
		return nil, nil
	}
	if !spec.ValidMerchant(environment, *value) {
		return nil, identity.ErrInvalid
	}
	nonce := make([]byte, s.cipher.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, ErrGatewayUnavailable
	}
	// The first byte identifies the envelope format so future migrations can
	// distinguish formats. Binding the row and environment prevents swapping.
	const envelopeVersion byte = 1
	prefix := append([]byte{envelopeVersion}, nonce...)
	return s.cipher.Seal(prefix, nonce, []byte(*value), credentialScope(provider, environment)), nil
}

func (s *Settings) merchant(spec ProviderSettings, provider, environment string, stored []byte) (string, error) {
	if s.cipher == nil || len(stored) < 1+s.cipher.NonceSize()+s.cipher.Overhead() || stored[0] != 1 {
		return "", ErrGatewayUnavailable
	}
	nonceEnd := 1 + s.cipher.NonceSize()
	plaintext, err := s.cipher.Open(nil, stored[1:nonceEnd], stored[nonceEnd:], credentialScope(provider, environment))
	if err != nil {
		return "", ErrGatewayUnavailable
	}
	defer clear(plaintext)
	value := string(plaintext)
	if !spec.ValidMerchant(environment, value) {
		return "", ErrGatewayUnavailable
	}
	return value, nil
}

func credentialScope(provider, environment string) []byte {
	return []byte("bita:gateway-settings:v1:" + provider + ":" + environment)
}
