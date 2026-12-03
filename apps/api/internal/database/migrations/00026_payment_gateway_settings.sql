-- +goose Up
CREATE TABLE payment_gateway_settings (
    provider text PRIMARY KEY CHECK (provider ~ '^[a-z][a-z0-9_]{0,62}$'),
    active_environment text NOT NULL DEFAULT 'sandbox' CHECK (active_environment IN ('sandbox','production')),
    enabled boolean NOT NULL DEFAULT false,
    sandbox_merchant bytea,
    production_merchant bytea,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    CHECK (NOT enabled OR CASE active_environment
        WHEN 'sandbox' THEN sandbox_merchant IS NOT NULL
        WHEN 'production' THEN production_merchant IS NOT NULL END)
);

INSERT INTO payment_gateway_settings(provider) VALUES('zibal');

CREATE TABLE payment_gateway_settings_audit (
    provider text NOT NULL REFERENCES payment_gateway_settings(provider),
    version bigint NOT NULL CHECK (version > 1),
    actor_id uuid NOT NULL REFERENCES staff_accounts(id),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (provider, version)
);

-- Sandbox Verify can succeed with a null bank reference. Preserve that
-- distinction without manufacturing a bank reference.
ALTER TABLE payment_attempts ADD COLUMN sandbox_verified boolean NOT NULL DEFAULT false,
    DROP CONSTRAINT payment_attempts_check1,
    ADD CONSTRAINT payment_attempts_verified_evidence CHECK (
        (status IN ('applied','needs_refund')) =
        (verified_at IS NOT NULL AND (bank_reference IS NOT NULL OR sandbox_verified))
        AND (NOT sandbox_verified OR verified_at IS NOT NULL)
    );

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'gateway settings rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
