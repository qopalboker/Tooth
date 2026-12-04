-- +goose Up
CREATE TABLE patients (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    mobile text NOT NULL UNIQUE CHECK (mobile ~ '^09[0-9]{9}$'),
    first_name text NOT NULL CHECK (char_length(first_name) BETWEEN 1 AND 80),
    last_name text NOT NULL CHECK (char_length(last_name) BETWEEN 1 AND 80),
    blocked boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE patient_sessions (
    token_hash bytea PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    patient_id uuid NOT NULL REFERENCES patients(id),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz
);

CREATE INDEX patient_sessions_expiry ON patient_sessions (expires_at);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'patient identity rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
