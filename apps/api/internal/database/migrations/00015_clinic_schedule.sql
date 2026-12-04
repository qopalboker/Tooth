-- +goose Up
CREATE TABLE clinic_schedule_revisions (
    version bigint PRIMARY KEY CHECK (version > 0),
    default_duration_minutes integer NOT NULL CHECK (default_duration_minutes BETWEEN 1 AND 1440),
    weekly_rules jsonb NOT NULL CHECK (jsonb_typeof(weekly_rules) = 'array'),
    date_exceptions jsonb NOT NULL CHECK (jsonb_typeof(date_exceptions) = 'array'),
    actor_id uuid REFERENCES staff_accounts(id),
    actor_role text,
    occurred_at timestamptz,
    request_key text,
    payload_hash bytea,
    UNIQUE (actor_id, request_key),
    CHECK (
        (version = 1 AND actor_id IS NULL AND actor_role IS NULL AND occurred_at IS NULL
            AND request_key IS NULL AND payload_hash IS NULL)
        OR
        (version > 1 AND actor_id IS NOT NULL AND actor_role IS NOT NULL AND actor_role = 'superadmin'
            AND occurred_at IS NOT NULL AND request_key IS NOT NULL
            AND payload_hash IS NOT NULL AND octet_length(payload_hash) = 32)
    )
);

INSERT INTO clinic_schedule_revisions (version, default_duration_minutes, weekly_rules, date_exceptions)
VALUES (1, 60, '[]', '[]');

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'clinic schedule rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
