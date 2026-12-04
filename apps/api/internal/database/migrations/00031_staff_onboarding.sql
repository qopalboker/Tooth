-- +goose Up
ALTER TABLE staff_accounts DROP CONSTRAINT staff_doctor_display_name;
ALTER TABLE staff_accounts RENAME COLUMN doctor_display_name TO display_name;
ALTER TABLE staff_accounts
    ADD CONSTRAINT staff_display_name CHECK (
        display_name IS NULL OR (char_length(display_name) BETWEEN 1 AND 120
            AND display_name = btrim(display_name) AND lower(display_name) <> username)
    ),
    ADD COLUMN first_name text NOT NULL DEFAULT '',
    ADD COLUMN last_name text NOT NULL DEFAULT '',
    ADD COLUMN contact_email text NOT NULL DEFAULT '',
    ADD COLUMN specialty text NOT NULL DEFAULT '',
    ADD COLUMN onboarding_required boolean NOT NULL DEFAULT true,
    ADD COLUMN password_change_required boolean NOT NULL DEFAULT false,
    ADD COLUMN development_fixture boolean NOT NULL DEFAULT false,
    ADD COLUMN profile_complete boolean GENERATED ALWAYS AS (
        first_name <> '' AND last_name <> '' AND contact_email <> ''
        AND (role = 'superadmin' OR display_name IS NOT NULL)
        AND (role <> 'doctor' OR specialty <> '')
    ) STORED;

-- Existing staff who already signed in may fill in their profile in settings.
UPDATE staff_accounts a SET onboarding_required=false WHERE EXISTS (
    SELECT 1 FROM staff_security_events e WHERE e.actor_id=a.id AND e.action='login_succeeded'
);

ALTER TABLE staff_security_events DROP CONSTRAINT staff_security_events_action_check;
ALTER TABLE staff_security_events ADD CONSTRAINT staff_security_events_action_check CHECK (action IN (
    'login_succeeded', 'login_failed', 'logout', 'account_created', 'account_updated',
    'username_changed', 'password_reset', 'password_changed', 'role_changed',
    'profile_updated', 'display_name_changed', 'superadmin_bootstrapped'
));

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'staff onboarding rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
