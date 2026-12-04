-- +goose Up
ALTER TABLE appointment_requests ADD COLUMN version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    ADD COLUMN decision_reason text;

CREATE TABLE appointments (
    id uuid PRIMARY KEY REFERENCES calendar_claims(id),
    patient_id uuid NOT NULL REFERENCES patients(id),
    booking_request_id uuid UNIQUE REFERENCES appointment_requests(id),
    source text NOT NULL CHECK (source IN ('patient_booking', 'staff_manual')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((source='patient_booking') = (booking_request_id IS NOT NULL)),
    CHECK (booking_request_id IS NULL OR booking_request_id=id)
);
CREATE INDEX appointments_patient ON appointments(patient_id, created_at DESC);

INSERT INTO appointments(id,patient_id,booking_request_id,source)
SELECT r.id,b.patient_id,r.id,'patient_booking' FROM appointment_requests r
JOIN calendar_claims c ON c.id=r.id JOIN booking_attempts b ON b.id=r.booking_attempt_id
WHERE c.status='confirmed';

CREATE TABLE appointment_changes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    appointment_id uuid NOT NULL REFERENCES appointments(id),
    kind text NOT NULL CHECK (kind IN ('reschedule','cancel')),
    status text NOT NULL CHECK (status IN ('pending_review','approved','rejected','cancelled','needs_alternative')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    previous_start timestamptz NOT NULL,
    requested_start timestamptz,
    reason text,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((kind='reschedule') = (requested_start IS NOT NULL)),
    CHECK (kind='reschedule' OR status<>'needs_alternative')
);
CREATE UNIQUE INDEX appointment_one_pending_change ON appointment_changes(appointment_id)
    WHERE status IN ('pending_review','needs_alternative');
CREATE INDEX appointment_change_history ON appointment_changes(appointment_id,created_at DESC);

CREATE TABLE appointment_operations (
    actor_realm text NOT NULL CHECK (actor_realm IN ('patient','staff')),
    actor_id uuid NOT NULL,
    actor_role text,
    request_key text NOT NULL,
    target_type text NOT NULL,
    target_id uuid NOT NULL,
    payload jsonb NOT NULL,
    result jsonb NOT NULL,
    status_before text NOT NULL,
    status_after text NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (actor_realm,actor_id,request_key),
    CHECK ((actor_realm='staff') = (actor_role IS NOT NULL))
);

ALTER TABLE refund_requests DROP CONSTRAINT refund_requests_reason_check,
    ADD CONSTRAINT refund_requests_reason_check CHECK
        (reason IN ('unallocated_payment','cancelled_while_blocked','cancelled_by_patient','cancelled_by_doctor'));

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'appointment workflow rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
