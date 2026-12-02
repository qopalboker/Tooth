-- +goose Up
CREATE EXTENSION IF NOT EXISTS btree_gist WITH SCHEMA public;

CREATE TABLE clinic_service_durations (
    service_code text PRIMARY KEY CHECK (service_code ~ '^[a-z][a-z0-9_]{0,62}$'),
    duration_minutes integer NOT NULL CHECK (duration_minutes IN (30, 45, 60, 90, 120))
);

CREATE TABLE calendar_claims (
    id uuid PRIMARY KEY,
    doctor_id uuid NOT NULL REFERENCES staff_accounts(id),
    service_code text NOT NULL CHECK (service_code ~ '^[a-z][a-z0-9_]{0,62}$'),
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    status text NOT NULL CHECK (status IN
        ('payment_hold', 'pending_review', 'confirmed', 'rejected', 'cancelled', 'expired')),
    expires_at timestamptz,
    CHECK (ends_at - starts_at IN (interval '30 min', interval '45 min', interval '60 min',
                                    interval '90 min', interval '120 min')),
    CHECK (expires_at IS NULL OR expires_at <= starts_at),
    CHECK (status <> 'payment_hold' OR expires_at IS NOT NULL),
    CHECK (status <> 'confirmed' OR expires_at IS NULL),
    EXCLUDE USING gist (
        doctor_id public.gist_uuid_ops WITH =,
        tstzrange(starts_at, ends_at, '[)') WITH &&
    ) WHERE (status IN ('payment_hold', 'pending_review', 'confirmed'))
);

CREATE INDEX calendar_claims_doctor_expiry
    ON calendar_claims (doctor_id, expires_at) WHERE status IN ('payment_hold', 'pending_review');
CREATE INDEX calendar_claims_visit_time
    ON calendar_claims (starts_at) WHERE status IN ('pending_review', 'confirmed');

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'calendar capacity rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
