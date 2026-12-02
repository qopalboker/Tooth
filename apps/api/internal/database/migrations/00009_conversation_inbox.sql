-- +goose Up
ALTER TABLE conversations
    ADD COLUMN last_patient_seq bigint NOT NULL DEFAULT 1 CHECK (last_patient_seq >= 1);

CREATE INDEX conversations_inbox_order ON conversations (created_at DESC, id DESC);

CREATE TABLE staff_conversation_reads (
    conversation_id uuid NOT NULL REFERENCES conversations(id),
    staff_id uuid NOT NULL REFERENCES staff_accounts(id),
    through_seq bigint NOT NULL CHECK (through_seq > 0),
    PRIMARY KEY (staff_id, conversation_id)
);

CREATE TABLE conversation_closures (
    conversation_id uuid NOT NULL REFERENCES conversations(id),
    actor_realm text NOT NULL CHECK (actor_realm IN ('patient', 'staff')),
    actor_id uuid NOT NULL,
    request_key text NOT NULL,
    expected_version bigint NOT NULL CHECK (expected_version > 0),
    resulting_version bigint NOT NULL CHECK (resulting_version > 0),
    PRIMARY KEY (actor_realm, actor_id, request_key)
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'conversation inbox rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
