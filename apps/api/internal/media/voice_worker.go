package media

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type VoiceWorker struct {
	db      *sql.DB
	storage *s3.Client
	bucket  string
}

func NewVoiceWorker(db *sql.DB, storage *s3.Client, bucket string) *VoiceWorker {
	return &VoiceWorker{db: db, storage: storage, bucket: bucket}
}

func (w *VoiceWorker) Run(ctx context.Context, logger *slog.Logger) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		worked, err := w.processVoice(ctx)
		if err != nil && ctx.Err() == nil {
			// Parser and storage errors can contain private paths or file metadata.
			logger.Warn("voice playback conversion deferred")
		}
		if !worked || err != nil {
			select {
			case <-ticker.C:
			case <-ctx.Done():
				return
			}
		}
	}
}

func (w *VoiceWorker) processVoice(ctx context.Context) (bool, error) {
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var id, storageID, contentType string
	var sourceSize int64
	err = tx.QueryRowContext(ctx, `SELECT a.id,a.storage_id,a.content_type,a.byte_size
		FROM attachments a JOIN message_attachments l ON l.attachment_id=a.id
		WHERE a.voice_duration_ms IS NOT NULL AND a.voice_playback_bytes IS NULL AND a.voice_retry_at<=now()
		ORDER BY a.voice_retry_at,a.created_at,a.id LIMIT 1 FOR UPDATE OF a SKIP LOCKED`).
		Scan(&id, &storageID, &contentType, &sourceSize)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	jobCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	size, err := w.convertVoice(jobCtx, storageID, contentType, sourceSize)
	if err != nil {
		_, retryErr := tx.ExecContext(ctx, `UPDATE attachments SET voice_retry_at=clock_timestamp()+interval '1 minute' WHERE id=$1`, id)
		if retryErr == nil {
			retryErr = tx.Commit()
		}
		return true, errors.Join(err, retryErr)
	}
	_, err = tx.ExecContext(ctx, `UPDATE attachments SET voice_playback_bytes=$2 WHERE id=$1`, id, size)
	if err != nil {
		return true, err
	}
	return true, tx.Commit()
}

func playbackKey(storageID string) string { return "private-chat-playback/" + storageID }

func alternateVoiceType(contentType string) string {
	switch contentType {
	case audioWebM:
		return audioMP4
	case audioMP4:
		return audioWebM
	default:
		return ""
	}
}

func (w *VoiceWorker) convertVoice(ctx context.Context, storageID, contentType string, sourceSize int64) (int64, error) {
	dir, err := os.MkdirTemp("", "bita-private-voice-*")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	source, err := os.Create(dir + "/original")
	if err != nil {
		return 0, err
	}
	defer source.Close()
	original, err := w.storage.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(w.bucket), Key: aws.String(objectKey(storageID)),
	})
	if err != nil {
		return 0, err
	}
	written, copyErr := io.Copy(source, io.LimitReader(original.Body, sourceSize+1))
	if err := errors.Join(copyErr, original.Body.Close()); err != nil {
		return 0, err
	}
	if written != sourceSize {
		return 0, io.ErrUnexpectedEOF
	}

	demuxer := "matroska"
	format := []string{"-c:a", "aac", "-movflags", "+faststart", "-f", "mp4"}
	if contentType == audioMP4 {
		demuxer = "mov"
		format = []string{"-c:a", "libopus", "-f", "webm"}
	}
	target := dir + "/playback"
	args := []string{"-nostdin", "-v", "error", "-xerror", "-protocol_whitelist", "file",
		"-f", demuxer, "-i", source.Name(), "-map", "0:a:0", "-map_metadata", "-1", "-map_chapters", "-1",
		"-ac", "1", "-ar", "48000", "-b:a", "32k"}
	args = append(args, format...)
	if err := mediaCommand(ctx, "ffmpeg", append(args, target)...).Run(); err != nil {
		return 0, err
	}
	playback, err := os.Open(target)
	if err != nil {
		return 0, err
	}
	defer playback.Close()
	info, err := playback.Stat()
	if err != nil {
		return 0, err
	}
	if info.Size() == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	_, err = w.storage.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(w.bucket), Key: aws.String(playbackKey(storageID)), Body: playback,
		ContentLength: aws.Int64(info.Size()), ContentType: aws.String(alternateVoiceType(contentType)),
	})
	return info.Size(), err
}
