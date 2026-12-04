package identity

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/redis/go-redis/v9"
)

var (
	ErrInvalid         = errors.New("invalid_input")
	ErrExpired         = errors.New("challenge_expired")
	ErrOTP             = errors.New("otp_invalid")
	ErrCaptchaRequired = errors.New("captcha_required")
	ErrCaptcha         = errors.New("captcha_failed")
	ErrRate            = errors.New("rate_limited")
	ErrRetry           = errors.New("retry_in_progress")
	ErrConflict        = errors.New("idempotency_conflict")
	ErrUpstream        = errors.New("upstream_unavailable")
	ErrUnauthenticated = errors.New("unauthenticated")
)

type DevelopmentStaffAccount struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     Role   `json:"role"`
	ID       string `json:"-"`
}

type Service struct {
	db          *sql.DB
	cache       *redis.Client
	secret      []byte
	sms         SMS
	captcha     Captcha
	fixtureCode string
	otpAllowed  func(context.Context, querier, string) error
}

func New(db *sql.DB, cache *redis.Client, secret string, sms SMS, captcha Captcha) *Service {
	return &Service{db: db, cache: cache, secret: []byte(secret), sms: sms, captcha: captcha}
}

func NewFixture(db *sql.DB, cache *redis.Client, secret, code, captchaToken string) *Service {
	return NewWithFixtureOTP(db, cache, secret, code, fixtureCaptcha(captchaToken))
}

func NewWithFixtureOTP(db *sql.DB, cache *redis.Client, secret, code string, captcha Captcha) *Service {
	service := New(db, cache, secret, fixtureSMS{}, captcha)
	service.fixtureCode = code
	return service
}

func (s *Service) digest(parts ...string) string {
	mac := hmac.New(sha256.New, s.secret)
	for _, part := range parts {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(part)))
		_, _ = mac.Write(size[:])
		_, _ = mac.Write([]byte(part))
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func token() string {
	return hex.EncodeToString(randomBytes(32))
}

func randomBytes(size int) []byte {
	value := make([]byte, size)
	rand.Read(value)
	return value
}

func ValidToken(value string) bool {
	decoded, err := hex.DecodeString(value)
	return len(decoded) == 32 && err == nil
}

func canonicalDigits(value string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return '0' + (r - '۰')
		case r >= '٠' && r <= '٩':
			return '0' + (r - '٠')
		default:
			return r
		}
	}, value)
}

func NormalizeMobile(value string) (string, error) {
	value = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(canonicalDigits(strings.TrimSpace(value)))
	for _, prefix := range []string{"+98", "0098", "98"} {
		if rest, ok := strings.CutPrefix(value, prefix); ok {
			value = "0" + rest
			break
		}
	}
	if len(value) != 11 || !strings.HasPrefix(value, "09") || !digits(value) {
		return "", ErrInvalid
	}
	return value, nil
}

func digits(value string) bool {
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}
