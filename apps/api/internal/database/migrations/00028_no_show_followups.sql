-- +goose Up
ALTER TABLE calendar_claims DROP CONSTRAINT calendar_claims_status_check,
    ADD CONSTRAINT calendar_claims_status_check CHECK (status IN
        ('payment_hold', 'pending_review', 'confirmed', 'rejected', 'cancelled', 'expired', 'no_show'));

ALTER TABLE appointments DROP CONSTRAINT appointments_source_check,
    ADD CONSTRAINT appointments_source_check CHECK (source IN
        ('patient_booking', 'staff_manual', 'no_show_replacement'));

ALTER TABLE refund_requests DROP CONSTRAINT refund_requests_reason_check,
    ADD CONSTRAINT refund_requests_reason_check CHECK (reason IN
        ('unallocated_payment', 'cancelled_while_blocked', 'cancelled_by_patient', 'cancelled_by_doctor', 'no_show'));

CREATE TABLE appointment_no_show_followups (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    appointment_id uuid NOT NULL UNIQUE REFERENCES appointments(id),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN
        ('pending', 'reschedule_open', 'rescheduled', 'refund_requested')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    replacement_id uuid UNIQUE REFERENCES appointments(id),
    refund_id uuid UNIQUE REFERENCES refund_requests(id),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((status = 'rescheduled') = (replacement_id IS NOT NULL)),
    CHECK ((status = 'refund_requested') = (refund_id IS NOT NULL)),
    CHECK (replacement_id IS NULL OR replacement_id <> appointment_id)
);

CREATE INDEX appointment_no_show_followups_history
    ON appointment_no_show_followups(created_at DESC, id DESC);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'No-show follow-up rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
