-- +goose Up
ALTER TABLE attachments
    ADD COLUMN voice_duration_ms integer,
    ADD COLUMN voice_playback_bytes bigint CHECK (voice_playback_bytes > 0),
    ADD COLUMN voice_retry_at timestamptz NOT NULL DEFAULT '-infinity',
    ADD CONSTRAINT attachments_voice_media_check CHECK (
        COALESCE(content_type IN ('audio/webm', 'audio/mp4'), false) = (voice_duration_ms IS NOT NULL)
        AND (voice_duration_ms IS NULL OR (voice_duration_ms BETWEEN 1 AND 300000 AND upload_purpose = 'message'))
        AND (voice_playback_bytes IS NULL OR voice_duration_ms IS NOT NULL)
    );

CREATE INDEX attachments_pending_voice ON attachments (voice_retry_at, created_at, id)
    WHERE voice_duration_ms IS NOT NULL AND voice_playback_bytes IS NULL;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'voice message rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
