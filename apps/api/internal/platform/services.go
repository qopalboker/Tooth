package platform

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
)

type Settings struct {
	DatabaseURL string
	RedisURL    string
	S3Endpoint  string
	S3Bucket    string
	S3Region    string
	S3AccessKey string
	S3SecretKey string
}

type Services struct {
	DB     *sql.DB
	Redis  *redis.Client
	S3     *s3.Client
	bucket string
}

func Load(environment string) (Settings, bool, error) {
	return load(environment, os.Getenv)
}

func load(environment string, getenv func(string) string) (Settings, bool, error) {
	settings := Settings{
		DatabaseURL: getenv("BITA_DATABASE_URL"), RedisURL: getenv("BITA_REDIS_URL"),
		S3Endpoint: getenv("BITA_S3_ENDPOINT"), S3Bucket: getenv("BITA_S3_BUCKET"),
		S3Region: getenv("BITA_S3_REGION"), S3AccessKey: getenv("BITA_S3_ACCESS_KEY"),
		S3SecretKey: getenv("BITA_S3_SECRET_KEY"),
	}
	optional := environment == "development" || environment == "test"
	if optional && settings == (Settings{}) {
		return settings, false, nil
	}
	if settings.DatabaseURL == "" || settings.RedisURL == "" || settings.S3Endpoint == "" ||
		settings.S3Bucket == "" || settings.S3Region == "" || settings.S3AccessKey == "" || settings.S3SecretKey == "" {
		return Settings{}, false, fmt.Errorf("all PostgreSQL, Redis, and S3 environment settings are required")
	}
	endpoint, err := url.Parse(settings.S3Endpoint)
	if err != nil || endpoint.Hostname() == "" || endpoint.User != nil ||
		endpoint.RawQuery != "" || endpoint.Fragment != "" || (endpoint.Path != "" && endpoint.Path != "/") ||
		(endpoint.Scheme != "https" && !(optional && endpoint.Scheme == "http")) {
		return Settings{}, false, fmt.Errorf("invalid S3 endpoint")
	}
	return settings, true, nil
}

func OpenDatabase(dsn string) (*sql.DB, error) {
	if dsn == "" {
		return nil, fmt.Errorf("BITA_DATABASE_URL is required")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("invalid PostgreSQL configuration")
	}
	cfg.ConnectTimeout = 5 * time.Second
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxIdleTime(5 * time.Minute)
	return db, nil
}

func Open(settings Settings) (*Services, error) {
	redisOptions, err := redis.ParseURL(settings.RedisURL)
	if err != nil {
		return nil, fmt.Errorf("invalid Redis configuration")
	}
	db, err := OpenDatabase(settings.DatabaseURL)
	if err != nil {
		return nil, err
	}
	return &Services{
		DB: db, Redis: redis.NewClient(redisOptions), bucket: settings.S3Bucket,
		S3: s3.New(s3.Options{
			Region: settings.S3Region, BaseEndpoint: aws.String(settings.S3Endpoint),
			UsePathStyle:               true,
			Credentials:                credentials.NewStaticCredentialsProvider(settings.S3AccessKey, settings.S3SecretKey, ""),
			RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		}),
	}, nil
}

func (services *Services) Check(ctx context.Context) error {
	if err := services.DB.PingContext(ctx); err != nil {
		return fmt.Errorf("database unavailable (PostgreSQL)")
	}
	if err := services.Redis.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("cache unavailable (Redis)")
	}
	_, err := services.S3.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(services.bucket)})
	if err != nil {
		return fmt.Errorf("object storage unavailable")
	}
	return nil
}

func (services *Services) Close() error {
	return errors.Join(services.Redis.Close(), services.DB.Close())
}

func (services *Services) Bucket() string {
	return services.bucket
}
