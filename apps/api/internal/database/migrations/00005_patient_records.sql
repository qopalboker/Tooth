-- +goose Up
ALTER TABLE patients
    ADD COLUMN account_version bigint NOT NULL DEFAULT 1 CHECK (account_version > 0);

CREATE TABLE patient_state_edits (
    patient_id uuid NOT NULL REFERENCES patients(id),
    key_digest text NOT NULL,
    payload_digest text NOT NULL,
    resulting_version bigint NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (patient_id, key_digest)
);

CREATE TABLE patient_staff_activity (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    patient_id uuid NOT NULL REFERENCES patients(id),
    actor_id uuid NOT NULL REFERENCES staff_accounts(id),
    actor_role text NOT NULL CHECK (actor_role IN ('doctor', 'assistant', 'secretary', 'superadmin')),
    section text NOT NULL CHECK (section IN ('patient', 'conversation', 'appointment_request', 'appointment', 'refund')),
    action text NOT NULL CHECK (action NOT IN ('account_blocked', 'account_unblocked')),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX patient_staff_activity_owner ON patient_staff_activity (patient_id, section, occurred_at DESC, id DESC);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'patient records rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
