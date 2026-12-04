-- +goose Up
CREATE TABLE refund_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_attempt_id uuid NOT NULL UNIQUE REFERENCES payment_attempts(id),
    reason text NOT NULL CHECK (reason IN ('unallocated_payment', 'cancelled_while_blocked')),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    approved_at timestamptz,
    refunded_at timestamptz,
    comment text CHECK (char_length(comment) <= 500),
    CHECK (refunded_at IS NULL OR approved_at IS NOT NULL),
    CHECK (comment IS NULL OR refunded_at IS NOT NULL)
);

CREATE TABLE refund_request_actions (
    refund_request_id uuid NOT NULL REFERENCES refund_requests(id),
    action text NOT NULL CHECK (action IN ('approved', 'manual_completion')),
    actor_id uuid NOT NULL REFERENCES staff_accounts(id),
    actor_role text NOT NULL CHECK (actor_role IN ('doctor','assistant','secretary','superadmin')),
    request_key text NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (refund_request_id, action),
    UNIQUE (actor_id, request_key)
);

-- Preserve verified payments from an API running migration 20 before upgrade.
INSERT INTO refund_requests(payment_attempt_id,reason)
SELECT p.id, CASE WHEN p.status='needs_refund' THEN 'unallocated_payment' ELSE 'cancelled_while_blocked' END
FROM payment_attempts p JOIN calendar_claims c ON c.id=p.appointment_request_id
WHERE p.status='needs_refund' OR p.status='applied' AND c.status='cancelled';

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'manual refund rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
