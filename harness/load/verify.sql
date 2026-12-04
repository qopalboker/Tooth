\set ON_ERROR_STOP on
WITH fixture_doctor AS (
    SELECT id FROM staff_accounts WHERE username = 'qa-load-' || :'run' || '-doctor'
), eligible AS (
    SELECT id, conversation_id FROM visit_eligibilities WHERE doctor_id IN (SELECT id FROM fixture_doctor)
), summaries AS (
    SELECT id FROM booking_attempts WHERE eligibility_id IN (SELECT id FROM eligible)
), requests AS (
    SELECT r.id, c.status, c.starts_at, c.ends_at FROM appointment_requests r
    JOIN calendar_claims c USING (id)
    WHERE r.booking_attempt_id IN (SELECT id FROM summaries)
), counts AS (
    SELECT
        (SELECT count(*) FROM eligible) AS eligible_patients,
        (SELECT count(*) FROM summaries) AS summaries,
        (SELECT count(*) FROM requests) AS requests,
        (SELECT count(*) FROM requests WHERE status = 'pending_review') AS valid_requests,
        (SELECT count(*) FROM requests a JOIN requests b ON a.id < b.id
            AND tstzrange(a.starts_at, a.ends_at, '[)') && tstzrange(b.starts_at, b.ends_at, '[)')) AS overlapping_pairs,
        (SELECT count(*) FROM payment_attempts WHERE appointment_request_id IN (SELECT id FROM requests)) AS payment_attempts,
        (SELECT count(*) FROM chat_messages WHERE conversation_id IN (SELECT conversation_id FROM eligible)) AS messages,
        (SELECT count(*) FROM message_attachments WHERE conversation_id IN (SELECT conversation_id FROM eligible)) AS message_files
)
SELECT *, eligible_patients = :expected_patients AND
    summaries = :expected_summaries AND requests = :expected_requests AND valid_requests = :expected_requests AND
    overlapping_pairs = 0 AND payment_attempts = 0 AND messages >= :min_messages AND message_files >= :min_files AS passes
FROM counts \gset
\echo eligible_patients=:eligible_patients summaries=:summaries requests=:requests valid_requests=:valid_requests overlaps=:overlapping_pairs payment_attempts=:payment_attempts messages=:messages message_files=:message_files
\if :passes
\else
    DO $$ BEGIN RAISE EXCEPTION 'fixture persistence check failed'; END $$;
\endif
