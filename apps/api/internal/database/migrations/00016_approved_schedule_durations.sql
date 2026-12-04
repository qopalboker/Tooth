-- +goose Up
-- Preserve historical revisions written before OD-05. New writes must comply.
ALTER TABLE clinic_schedule_revisions
    ADD CONSTRAINT clinic_schedule_approved_duration
    CHECK (default_duration_minutes IN (30, 45, 60, 90, 120)) NOT VALID;

-- +goose Down
ALTER TABLE clinic_schedule_revisions DROP CONSTRAINT clinic_schedule_approved_duration;
