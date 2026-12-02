-- +goose Up
CREATE TABLE visit_eligibilities (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id uuid NOT NULL UNIQUE,
    patient_id uuid NOT NULL,
    doctor_id uuid NOT NULL REFERENCES staff_accounts(id),
    actor_id uuid NOT NULL REFERENCES staff_accounts(id),
    actor_role text NOT NULL CHECK (actor_role IN ('doctor','assistant','secretary')),
    request_key text NOT NULL,
    expected_version bigint NOT NULL CHECK (expected_version > 0),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (patient_id, conversation_id) REFERENCES conversations(patient_id,id),
    UNIQUE (actor_id,request_key),
    UNIQUE (patient_id,id)
);

CREATE TABLE booking_attempts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    patient_id uuid NOT NULL,
    eligibility_id uuid NOT NULL,
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL CHECK (ends_at > starts_at),
    has_booklet boolean NOT NULL,
    deposit_toman integer NOT NULL CHECK ((has_booklet AND deposit_toman=0) OR (NOT has_booklet AND deposit_toman=200000)),
    request_key text NOT NULL,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (patient_id,eligibility_id) REFERENCES visit_eligibilities(patient_id,id),
    UNIQUE (patient_id,request_key)
);

CREATE TABLE bank_directory (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120 AND name=btrim(name)),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    archived boolean NOT NULL DEFAULT false
);

CREATE UNIQUE INDEX bank_directory_active_name ON bank_directory (lower(name)) WHERE NOT archived;

CREATE TABLE bank_directory_operations (
    actor_id uuid NOT NULL REFERENCES staff_accounts(id),
    request_key text NOT NULL,
    payload jsonb NOT NULL,
    result jsonb NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (actor_id,request_key)
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'visit eligibility rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
