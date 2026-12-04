-- +goose Up
CREATE TABLE sms_unread_periods (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id uuid NOT NULL REFERENCES conversations(id),
    closed_at timestamptz
);
CREATE UNIQUE INDEX sms_one_open_unread_period ON sms_unread_periods(conversation_id)
    WHERE closed_at IS NULL;

CREATE TABLE patient_sms_jobs (
    -- Kavenegar's localid is a Long scoped to the provider account.
    id bigint PRIMARY KEY DEFAULT (1 + ('x' || left(replace(gen_random_uuid()::text, '-', ''), 15))::bit(60)::bigint),
    dedupe_key text NOT NULL UNIQUE,
    patient_id uuid NOT NULL REFERENCES patients(id),
    kind text NOT NULL CHECK (kind IN (
        'booking_registered','booking_confirmed','booking_rejected','time_changed',
        'reschedule_pending','reschedule_rejected','cancellation_rejected','appointment_cancelled','booking_cancelled',
        'appointment_reminder','chat_unread_first','chat_unread_second'
    )),
    unread_period_id uuid REFERENCES sms_unread_periods(id),
    appointment_id uuid REFERENCES appointments(id),
    visit_starts_at timestamptz,
    due_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    retry_at timestamptz,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 5),
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','accepted','cancelled','failed')),
    accepted_at timestamptz,
    CHECK ((state = 'accepted') = (accepted_at IS NOT NULL)),
    CHECK ((kind IN ('chat_unread_first','chat_unread_second')) = (unread_period_id IS NOT NULL)),
    CHECK ((kind = 'appointment_reminder') = (appointment_id IS NOT NULL AND visit_starts_at IS NOT NULL)),
    UNIQUE (unread_period_id, kind),
    UNIQUE (appointment_id, visit_starts_at)
);
CREATE INDEX patient_sms_due ON patient_sms_jobs ((COALESCE(retry_at,due_at)),id) WHERE state='pending';
CREATE INDEX patient_sms_due_by_patient ON patient_sms_jobs (patient_id,(COALESCE(retry_at,due_at)),id)
    WHERE state='pending';

-- +goose StatementBegin
CREATE FUNCTION sync_chat_sms_period() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    period_id uuid;
BEGIN
    IF NEW.patient_read_seq >= NEW.last_staff_seq THEN
        UPDATE sms_unread_periods SET closed_at=clock_timestamp()
        WHERE conversation_id=NEW.id AND closed_at IS NULL RETURNING id INTO period_id;
        IF period_id IS NOT NULL THEN
            UPDATE patient_sms_jobs SET state='cancelled'
            WHERE unread_period_id=period_id AND state='pending';
        END IF;
    ELSIF NEW.last_staff_seq > OLD.last_staff_seq THEN
        INSERT INTO sms_unread_periods(conversation_id) VALUES(NEW.id)
        ON CONFLICT(conversation_id) WHERE closed_at IS NULL DO NOTHING RETURNING id INTO period_id;
        IF period_id IS NOT NULL THEN
            INSERT INTO patient_sms_jobs(dedupe_key,patient_id,kind,unread_period_id,due_at)
            VALUES('chat-first:'||period_id,NEW.patient_id,'chat_unread_first',period_id,
                clock_timestamp()+interval '20 minutes');
        END IF;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TRIGGER conversation_sms_period AFTER UPDATE OF last_staff_seq,patient_read_seq ON conversations
FOR EACH ROW WHEN (OLD.last_staff_seq IS DISTINCT FROM NEW.last_staff_seq
    OR OLD.patient_read_seq IS DISTINCT FROM NEW.patient_read_seq)
EXECUTE FUNCTION sync_chat_sms_period();

-- +goose StatementBegin
CREATE FUNCTION sync_appointment_sms_reminder() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    owner_id uuid;
    visit_start timestamptz;
    claim_status text;
BEGIN
    SELECT a.patient_id,c.starts_at,c.status INTO owner_id,visit_start,claim_status
    FROM appointments a JOIN calendar_claims c ON c.id=a.id WHERE a.id=NEW.id;
    IF NOT FOUND THEN
        RETURN NEW;
    END IF;

    UPDATE patient_sms_jobs SET state='cancelled'
    WHERE appointment_id=NEW.id AND state='pending'
        AND (claim_status<>'confirmed' OR visit_starts_at<>visit_start);

    IF claim_status='confirmed' AND visit_start-interval '24 hours' >= clock_timestamp() THEN
        INSERT INTO patient_sms_jobs(dedupe_key,patient_id,kind,appointment_id,visit_starts_at,due_at)
        VALUES('appointment-reminder:'||NEW.id||':'||extract(epoch FROM visit_start),
            owner_id,'appointment_reminder',NEW.id,visit_start,visit_start-interval '24 hours')
        ON CONFLICT(appointment_id,visit_starts_at) DO UPDATE SET state='pending'
        WHERE patient_sms_jobs.state='cancelled';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TRIGGER calendar_claim_sms_reminder AFTER UPDATE OF status,starts_at ON calendar_claims
FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status OR OLD.starts_at IS DISTINCT FROM NEW.starts_at)
EXECUTE FUNCTION sync_appointment_sms_reminder();

CREATE TRIGGER new_appointment_sms_reminder AFTER INSERT ON appointments
FOR EACH ROW EXECUTE FUNCTION sync_appointment_sms_reminder();

-- Existing confirmed visits retain future reminder windows. No historical event is replayed.
INSERT INTO patient_sms_jobs(dedupe_key,patient_id,kind,appointment_id,visit_starts_at,due_at)
SELECT 'appointment-reminder:'||a.id||':'||extract(epoch FROM c.starts_at), a.patient_id,
    'appointment_reminder',a.id,c.starts_at,c.starts_at-interval '24 hours'
FROM appointments a JOIN calendar_claims c ON c.id=a.id
WHERE c.status='confirmed' AND c.starts_at-interval '24 hours' >= clock_timestamp();

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'patient SMS rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
