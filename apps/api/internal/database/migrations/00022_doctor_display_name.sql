-- +goose Up
ALTER TABLE staff_accounts ADD COLUMN doctor_display_name text CONSTRAINT staff_doctor_display_name CHECK (
    doctor_display_name IS NULL OR (
        role = 'doctor' AND char_length(doctor_display_name) BETWEEN 1 AND 120
        AND doctor_display_name = btrim(doctor_display_name)
        AND lower(doctor_display_name) <> username
    )
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'doctor display name rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
