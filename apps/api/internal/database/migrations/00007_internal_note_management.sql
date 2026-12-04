-- +goose Up
ALTER TABLE patient_internal_notes
    ADD COLUMN version bigint NOT NULL DEFAULT 1 CHECK (version >= 1),
    ALTER COLUMN body DROP NOT NULL;

-- A deleted note keeps its identity for pagination and create retries.
CREATE TABLE patient_internal_note_commands (
    note_id uuid NOT NULL REFERENCES patient_internal_notes(id),
    key_digest text NOT NULL,
    payload_digest text NOT NULL,
    resulting_version bigint NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (note_id,key_digest)
);

CREATE TABLE patient_internal_note_audit (
    operation text NOT NULL CHECK (operation IN ('Edit', 'Delete')),
    actor_id uuid NOT NULL REFERENCES staff_accounts(id),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'patient note management rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
