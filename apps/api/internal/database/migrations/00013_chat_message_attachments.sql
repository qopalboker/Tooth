-- +goose Up
ALTER TABLE attachments ADD COLUMN upload_purpose text NOT NULL DEFAULT 'initial'
    CHECK (upload_purpose IN ('initial', 'message'));

ALTER TABLE chat_messages DROP CONSTRAINT chat_messages_body_check,
    ADD CONSTRAINT chat_message_body_size CHECK (char_length(body) <= 3000);

CREATE TABLE message_attachments (
    patient_id uuid NOT NULL,
    conversation_id uuid NOT NULL,
    message_id uuid NOT NULL,
    attachment_id uuid NOT NULL UNIQUE,
    position smallint NOT NULL CHECK (position BETWEEN 1 AND 10),
    PRIMARY KEY (message_id, position),
    FOREIGN KEY (conversation_id, message_id) REFERENCES chat_messages(conversation_id,id),
    FOREIGN KEY (patient_id, conversation_id, attachment_id)
        REFERENCES attachments(patient_id, conversation_id, id)
);

CREATE VIEW linked_chat_attachments AS
    SELECT attachment_id FROM consultation_attachments
    UNION ALL SELECT attachment_id FROM message_attachments;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'chat message attachment rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
