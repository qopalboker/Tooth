-- +goose Up
CREATE TABLE appointment_requests (
    id uuid PRIMARY KEY REFERENCES calendar_claims(id),
    booking_attempt_id uuid NOT NULL UNIQUE REFERENCES booking_attempts(id),
    created_at timestamptz NOT NULL,
    hold_expires_at timestamptz,
    CHECK (hold_expires_at IS NULL OR hold_expires_at = created_at + interval '15 minutes')
);

CREATE TABLE payment_attempts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    appointment_request_id uuid NOT NULL REFERENCES appointment_requests(id),
    previous_id uuid,
    provider text NOT NULL,
    provider_id text,
    amount_toman integer NOT NULL CHECK (amount_toman > 0),
    status text NOT NULL DEFAULT 'creating' CHECK (status IN
        ('creating', 'creation_unknown', 'ready', 'started', 'unresolved', 'applied', 'needs_refund')),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    redirected_at timestamptz,
    returned_at timestamptz,
    check_lease_until timestamptz NOT NULL DEFAULT '-infinity',
    check_after timestamptz NOT NULL DEFAULT clock_timestamp(),
    verified_at timestamptz,
    bank_reference text,
    UNIQUE (provider, provider_id),
    UNIQUE (provider, bank_reference),
    UNIQUE (appointment_request_id, id),
    UNIQUE NULLS NOT DISTINCT (appointment_request_id, previous_id),
    FOREIGN KEY (appointment_request_id, previous_id) REFERENCES payment_attempts(appointment_request_id, id),
    CHECK ((status IN ('creating', 'creation_unknown')) = (provider_id IS NULL)),
    CHECK ((status IN ('applied', 'needs_refund')) = (verified_at IS NOT NULL AND bank_reference IS NOT NULL))
);
CREATE UNIQUE INDEX payment_attempts_applied ON payment_attempts (appointment_request_id) WHERE status = 'applied';
CREATE INDEX payment_attempts_reconcile ON payment_attempts (check_after)
    WHERE status IN ('started', 'unresolved');

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'appointment payment rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
