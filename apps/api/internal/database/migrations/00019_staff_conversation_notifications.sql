-- +goose Up
CREATE TABLE staff_conversation_notifications (
    recipient_id uuid NOT NULL REFERENCES staff_accounts(id),
    outbox_id bigint NOT NULL REFERENCES outbox_events(id) ON DELETE CASCADE,
    read_at timestamptz,
    PRIMARY KEY (recipient_id, outbox_id)
);

-- +goose StatementBegin
CREATE FUNCTION notify_staff_conversation_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO staff_conversation_notifications (recipient_id, outbox_id)
    SELECT id, NEW.id FROM staff_accounts
    WHERE enabled AND role IN ('doctor', 'assistant', 'secretary');
    RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TRIGGER outbox_staff_conversation_notification AFTER INSERT ON outbox_events
FOR EACH ROW WHEN (NEW.kind IN ('conversation.created', 'conversation.reopened'))
EXECUTE FUNCTION notify_staff_conversation_event();

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'staff notification rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
