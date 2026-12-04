-- +goose Up
CREATE TABLE arcaptcha_settings (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    version bigint NOT NULL DEFAULT 0 CHECK (version >= 0),
    site_key text NOT NULL DEFAULT '',
    secret_key bytea,
    verification text NOT NULL DEFAULT 'unchecked'
        CHECK (verification IN ('unchecked', 'verified', 'challenge_rejected', 'provider_unavailable')),
    CHECK ((site_key = '') = (secret_key IS NULL))
);

INSERT INTO arcaptcha_settings DEFAULT VALUES;

CREATE TABLE arcaptcha_settings_audit (
    version bigint PRIMARY KEY CHECK (version > 0),
    actor_id uuid NOT NULL REFERENCES staff_accounts(id),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'ArCaptcha settings rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
