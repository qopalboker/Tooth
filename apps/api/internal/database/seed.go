package database

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"

	"bita.invalid/clinic/api/internal/platform"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

//go:embed fixtures/foundation.json
var foundation []byte

func Seed(ctx context.Context, environment string, services *platform.Services) error {
	if environment != "development" {
		return fmt.Errorf("fixture seed requires BITA_ENV=development")
	}

	bucket := aws.String(services.Bucket())
	head := &s3.HeadBucketInput{Bucket: bucket}
	_, err := services.S3.HeadBucket(ctx, head)
	if err != nil {
		var response *smithyhttp.ResponseError
		if !errors.As(err, &response) || response.HTTPStatusCode() != 404 {
			return fmt.Errorf("check fixture bucket")
		}
		_, err = services.S3.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: bucket})
		if err != nil {
			if _, err := services.S3.HeadBucket(ctx, head); err != nil {
				return fmt.Errorf("create fixture bucket")
			}
		}
	}
	_, err = services.S3.PutObject(ctx, &s3.PutObjectInput{
		Bucket: bucket, Key: aws.String("fixtures/foundation.json"),
		Body: bytes.NewReader(foundation), ContentType: aws.String("application/json"),
	})
	if err != nil {
		return fmt.Errorf("write fixture object")
	}
	_, err = services.DB.ExecContext(ctx, `
		INSERT INTO outbox_events (dedupe_key, kind, payload, dispatched_at)
		VALUES ('foundation-fixture-v1', 'foundation.fixture', $1::jsonb, current_timestamp)
		ON CONFLICT (dedupe_key) DO NOTHING`, string(foundation))
	if err != nil {
		return fmt.Errorf("write fixture row")
	}
	return nil
}
