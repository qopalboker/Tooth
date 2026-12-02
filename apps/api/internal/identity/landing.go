package identity

import (
	"context"
	"crypto/subtle"
	"errors"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const draftTTL = 15 * time.Minute
const captchaTTL = 2 * time.Minute

type Draft struct {
	ID         string    `json:"draft_id"`
	Credential string    `json:"draft_credential"`
	Version    int       `json:"version"`
	ExpiresAt  time.Time `json:"expires_at"`
}

var incrementWindow = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
return count
`)

func (s *Service) limit(ctx context.Context, scope, value string, max int, window time.Duration) error {
	count, err := incrementWindow.Run(ctx, s.cache, []string{"identity:limit:" + s.digest(scope, value)}, window.Milliseconds()).Int()
	if err == nil && count > max {
		return ErrRate
	}
	return err
}

func (s *Service) CreateDraft(ctx context.Context, ip, key string) (Draft, error) {
	id := s.digest("draft-id", ip, key)
	credential := s.digest("draft-credential", id)
	cacheKey := "identity:draft-expiry:" + id
	expires, err := s.cache.Get(ctx, cacheKey).Int64()
	if errors.Is(err, redis.Nil) {
		if err := s.limit(ctx, "draft-ip", ip, 30, 15*time.Minute); err != nil {
			return Draft{}, err
		}
		expires = time.Now().Add(draftTTL).UnixMilli()
		created, err := s.cache.SetNX(ctx, cacheKey, expires, draftTTL).Result()
		if err != nil {
			return Draft{}, err
		}
		if !created {
			expires, err = s.cache.Get(ctx, cacheKey).Int64()
			if err != nil {
				return Draft{}, err
			}
		}
	} else if err != nil {
		return Draft{}, err
	}
	return Draft{id, credential, 1, time.UnixMilli(expires).UTC()}, nil
}

func (s *Service) draftExpiry(ctx context.Context, id, credential string) (time.Time, error) {
	if !ValidToken(id) || subtle.ConstantTimeCompare([]byte(credential), []byte(s.digest("draft-credential", id))) != 1 {
		return time.Time{}, ErrUnauthenticated
	}
	expires, err := s.cache.Get(ctx, "identity:draft-expiry:"+id).Int64()
	if errors.Is(err, redis.Nil) {
		return time.Time{}, ErrExpired
	}
	if err != nil {
		return time.Time{}, err
	}
	expiry := time.UnixMilli(expires).UTC()
	if !time.Now().Before(expiry) {
		return time.Time{}, ErrExpired
	}
	return expiry, nil
}

func (s *Service) VerifyDraftCaptcha(ctx context.Context, id, credential, challenge, mobile, ip, key string, confirmed bool, version int) (time.Time, error) {
	draftExpires, err := s.draftExpiry(ctx, id, credential)
	if err != nil {
		return time.Time{}, err
	}
	if !confirmed || version != 1 || len(challenge) > 1024 || strings.TrimSpace(challenge) == "" {
		return time.Time{}, ErrInvalid
	}
	mobile, err = NormalizeMobile(mobile)
	if err != nil {
		return time.Time{}, err
	}
	replayKey := "identity:captcha-replay:" + s.digest("captcha-replay", id, key)
	digest := s.digest("captcha-challenge", challenge)
	subject := s.digest("otp-subject", "draft:"+id, mobile)
	payload := s.digest("captcha-payload", digest, subject)
	var expiry time.Time
	if replay, err := s.cache.Get(ctx, replayKey).Result(); err == nil {
		stored, until, _ := strings.Cut(replay, " ")
		if stored != payload {
			return time.Time{}, ErrConflict
		}
		return time.Parse(time.RFC3339Nano, until)
	} else if !errors.Is(err, redis.Nil) {
		return time.Time{}, err
	}
	if err := s.limit(ctx, "captcha-draft", id, 12, draftTTL); err != nil {
		return time.Time{}, err
	}
	if err := s.limit(ctx, "captcha-ip", ip, 25, draftTTL); err != nil {
		return time.Time{}, err
	}
	if err := s.captcha.Verify(ctx, challenge); err != nil {
		return time.Time{}, err
	}
	expiry = time.Now().UTC().Add(captchaTTL)
	ttl := min(captchaTTL, time.Until(draftExpires))
	if ttl <= 0 {
		return time.Time{}, ErrExpired
	}
	expiry = minTime(expiry, draftExpires)
	outcome, err := grantCaptcha.Run(ctx, s.cache, []string{replayKey, "identity:captcha-token:" + digest, "identity:captcha:" + id},
		payload, expiry.Format(time.RFC3339Nano), ttl.Milliseconds(), subject).Text()
	if err != nil {
		return time.Time{}, err
	}
	switch outcome {
	case "used":
		return time.Time{}, ErrCaptcha
	case "conflict":
		return time.Time{}, ErrConflict
	default:
		return time.Parse(time.RFC3339Nano, outcome)
	}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

var grantCaptcha = redis.NewScript(`
local replay = redis.call('GET', KEYS[1])
if replay then
  if string.sub(replay, 1, 64) ~= ARGV[1] then return 'conflict' end
  return string.sub(replay, 66)
end
if not redis.call('SET', KEYS[2], '1', 'NX', 'EX', 900) then return 'used' end
redis.call('SET', KEYS[1], ARGV[1] .. ' ' .. ARGV[2], 'EX', 900)
redis.call('SET', KEYS[3], ARGV[4], 'PX', ARGV[3])
return ARGV[2]
`)

func (s *Service) BeginDraftOTP(ctx context.Context, id, credential, mobile, ip, key string) (Challenge, error) {
	draftExpires, err := s.draftExpiry(ctx, id, credential)
	if err != nil {
		return Challenge{}, err
	}
	mobile, err = NormalizeMobile(mobile)
	if err != nil {
		return Challenge{}, err
	}
	challenge, err := s.beginOTP(ctx, mobile, ip, key, "draft:"+id, "identity:captcha:"+id)
	challenge.ExpiresAt = minTime(challenge.ExpiresAt, draftExpires)
	return challenge, err
}

func (s *Service) CompleteDraft(ctx context.Context, id, credential, challenge, code, mobile, first, last, key string) (PatientLogin, error) {
	if _, err := s.draftExpiry(ctx, id, credential); err != nil {
		return PatientLogin{}, err
	}
	mobile, err := NormalizeMobile(mobile)
	if err != nil {
		return PatientLogin{}, err
	}
	first, last, err = cleanNames(first, last)
	if err != nil {
		return PatientLogin{}, err
	}
	completion := s.digest("patient-draft", challenge, key, first, last)
	_, err = s.verifyOTP(ctx, challenge, code, "draft:"+id, completion, mobile)
	if err != nil {
		return PatientLogin{}, err
	}
	return s.createPatientSession(ctx, mobile, first, last, completion)
}
