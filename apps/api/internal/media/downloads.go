package media

import (
	"context"
	"errors"
	"io"
	"path"
	"regexp"
	"strings"
	"time"

	"bita.invalid/clinic/api/internal/identity"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

var ErrRange = errors.New("invalid_range")
var ErrPlaybackPending = errors.New("voice_playback_pending")
var singleRange = regexp.MustCompile(`^bytes=([0-9]{1,14}-[0-9]{0,14}|-[0-9]{1,14})$`)

type Content struct {
	Attachment
	Body         io.ReadCloser
	Length       int64
	ContentRange string
}

func (s *Service) OpenContent(ctx context.Context, actor Actor, id, rangeHeader string, playback bool) (Content, error) {
	reader, err := s.reader(ctx, actor, identity.ConversationRead)
	if err != nil {
		return Content{}, err
	}
	if !identity.ValidID(id) {
		return Content{}, identity.ErrNotFound
	}
	var result Content
	var storageID, patientID string
	var playbackSize int64
	err = s.db.QueryRowContext(ctx, `SELECT a.id,a.filename,a.content_type,a.byte_size,a.storage_id,a.patient_id,COALESCE(a.voice_playback_bytes,0)
		FROM attachments a JOIN linked_chat_attachments l ON l.attachment_id=a.id
		WHERE a.id=$1 AND ($2='' OR a.patient_id=NULLIF($2,'')::uuid)`, id, reader.patientID).
		Scan(&result.ID, &result.Filename, &result.ContentType, &result.ByteSize, &storageID, &patientID, &playbackSize)
	if err != nil {
		return Content{}, notFound(err)
	}
	key := objectKey(storageID)
	if playback {
		result.ContentType = alternateVoiceType(result.ContentType)
		if result.ContentType == "" {
			return Content{}, identity.ErrNotFound
		}
		if playbackSize == 0 {
			return Content{}, ErrPlaybackPending
		}
		extension := ".webm"
		if result.ContentType == audioMP4 {
			extension = ".m4a"
		}
		result.Filename = strings.TrimSuffix(result.Filename, path.Ext(result.Filename)) + extension
		result.ByteSize = playbackSize
		key = playbackKey(storageID)
	}
	input := &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)}
	if rangeHeader != "" {
		if !singleRange.MatchString(rangeHeader) {
			return result, ErrRange
		}
		input.Range = aws.String(rangeHeader)
	}
	downloadCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	response, err := s.storage.GetObject(downloadCtx, input)
	if err != nil {
		cancel()
		var apiError smithy.APIError
		if errors.As(err, &apiError) && apiError.ErrorCode() == "InvalidRange" {
			return result, ErrRange
		}
		return Content{}, err
	}
	if reader.staff.ID != "" {
		_, err := s.db.ExecContext(ctx, `INSERT INTO patient_staff_activity (patient_id,actor_id,actor_role,section,action)
			VALUES ($1,$2,$3,'conversation','attachment_downloaded')`, patientID, reader.staff.ID, reader.staff.Role)
		if err != nil {
			_ = response.Body.Close()
			cancel()
			return Content{}, err
		}
	}
	result.Body = &downloadBody{ReadCloser: response.Body, cancel: cancel}
	result.Length = aws.ToInt64(response.ContentLength)
	result.ContentRange = aws.ToString(response.ContentRange)
	return result, nil
}

type downloadBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (body *downloadBody) Close() error {
	defer body.cancel()
	return body.ReadCloser.Close()
}
