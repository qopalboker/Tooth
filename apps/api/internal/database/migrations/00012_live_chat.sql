-- +goose Up
ALTER TABLE conversations
    ADD COLUMN last_message_seq bigint NOT NULL DEFAULT 1 CHECK (last_message_seq >= 1),
    ADD COLUMN last_staff_seq bigint NOT NULL DEFAULT 0 CHECK (last_staff_seq >= 0),
    ADD COLUMN patient_read_seq bigint NOT NULL DEFAULT 0 CHECK (patient_read_seq BETWEEN 0 AND last_staff_seq),
    ADD COLUMN reopen_on_patient_message boolean NOT NULL DEFAULT false;

UPDATE conversations c SET reopen_on_patient_message=true
FROM patients p WHERE c.patient_id=p.id AND c.status='closed'
    AND (c.closed_reason='blocked' OR p.account_version>1);

CREATE TABLE chat_messages (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id uuid NOT NULL REFERENCES conversations(id),
    seq bigint NOT NULL CHECK (seq>1),
    sender_realm text NOT NULL CHECK (sender_realm IN ('patient', 'staff')),
    sender_id uuid NOT NULL,
    body text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 3000),
    reply_to uuid,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (conversation_id,id),
    UNIQUE (conversation_id,seq),
    FOREIGN KEY (conversation_id,reply_to) REFERENCES chat_messages(conversation_id,id)
);

CREATE TABLE chat_message_commands (
    sender_realm text NOT NULL CHECK (sender_realm IN ('patient', 'staff')),
    sender_id uuid NOT NULL,
    client_message_id uuid NOT NULL,
    source_conversation_id uuid NOT NULL REFERENCES conversations(id),
    conversation_id uuid NOT NULL REFERENCES conversations(id),
    payload_digest bytea NOT NULL CHECK (octet_length(payload_digest)=32),
    outcome text NOT NULL CHECK (outcome IN ('created', 'reopened', 'redirected')),
    message_id uuid,
    seq bigint,
    PRIMARY KEY (sender_realm,sender_id,client_message_id),
    FOREIGN KEY (conversation_id,message_id) REFERENCES chat_messages(conversation_id,id),
    CHECK ((outcome='redirected') = (message_id IS NULL AND seq IS NULL)),
    CHECK ((message_id IS NULL) = (seq IS NULL))
);

ALTER TABLE outbox_events ADD COLUMN stream_seq bigint, ADD COLUMN stream_event_id uuid;

CREATE TABLE chat_stream_clock (
    single boolean PRIMARY KEY CHECK (single),
    last_seq bigint NOT NULL CHECK (last_seq>=0)
);

INSERT INTO chat_stream_clock (single,last_seq) SELECT true,COALESCE(max(id),0) FROM outbox_events;

UPDATE outbox_events SET stream_seq=id, stream_event_id=gen_random_uuid()
WHERE kind IN ('conversation.created','conversation.changed','conversation.assignment.changed',
    'conversation.read.changed','conversation.reopened','message.created','appointment_request.changed');

CREATE UNIQUE INDEX outbox_chat_stream ON outbox_events(stream_seq) WHERE stream_seq IS NOT NULL;

-- This lock is held through commit. A later visible cursor cannot skip an
-- uncommitted event from another conversation or API replica.
-- +goose StatementBegin
CREATE FUNCTION sequence_chat_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.kind IN ('conversation.created','conversation.changed','conversation.assignment.changed',
        'conversation.read.changed','conversation.reopened','message.created','appointment_request.changed') THEN
        UPDATE chat_stream_clock SET last_seq=last_seq+1 WHERE single RETURNING last_seq INTO NEW.stream_seq;
        NEW.stream_event_id := gen_random_uuid();
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TRIGGER outbox_chat_stream_insert BEFORE INSERT ON outbox_events
FOR EACH ROW EXECUTE FUNCTION sequence_chat_event();

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'live chat rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
