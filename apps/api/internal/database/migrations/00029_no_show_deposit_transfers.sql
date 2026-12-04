-- +goose Up
CREATE TABLE no_show_deposit_transfers (
    replacement_id uuid PRIMARY KEY REFERENCES appointment_no_show_followups(replacement_id),
    payment_attempt_id uuid NOT NULL UNIQUE REFERENCES payment_attempts(id),
    actor_realm text NOT NULL,
    actor_id uuid NOT NULL,
    request_key text NOT NULL,
    UNIQUE (actor_realm, actor_id, request_key),
    FOREIGN KEY (actor_realm, actor_id, request_key)
        REFERENCES appointment_operations(actor_realm, actor_id, request_key)
);

-- Keep the original charge on its booking request and resolve which visit it funds.
CREATE VIEW appointment_deposit_payments AS
SELECT p.appointment_request_id AS appointment_id, p.id AS payment_attempt_id, false AS transferred
FROM payment_attempts p
WHERE p.status='applied'
    AND NOT EXISTS (SELECT 1 FROM no_show_deposit_transfers t WHERE t.payment_attempt_id=p.id)
UNION ALL
SELECT t.replacement_id, t.payment_attempt_id, true
FROM no_show_deposit_transfers t;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'No-show deposit transfer rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
