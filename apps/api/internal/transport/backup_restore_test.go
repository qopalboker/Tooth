package transport

import (
	"bytes"
	"database/sql"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"bita.invalid/clinic/api/internal/platform"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func TestBackupRestore(t *testing.T) {
	if os.Getenv("BITA_TEST_BACKUP_RESTORE") != "1" {
		t.Skip("set BITA_TEST_BACKUP_RESTORE=1 with disposable loopback PostgreSQL, Redis and MinIO")
	}
	store, sourceBucket := mediaTestStorage(t)
	testAppointmentPaymentLifecycle(t, func(original *sql.DB) {
		ctx := t.Context()
		dir := t.TempDir()
		dump := filepath.Join(dir, "database.dump")
		var schema string
		if err := original.QueryRowContext(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
			t.Fatal(err)
		}
		source, err := url.Parse(os.Getenv("BITA_TEST_IDENTITY_DB"))
		if err != nil {
			t.Fatal("invalid fixture database URL")
		}
		run := func(name string, args ...string) {
			t.Helper()
			if out, err := exec.CommandContext(ctx, name, args...).CombinedOutput(); err != nil {
				t.Fatalf("%s failed: %v\n%s", name, err, out)
			}
		}

		const objectKey = "fixtures/private-example.txt"
		payload := []byte("synthetic BITA private backup fixture\n")
		putObject := func(bucket string, body io.Reader) {
			t.Helper()
			if _, err := store.PutObject(ctx, &s3.PutObjectInput{
				Bucket: aws.String(bucket), Key: aws.String(objectKey),
				Body: body, ContentType: aws.String("text/plain"),
			}); err != nil {
				t.Fatal(err)
			}
		}
		getObject := func(bucket string) []byte {
			t.Helper()
			object, err := store.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(objectKey)})
			if err != nil {
				t.Fatal(err)
			}
			defer object.Body.Close()
			data, err := io.ReadAll(object.Body)
			if err != nil || aws.ToString(object.ContentType) != "text/plain" {
				t.Fatalf("private object body or metadata unavailable: %v", err)
			}
			return data
		}

		// Freeze writes in the isolated test before taking both copies.
		putObject(sourceBucket, bytes.NewReader(payload))
		objectBackup := filepath.Join(dir, "private-example.txt")
		if err := os.WriteFile(objectBackup, getObject(sourceBucket), 0600); err != nil {
			t.Fatal(err)
		}
		run("pg_dump", "--format=custom", "--no-owner", "--schema", schema, "--file", dump, source.String())

		destination := *source
		databaseName := strings.Replace(schema, "identity_test_", "restore_test_", 1)
		destination.Path = "/" + databaseName
		run("createdb", "--maintenance-db="+source.String(), databaseName)
		t.Cleanup(func() {
			if out, err := exec.Command("dropdb", "--maintenance-db="+source.String(), databaseName).CombinedOutput(); err != nil {
				t.Errorf("clean up temporary restore database: %v\n%s", err, out)
			}
		})
		run("psql", "-X", "--set", "ON_ERROR_STOP=1", "-d", destination.String(), "-c", "CREATE EXTENSION btree_gist")
		run("pg_restore", "--exit-on-error", "--single-transaction", "--no-owner", "-d", destination.String(), dump)

		query := destination.Query()
		query.Set("search_path", schema)
		destination.RawQuery = query.Encode()
		restored, err := platform.OpenDatabase(destination.String())
		if err != nil {
			t.Fatal(err)
		}
		defer restored.Close()

		for _, table := range []string{"appointment_requests", "calendar_claims", "payment_attempts", "refund_requests", "refund_request_actions", "patient_sms_jobs"} {
			var sourceCount, restoredCount int
			var sourceDigest, restoredDigest string
			statement := "SELECT count(*), md5(COALESCE(jsonb_agg(to_jsonb(row) ORDER BY to_jsonb(row)::text)::text,'')) FROM " + table + " row"
			if err := original.QueryRowContext(ctx, statement).Scan(&sourceCount, &sourceDigest); err != nil {
				t.Fatal(err)
			}
			if err := restored.QueryRowContext(ctx, statement).Scan(&restoredCount, &restoredDigest); err != nil {
				t.Fatal(err)
			}
			if sourceCount == 0 || restoredCount != sourceCount || restoredDigest != sourceDigest {
				t.Fatalf("restored %s differs from source", table)
			}
			t.Logf("%s: %d rows match", table, restoredCount)
		}
		_, destinationBucket := mediaTestStorage(t)
		saved, err := os.Open(objectBackup)
		if err != nil {
			t.Fatal(err)
		}
		defer saved.Close()
		putObject(destinationBucket, saved)
		if !bytes.Equal(getObject(destinationBucket), payload) {
			t.Fatal("restored private object differs from source")
		}
		t.Log("private object bytes and content type match")
	})
}
