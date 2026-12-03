-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION notify_staff_new_appointment_request() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO staff_conversation_notifications (recipient_id, outbox_id)
    SELECT id, NEW.id FROM staff_accounts
    WHERE enabled AND role IN ('doctor', 'assistant', 'secretary', 'superadmin');
    RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TRIGGER outbox_staff_appointment_request_notification AFTER INSERT ON outbox_events
FOR EACH ROW WHEN (NEW.kind='appointment_request.changed'
    AND NEW.payload->>'request_type' IN ('booking','reschedule','cancel'))
EXECUTE FUNCTION notify_staff_new_appointment_request();

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'staff appointment notification rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
