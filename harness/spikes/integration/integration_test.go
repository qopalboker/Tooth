package integration

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

const initialMigration = `-- +goose Up
CREATE TABLE events (
	seq bigint PRIMARY KEY,
	scope text NOT NULL,
	kind text NOT NULL
);
CREATE TABLE mock_sms (intent text PRIMARY KEY);
-- +goose Down
DROP TABLE mock_sms;
DROP TABLE events;
`

func check(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestMain(m *testing.M) {
	interfaces, err := net.Interfaces()
	if err != nil || len(interfaces) != 1 || interfaces[0].Name != "lo" || os.Getuid() == 0 {
		fmt.Fprintln(os.Stderr, "Use an unprivileged user in a namespace with only loopback")
		os.Exit(2)
	}
	os.Exit(m.Run())
}

func fixtureDB(t *testing.T, schema string) (*sql.DB, *goose.Provider) {
	t.Helper()
	context := t.Context()
	pg, err := pgx.ParseConfig("postgres://bita_fixture@127.0.0.1:15432/postgres?sslmode=disable")
	check(t, err)
	setup := stdlib.OpenDB(*pg)
	_, err = setup.ExecContext(context, "CREATE SCHEMA "+schema)
	closeErr := setup.Close()
	check(t, err)
	check(t, closeErr)

	pg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*pg)
	t.Cleanup(func() { check(t, db.Close()) })
	provider, err := goose.NewProvider(goose.DialectPostgres, db, fstest.MapFS{
		"001_fixture.sql": {Data: []byte(initialMigration)},
	})
	check(t, err)
	return db, provider
}

func TestPostgresGooseApplyRetryAndRollback(t *testing.T) {
	db, provider := fixtureDB(t, "spike_migrate")
	ctx := t.Context()
	results, err := provider.Up(ctx)
	check(t, err)
	if len(results) != 1 {
		t.Fatalf("initial migration count = %d", len(results))
	}
	results, err = provider.Up(ctx)
	check(t, err)
	if len(results) != 0 {
		t.Fatalf("replayed migration count = %d", len(results))
	}

	fail := `-- +goose Up
CREATE TABLE failed_fixture (id integer);
INSERT INTO failed_fixture VALUES (1/0);
-- +goose Down
DROP TABLE failed_fixture;
`
	badProvider, err := goose.NewProvider(goose.DialectPostgres, db, fstest.MapFS{
		"001_fixture.sql": {Data: []byte(initialMigration)},
		"002_failure.sql": {Data: []byte(fail)},
	})
	check(t, err)
	if _, err := badProvider.Up(ctx); err == nil {
		t.Fatal("broken migration should fail")
	}
	version, err := provider.GetDBVersion(ctx)
	check(t, err)
	var failedTable bool
	check(t, db.QueryRowContext(ctx, "SELECT to_regclass('failed_fixture') IS NOT NULL").Scan(&failedTable))
	if version != 1 || failedTable {
		t.Fatalf("failed migration leaked version=%d or table=%t", version, failedTable)
	}
	_, err = provider.Down(ctx)
	check(t, err)
	version, err = provider.GetDBVersion(ctx)
	check(t, err)
	if version != 0 {
		t.Fatalf("rollback version = %d", version)
	}
}

type event struct {
	Sequence int    `json:"seq"`
	Kind     string `json:"type"`
}

func TestGoWebSocketReconnectAndPostgresReplay(t *testing.T) {
	db, provider := fixtureDB(t, "spike_ws")
	ctx := t.Context()
	_, err := provider.Up(ctx)
	check(t, err)
	_, err = db.ExecContext(ctx, "INSERT INTO events VALUES (1,'owner','message.created')")
	check(t, err)
	handlerErrors := make(chan error, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, err := r.Cookie("fixture_session")
		if err != nil || session.Value != "owner" {
			http.Error(w, "fixture session required", http.StatusUnauthorized)
			return
		}
		cursor, err := strconv.Atoi(r.URL.Query().Get("after"))
		if err != nil || cursor < 0 {
			http.Error(w, "invalid cursor", http.StatusBadRequest)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		err = func() error {
			rows, err := db.QueryContext(r.Context(),
				"SELECT seq,kind FROM events WHERE scope=$1 AND seq>$2 ORDER BY seq", session.Value, cursor)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var next event
				if err := rows.Scan(&next.Sequence, &next.Kind); err != nil {
					return err
				}
				if err := wsjson.Write(r.Context(), conn, next); err != nil {
					return err
				}
			}
			return rows.Err()
		}()
		handlerErrors <- err
		_ = conn.Close(websocket.StatusNormalClosure, "replay complete")
	}))
	defer server.Close()
	dial := func(after int, headers http.Header) (*websocket.Conn, *http.Response, error) {
		return websocket.Dial(ctx, fmt.Sprintf("ws%s?after=%d", strings.TrimPrefix(server.URL, "http"), after),
			&websocket.DialOptions{HTTPHeader: headers})
	}
	for _, rejected := range []struct {
		headers http.Header
		status  int
	}{
		{http.Header{}, http.StatusUnauthorized},
		{http.Header{"Cookie": {"fixture_session=owner"}, "Origin": {"http://other.invalid"}}, http.StatusForbidden},
	} {
		conn, response, err := dial(0, rejected.headers)
		if conn != nil {
			_ = conn.CloseNow()
		}
		if err == nil || response == nil || response.StatusCode != rejected.status {
			t.Fatalf("unexpected handshake: response=%v err=%v", response, err)
		}
	}
	replay := func(after int, expected event) {
		t.Helper()
		conn, _, err := dial(after, http.Header{
			"Cookie": {"fixture_session=owner"}, "Origin": {server.URL},
		})
		check(t, err)
		defer conn.CloseNow()
		var value event
		check(t, wsjson.Read(ctx, conn, &value))
		if value != expected {
			t.Fatalf("replay after %d: %+v", after, value)
		}
		if _, _, err := conn.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
			t.Fatalf("extra frame or unexpected close: %v", err)
		}
		check(t, <-handlerErrors)
	}
	replay(0, event{1, "message.created"})
	_, err = db.ExecContext(ctx, "INSERT INTO events VALUES (2,'another_patient','message.created'),(3,'owner','conversation.reopened')")
	check(t, err)
	replay(1, event{3, "conversation.reopened"})
}

func TestRedisAsynqRetryAndPostgresIdempotency(t *testing.T) {
	db, provider := fixtureDB(t, "spike_queue")
	ctx := t.Context()
	_, err := provider.Up(ctx)
	check(t, err)
	opt := asynq.RedisClientOpt{Addr: "127.0.0.1:16379"}
	client := asynq.NewClient(opt)
	t.Cleanup(func() { check(t, client.Close()) })
	worker := asynq.NewServer(opt, asynq.Config{
		Concurrency: 2, Queues: map[string]int{"fixture": 1},
		TaskCheckInterval: 100 * time.Millisecond, DelayedTaskCheckInterval: 100 * time.Millisecond,
		RetryDelayFunc:  func(int, error, *asynq.Task) time.Duration { return time.Second },
		ShutdownTimeout: 2 * time.Second,
	})
	attempts := make(chan string, 5)
	var lostAck atomic.Bool
	check(t, worker.Start(asynq.HandlerFunc(func(ctx context.Context, job *asynq.Task) error {
		intent := string(job.Payload())
		if _, err := db.ExecContext(ctx,
			"INSERT INTO mock_sms VALUES ($1) ON CONFLICT DO NOTHING", intent); err != nil {
			return err
		}
		attempts <- intent
		if intent == "landing" && !lostAck.Swap(true) {
			return errors.New("fixture: lost mock acknowledgement")
		}
		return nil
	})))
	t.Cleanup(worker.Shutdown)

	enqueue := func(intent string, landing bool, checkCaptcha func() (bool, error)) error {
		if landing {
			valid, err := checkCaptcha()
			if err != nil {
				return err
			}
			if !valid {
				return errors.New("fixture: captcha required")
			}
		}
		_, err := client.EnqueueContext(ctx, asynq.NewTask("otp:mock", []byte(intent)),
			asynq.Queue("fixture"), asynq.MaxRetry(2))
		return err
	}
	for _, captcha := range []func() (bool, error){
		func() (bool, error) { return false, nil },
		func() (bool, error) { return false, context.DeadlineExceeded },
	} {
		if err := enqueue("invalid-landing", true, captcha); err == nil {
			t.Fatal("landing proceeded without successful captcha")
		}
	}
	check(t, enqueue("ordinary-login", false, func() (bool, error) {
		t.Error("ordinary login called captcha")
		return false, nil
	}))
	valid := func() (bool, error) { return true, nil }
	check(t, enqueue("landing", true, valid))

	counts := make(map[string]int)
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	waitAttempts := func(total int) {
		t.Helper()
		for lenReceived := 0; lenReceived < total; lenReceived++ {
			select {
			case intent := <-attempts:
				counts[intent]++
			case <-timer.C:
				t.Fatalf("worker stopped or retry did not execute: %v", counts)
			}
		}
	}
	waitAttempts(3)
	if counts["landing"] != 2 || counts["ordinary-login"] != 1 {
		t.Fatalf("retry and captcha attempt counts: %v", counts)
	}
	check(t, enqueue("landing", true, valid))
	waitAttempts(1)
	var effects int
	check(t, db.QueryRowContext(ctx, "SELECT count(*) FROM mock_sms").Scan(&effects))
	if effects != 2 || counts["landing"] != 3 {
		t.Fatalf("expected two mock send effects after retry and duplicate, got effects=%d attempts=%v", effects, counts)
	}
}

const limitBytes = 50_000_000

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestGoHTTPUploadPrivateMinIOAndLimit(t *testing.T) {
	ctx := t.Context()
	s3Client := s3.New(s3.Options{
		Region: "us-east-1", BaseEndpoint: aws.String("http://127.0.0.1:19000"),
		UsePathStyle: true, Credentials: credentials.NewStaticCredentialsProvider(
			"bita-fixture-access", "bita-fixture-password", ""),
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
	})
	const bucket, key = "bita-fixture", "quarantine/synthetic"
	_, err := s3Client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)})
	check(t, err)
	tempDir := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, err := r.Cookie("fixture_session")
		if err != nil || session.Value != "owner" {
			http.Error(w, "fixture session required", http.StatusUnauthorized)
			return
		}
		file, err := os.CreateTemp(tempDir, "upload-*")
		if err != nil {
			http.Error(w, "fixture io error", http.StatusInternalServerError)
			return
		}
		defer os.Remove(file.Name())
		defer file.Close()
		n, err := io.Copy(file, http.MaxBytesReader(w, r.Body, limitBytes))
		var limitError *http.MaxBytesError
		if errors.As(err, &limitError) {
			http.Error(w, "fixture size limit", http.StatusRequestEntityTooLarge)
			return
		}
		var header [512]byte
		if err == nil {
			_, err = file.ReadAt(header[:], 0)
			if errors.Is(err, io.EOF) {
				err = nil
			}
		}
		if err != nil {
			http.Error(w, "fixture io error", http.StatusBadRequest)
			return
		}
		mime := http.DetectContentType(header[:])
		if mime != "image/png" {
			http.Error(w, "fixture unsupported type", http.StatusUnsupportedMediaType)
			return
		}
		_, err = file.Seek(0, io.SeekStart)
		if err == nil {
			_, err = s3Client.PutObject(r.Context(), &s3.PutObjectInput{
				Bucket: aws.String(bucket), Key: aws.String(key), Body: file,
				ContentLength: aws.Int64(n), ContentType: aws.String(mime),
			})
		}
		if err != nil {
			http.Error(w, "fixture object write failed", http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	upload := func(body io.Reader, session string, status int) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, server.URL, body)
		check(t, err)
		req.AddCookie(&http.Cookie{Name: "fixture_session", Value: session})
		res, err := server.Client().Do(req)
		check(t, err)
		defer res.Body.Close()
		if res.StatusCode != status {
			payload, _ := io.ReadAll(res.Body)
			t.Fatalf("upload status=%d want %d: %s", res.StatusCode, status, payload)
		}
	}
	image := func(n int64) io.Reader {
		return io.MultiReader(bytes.NewReader(png), io.LimitReader(zeros{}, n-int64(len(png))))
	}
	upload(bytes.NewReader(png), "other", http.StatusUnauthorized)
	upload(strings.NewReader("synthetic non-image"), "owner", http.StatusUnsupportedMediaType)
	upload(image(limitBytes), "owner", http.StatusCreated)
	upload(image(limitBytes+1), "owner", http.StatusRequestEntityTooLarge)
	meta, err := s3Client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	check(t, err)
	if aws.ToInt64(meta.ContentLength) != limitBytes {
		t.Fatalf("MinIO stored %d bytes", aws.ToInt64(meta.ContentLength))
	}
	path := "http://127.0.0.1:19000/" + bucket + "/" + key
	public, err := http.Get(path)
	check(t, err)
	public.Body.Close()
	if public.StatusCode != http.StatusForbidden {
		t.Fatalf("anonymous MinIO HTTP status = %d", public.StatusCode)
	}
	signed, err := s3.NewPresignClient(s3Client).PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(key), Range: aws.String("bytes=0-7"),
	}, func(o *s3.PresignOptions) { o.Expires = 30 * time.Second })
	check(t, err)
	req, err := http.NewRequestWithContext(ctx, signed.Method, signed.URL, nil)
	check(t, err)
	req.Header = signed.SignedHeader.Clone()
	res, err := http.DefaultClient.Do(req)
	check(t, err)
	defer res.Body.Close()
	prefix, err := io.ReadAll(io.LimitReader(res.Body, 512))
	check(t, err)
	if res.StatusCode != http.StatusPartialContent || !bytes.Equal(prefix, png) {
		t.Fatalf("signed MinIO download: HTTP %d", res.StatusCode)
	}
}
