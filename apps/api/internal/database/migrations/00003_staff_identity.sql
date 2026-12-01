-- +goose Up
CREATE TABLE staff_accounts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    username text NOT NULL UNIQUE CHECK (username ~ '^[a-z0-9._-]{3,48}$'),
    password_hash bytea NOT NULL CHECK (octet_length(password_hash) = 49),
    role text NOT NULL CHECK (role IN ('doctor', 'assistant', 'secretary', 'superadmin')),
    enabled boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE staff_sessions (
    token_hash bytea PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    staff_id uuid NOT NULL REFERENCES staff_accounts(id),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz
);

CREATE INDEX staff_sessions_staff ON staff_sessions (staff_id);
CREATE INDEX staff_sessions_expiry ON staff_sessions (expires_at);

CREATE TABLE staff_security_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id uuid REFERENCES staff_accounts(id),
    target_id uuid REFERENCES staff_accounts(id),
    action text NOT NULL CHECK (action IN ('login_succeeded', 'login_failed', 'logout', 'account_created', 'account_updated')),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'staff identity rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
