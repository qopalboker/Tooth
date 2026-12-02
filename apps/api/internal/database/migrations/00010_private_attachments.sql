-- +goose Up
CREATE TABLE attachments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    patient_id uuid NOT NULL,
    conversation_id uuid NOT NULL,
    uploader_realm text NOT NULL CHECK (uploader_realm IN ('patient', 'staff')),
    uploader_id uuid NOT NULL,
    upload_key text NOT NULL,
    storage_id uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    filename text NOT NULL CHECK (char_length(filename) BETWEEN 1 AND 255),
    byte_size bigint NOT NULL CHECK (byte_size BETWEEN 1 AND 50000000),
    mime_hint text NOT NULL,
    content_type text,
    content_digest bytea CHECK (octet_length(content_digest) = 32),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (uploader_realm, uploader_id, upload_key),
    UNIQUE (patient_id, conversation_id, id),
    FOREIGN KEY (patient_id, conversation_id) REFERENCES conversations(patient_id, id),
    CHECK ((content_type IS NULL) = (content_digest IS NULL))
);

CREATE TABLE consultation_attachments (
    patient_id uuid NOT NULL,
    conversation_id uuid NOT NULL,
    attachment_id uuid NOT NULL UNIQUE,
    position smallint NOT NULL CHECK (position BETWEEN 1 AND 10),
    PRIMARY KEY (conversation_id, position),
    FOREIGN KEY (patient_id, conversation_id, attachment_id)
        REFERENCES attachments(patient_id, conversation_id, id)
);

CREATE INDEX attachments_patient_order ON attachments(patient_id, created_at DESC, id DESC);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'attachment rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
