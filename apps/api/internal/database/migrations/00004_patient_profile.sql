-- +goose Up
ALTER TABLE patients
    ADD COLUMN has_booklet boolean NOT NULL DEFAULT false,
    ADD COLUMN locale text NOT NULL DEFAULT 'fa' CHECK (locale IN ('fa', 'en')),
    ADD COLUMN notifications_enabled boolean NOT NULL DEFAULT true,
    ADD COLUMN profile_version bigint NOT NULL DEFAULT 1 CHECK (profile_version > 0);

CREATE TABLE patient_profile_edits (
    patient_id uuid NOT NULL REFERENCES patients(id),
    key_digest text NOT NULL,
    payload_digest text NOT NULL,
    resulting_version bigint NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (patient_id, key_digest)
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'patient profile rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
