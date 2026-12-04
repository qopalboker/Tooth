package payments

import "context"

// ConfiguredGateway resolves credentials from the authoritative settings
// before each operation. Booking only interacts with the Gateway interface.
type ConfiguredGateway struct {
	settings *Settings
	provider string
}

func (s *Settings) Gateway(provider string) *ConfiguredGateway {
	return &ConfiguredGateway{s, provider}
}

func (g *ConfiguredGateway) Ready(ctx context.Context, reader SettingsReader) error {
	_, err := g.adapter(ctx, reader, true)
	return err
}

func (g *ConfiguredGateway) Create(ctx context.Context, orderID string, amountToman int64) (string, error) {
	adapter, err := g.adapter(ctx, g.settings.db, true)
	if err != nil {
		return "", err
	}
	return adapter.Create(ctx, orderID, amountToman)
}

func (g *ConfiguredGateway) PaymentURL(providerID string) (string, error) {
	spec, registered := g.settings.providers[g.provider]
	if !registered || spec.PaymentURL == nil {
		return "", ErrGatewayUnavailable
	}
	return spec.PaymentURL(providerID)
}

func (g *ConfiguredGateway) Check(ctx context.Context, providerID, orderID string, amountToman int64) (Verification, error) {
	// Pausing new payments still allows reconciliation of earlier TrackIDs
	// using their valid sandbox credential.
	adapter, err := g.adapter(ctx, g.settings.db, false)
	if err != nil {
		return Verification{}, err
	}
	return adapter.Check(ctx, providerID, orderID, amountToman)
}

func (g *ConfiguredGateway) adapter(ctx context.Context, reader SettingsReader, requireEnabled bool) (Gateway, error) {
	spec, registered := g.settings.providers[g.provider]
	if !registered || spec.SandboxGateway == nil {
		return nil, ErrGatewayUnavailable
	}
	data, err := readSettings(reader.QueryRowContext(ctx, readGatewaySettings, g.provider))
	if err != nil || data.ActiveEnvironment != sandbox || requireEnabled && !data.Enabled {
		return nil, ErrGatewayUnavailable
	}
	merchant, err := g.settings.merchant(spec, g.provider, sandbox, data.sandboxMerchant)
	if err != nil {
		return nil, ErrGatewayUnavailable
	}
	adapter, err := spec.SandboxGateway(merchant)
	if err != nil || adapter == nil {
		return nil, ErrGatewayUnavailable
	}
	return adapter, nil
}
