-- +goose Up
ALTER TABLE refund_requests
    ADD COLUMN review_status text NOT NULL DEFAULT 'pending_review'
        CHECK (review_status IN ('pending_review','waiting_unblock','needs_alternative','replacement_pending','rejected')),
    ADD COLUMN review_version bigint NOT NULL DEFAULT 1 CHECK (review_version > 0),
    ADD COLUMN decision_reason text CHECK (decision_reason IN ('patient_will_attend','late_cancellation')),
    ADD COLUMN original_starts_at timestamptz,
    ADD COLUMN replacement_change_id uuid UNIQUE REFERENCES appointment_changes(id),
    ADD CHECK ((review_status='replacement_pending') = (replacement_change_id IS NOT NULL));

CREATE TABLE refund_review_operations (
    actor_realm text NOT NULL CHECK (actor_realm IN ('patient','staff')),
    actor_id uuid NOT NULL,
    actor_role text,
    request_key text NOT NULL,
    refund_id uuid NOT NULL REFERENCES refund_requests(id),
    payload jsonb NOT NULL,
    result jsonb NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (actor_realm,actor_id,request_key),
    CHECK ((actor_realm='staff') = (actor_role IS NOT NULL))
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'refund review rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
