package identity

import (
	"context"
	"crypto/subtle"
	"encoding/json"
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

type draftData struct {
	Mobile    string
	FirstName string
	LastName  string
	ExpiresAt time.Time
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

func (s *Service) CreateDraft(ctx context.Context, mobile, first, last, ip, key string) (Draft, error) {
	mobile, err := NormalizeMobile(mobile)
	if err != nil {
		return Draft{}, err
	}
	first, last, err = cleanNames(first, last)
	if err != nil {
		return Draft{}, err
	}
	id := s.digest("draft-id", ip, key)
	credential := s.digest("draft-credential", id)
	record := draftData{Mobile: mobile, FirstName: first, LastName: last, ExpiresAt: time.Now().UTC().Add(draftTTL)}
	cacheKey := "identity:draft:" + id
	prior, err := s.cache.Get(ctx, cacheKey).Result()
	if errors.Is(err, redis.Nil) {
		if err := s.limit(ctx, "draft-ip", ip, 30, 15*time.Minute); err != nil {
			return Draft{}, err
		}
		encoded, marshalErr := json.Marshal(record)
		if marshalErr != nil {
			return Draft{}, marshalErr
		}
		var created bool
		created, err = s.cache.SetNX(ctx, cacheKey, encoded, draftTTL).Result()
		if err != nil {
			return Draft{}, err
		}
		if created {
			return Draft{id, credential, 1, record.ExpiresAt}, nil
		}
		prior, err = s.cache.Get(ctx, cacheKey).Result()
	}
	if err != nil {
		return Draft{}, err
	}
	var stored draftData
	if err := json.Unmarshal([]byte(prior), &stored); err != nil {
		return Draft{}, err
	}
	if stored.Mobile != mobile || stored.FirstName != first || stored.LastName != last {
		return Draft{}, ErrConflict
	}
	return Draft{id, credential, 1, stored.ExpiresAt}, nil
}

func (s *Service) readDraft(ctx context.Context, id, credential string) (draftData, error) {
	if !ValidToken(id) || subtle.ConstantTimeCompare([]byte(credential), []byte(s.digest("draft-credential", id))) != 1 {
		return draftData{}, ErrUnauthenticated
	}
	data, err := s.cache.Get(ctx, "identity:draft:"+id).Bytes()
	if errors.Is(err, redis.Nil) {
		return draftData{}, ErrExpired
	}
	if err != nil {
		return draftData{}, err
	}
	var draft draftData
	err = json.Unmarshal(data, &draft)
	return draft, err
}

func (s *Service) VerifyDraftCaptcha(ctx context.Context, id, credential, challenge, key string, confirmed bool, version int) (time.Time, error) {
	draft, err := s.readDraft(ctx, id, credential)
	if err != nil {
		return time.Time{}, err
	}
	if !confirmed || version != 1 || len(challenge) > 1024 || strings.TrimSpace(challenge) == "" {
		return time.Time{}, ErrInvalid
	}
	replayKey := "identity:captcha-replay:" + s.digest("captcha-replay", id, key)
	digest := s.digest("captcha-challenge", challenge)
	var expiry time.Time
	if replay, err := s.cache.Get(ctx, replayKey).Result(); err == nil {
		stored, until, _ := strings.Cut(replay, " ")
		if stored != digest {
			return time.Time{}, ErrConflict
		}
		return time.Parse(time.RFC3339Nano, until)
	} else if !errors.Is(err, redis.Nil) {
		return time.Time{}, err
	}
	if err := s.limit(ctx, "captcha-draft", id, 12, draftTTL); err != nil {
		return time.Time{}, err
	}
	if err := s.limit(ctx, "captcha-mobile", draft.Mobile, 25, draftTTL); err != nil {
		return time.Time{}, err
	}
	if err := s.captcha.Verify(ctx, challenge); err != nil {
		return time.Time{}, err
	}
	expiry = time.Now().UTC().Add(captchaTTL)
	ttl := min(captchaTTL, time.Until(draft.ExpiresAt))
	if ttl <= 0 {
		return time.Time{}, ErrExpired
	}
	expiry = minTime(expiry, draft.ExpiresAt)
	outcome, err := grantCaptcha.Run(ctx, s.cache, []string{replayKey, "identity:captcha-token:" + digest, "identity:captcha:" + id},
		digest, expiry.Format(time.RFC3339Nano), ttl.Milliseconds()).Text()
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
redis.call('SET', KEYS[3], '1', 'PX', ARGV[3])
return ARGV[2]
`)

func (s *Service) BeginDraftOTP(ctx context.Context, id, credential, ip, key string) (Challenge, error) {
	draft, err := s.readDraft(ctx, id, credential)
	if err != nil {
		return Challenge{}, err
	}
	return s.beginOTP(ctx, draft.Mobile, ip, key, "draft:"+id, "identity:captcha:"+id)
}

func (s *Service) CompleteDraft(ctx context.Context, id, credential, challenge, code, key string) (PatientLogin, error) {
	draft, err := s.readDraft(ctx, id, credential)
	if err != nil {
		return PatientLogin{}, err
	}
	mobile, err := s.verifyOTP(ctx, challenge, code, "draft:"+id, key)
	if err != nil {
		return PatientLogin{}, err
	}
	return s.createPatientSession(ctx, mobile, draft.FirstName, draft.LastName, s.digest("patient-draft", challenge, key))
}
