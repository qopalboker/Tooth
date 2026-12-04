-- +goose Up
CREATE TABLE patient_internal_notes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    patient_id uuid NOT NULL REFERENCES patients(id),
    author_id uuid NOT NULL REFERENCES staff_accounts(id),
    body text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 4000),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    key_digest text NOT NULL,
    payload_digest text NOT NULL,
    UNIQUE (patient_id,author_id,key_digest)
);

CREATE INDEX patient_internal_notes_owner on patient_internal_notes (patient_id,created_at DESC,id DESC);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'patient note rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
