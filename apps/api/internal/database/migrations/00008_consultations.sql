-- +goose Up
CREATE TABLE conversations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    patient_id uuid NOT NULL REFERENCES patients(id),
    tooth_selection text NOT NULL CHECK (tooth_selection IN ('selected', 'unknown')),
    tooth_ids integer[] NOT NULL CHECK (
        tooth_ids <@ ARRAY[11,12,13,14,15,16,17,18,21,22,23,24,25,26,27,28,
                           31,32,33,34,35,36,37,38,41,42,43,44,45,46,47,48]
        AND (tooth_selection = 'unknown') = (cardinality(tooth_ids) = 0)
    ),
    issue_type text NOT NULL CHECK (issue_type IN ('tooth_pain', 'after_root_canal', 'other')),
    title text NOT NULL,
    description text NOT NULL CHECK (char_length(description) <= 1000),
    consent_version text NOT NULL,
    consent_locale text NOT NULL CHECK (consent_locale IN ('fa', 'en')),
    consented_at timestamptz NOT NULL DEFAULT now(),
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'closed')),
    closed_reason text CHECK (closed_reason IN ('patient', 'staff', 'blocked')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((status = 'closed') = (closed_reason IS NOT NULL)),
    UNIQUE (patient_id, id)
);

CREATE UNIQUE INDEX conversations_one_active_per_concern
    ON conversations (patient_id, tooth_selection, tooth_ids, issue_type) WHERE status = 'active';
CREATE INDEX conversations_patient_order ON conversations (patient_id, created_at DESC, id DESC);

CREATE TABLE consultation_submissions (
    patient_id uuid NOT NULL,
    request_key text NOT NULL,
    payload_digest bytea NOT NULL CHECK (octet_length(payload_digest) = 32),
    conversation_id uuid NOT NULL,
    outcome text NOT NULL CHECK (outcome IN ('created', 'redirected')),
    PRIMARY KEY (patient_id, request_key),
    FOREIGN KEY (patient_id, conversation_id) REFERENCES conversations(patient_id, id)
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'consultation rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
