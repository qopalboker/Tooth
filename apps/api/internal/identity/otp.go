package identity

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const otpTTL = 2 * time.Minute
const resendWait = 30 * time.Second

type Challenge struct {
	ID        string    `json:"challenge_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

var reserveOTP = redis.NewScript(`
local replay = redis.call('HMGET', KEYS[1], 'payload', 'id', 'expires', 'state')
if replay[1] then
  if replay[1] ~= ARGV[1] then return {'idempotency_conflict'} end
  return {replay[4], replay[2], replay[3]}
end
if KEYS[7] ~= KEYS[1] and redis.call('GET', KEYS[7]) ~= ARGV[4] then return {'captcha_required'} end
if redis.call('EXISTS', KEYS[2]) ~= 0 or
   tonumber(redis.call('GET', KEYS[3]) or '0') >= 5 or
   tonumber(redis.call('GET', KEYS[4]) or '0') >= 20 then return {'rate_limited'} end
redis.call('SET', KEYS[2], '1', 'PX', ARGV[7])
for i = 3, 4 do
  if redis.call('INCR', KEYS[i]) == 1 then redis.call('EXPIRE', KEYS[i], 900) end
end
if KEYS[7] ~= KEYS[1] then redis.call('DEL', KEYS[7]) end
redis.call('HSET', KEYS[1], 'payload', ARGV[1], 'id', ARGV[2], 'expires', ARGV[3], 'state', 'retry_in_progress')
redis.call('EXPIRE', KEYS[1], 600)
redis.call('HSET', KEYS[5], 'subject', ARGV[4], 'scope', ARGV[5], 'digest', ARGV[6], 'attempts', 0)
if ARGV[9] ~= '' then redis.call('HSET', KEYS[5], 'mobile', ARGV[9]) end
redis.call('PEXPIRE', KEYS[5], ARGV[8])
redis.call('SET', KEYS[6], ARGV[2], 'PX', ARGV[8])
return {'send'}
`)

var finishOTP = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) ~= 0 then redis.call('HSET', KEYS[1], 'state', ARGV[1]) end
if ARGV[1] == 'ok' then
  if redis.call('EXISTS', KEYS[2]) ~= 0 then redis.call('HSET', KEYS[2], 'ready', '1') end
else
  redis.call('DEL', KEYS[2])
end
return 1
`)

func (s *Service) BeginLogin(ctx context.Context, mobile, ip, key string) (Challenge, error) {
	mobile, err := NormalizeMobile(mobile)
	if err != nil {
		return Challenge{}, err
	}
	return s.beginOTP(ctx, mobile, ip, key, "login", "")
}

func (s *Service) beginOTP(ctx context.Context, mobile, ip, key, scope, captchaKey string) (Challenge, error) {
	if err := s.allowOTP(ctx, s.db, mobile); err != nil {
		return Challenge{}, err
	}
	id := token()
	expires := time.Now().UTC().Add(otpTTL).Truncate(time.Millisecond)
	code := s.fixtureCode
	if code == "" {
		number, err := rand.Int(rand.Reader, big.NewInt(1000000))
		if err != nil {
			return Challenge{}, err
		}
		code = fmt.Sprintf("%06d", number.Int64())
	}
	mobileKey := s.digest("mobile", mobile)
	subject := s.digest("otp-subject", scope, mobile)
	intent := "identity:send:" + s.digest("intent", scope, ip, key)
	challenge := "identity:otp:" + id
	storedMobile := ""
	if captchaKey == "" {
		captchaKey = intent
		storedMobile = mobile
	}
	keys := []string{intent, "identity:resend:" + mobileKey,
		"identity:sends:mobile:" + mobileKey, "identity:sends:ip:" + s.digest("ip", ip),
		challenge, "identity:latest:" + mobileKey, captchaKey}
	out, err := reserveOTP.Run(ctx, s.cache, keys, s.digest("otp-payload", mobile),
		id, expires.UnixMilli(), subject, scope, s.digest("otp", id, code),
		resendWait.Milliseconds(), otpTTL.Milliseconds(), storedMobile).StringSlice()
	if err != nil {
		return Challenge{}, err
	}
	switch out[0] {
	case "idempotency_conflict":
		return Challenge{}, ErrConflict
	case "captcha_required":
		return Challenge{}, ErrCaptchaRequired
	case "rate_limited":
		return Challenge{}, ErrRate
	case "retry_in_progress":
		return Challenge{}, ErrRetry
	case "upstream_unavailable":
		return Challenge{}, ErrUpstream
	case "ok":
		ms, err := strconv.ParseInt(out[2], 10, 64)
		return Challenge{ID: out[1], ExpiresAt: time.UnixMilli(ms).UTC()}, err
	}
	delivery := s.sms.Send(ctx, mobile, code)
	state := "ok"
	if delivery != nil {
		state = ErrUpstream.Error()
	}
	// A disconnected browser must not cause a second send on retry.
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err := finishOTP.Run(save, s.cache, []string{intent, challenge}, state).Err(); err != nil {
		return Challenge{}, err
	}
	if delivery != nil {
		return Challenge{}, ErrUpstream
	}
	return Challenge{ID: id, ExpiresAt: expires}, nil
}

var consumeOTP = redis.NewScript(`
local otp = redis.call('HMGET', KEYS[1], 'subject', 'scope', 'digest', 'attempts', 'ready', 'replay', 'mobile')
if otp[2] ~= ARGV[1] then return {'challenge_expired'} end
if otp[1] then
  if otp[1] ~= ARGV[5] then return {'challenge_expired'} end
elseif ARGV[6] == '' or otp[7] ~= ARGV[6] then
  return {'challenge_expired'}
end
if otp[6] then
  if otp[6] == ARGV[3] and otp[3] == ARGV[2] then return {'ok'} end
  return {'otp_invalid'}
end
if otp[5] ~= '1' or redis.call('GET', KEYS[2]) ~= ARGV[4] then return {'challenge_expired'} end
if tonumber(otp[4]) >= 5 then return {'rate_limited'} end
if otp[3] ~= ARGV[2] then
  redis.call('HINCRBY', KEYS[1], 'attempts', 1)
  return {'otp_invalid'}
end
redis.call('HSET', KEYS[1], 'replay', ARGV[3])
return {'ok'}
`)

func (s *Service) verifyOTP(ctx context.Context, id, code, scope, key, mobile string) (string, error) {
	code = canonicalDigits(strings.TrimSpace(code))
	if !ValidToken(id) || len(code) != 6 || !digits(code) {
		return "", ErrOTP
	}
	challenge := "identity:otp:" + id
	legacyMobile := ""
	if mobile == "" {
		value, err := s.cache.HGet(ctx, challenge, "mobile").Result()
		if errors.Is(err, redis.Nil) {
			return "", ErrExpired
		}
		if err != nil {
			return "", err
		}
		mobile, legacyMobile = value, value
	}
	if err := s.allowOTP(ctx, s.db, mobile); err != nil {
		return "", err
	}
	out, err := consumeOTP.Run(ctx, s.cache, []string{challenge, "identity:latest:" + s.digest("mobile", mobile)},
		scope, s.digest("otp", id, code), s.digest("verify-replay", key), id,
		s.digest("otp-subject", scope, mobile), legacyMobile).StringSlice()
	if err != nil {
		return "", err
	}
	switch out[0] {
	case "ok":
		return mobile, nil
	case "challenge_expired":
		return "", ErrExpired
	case "rate_limited":
		return "", ErrRate
	default:
		return "", ErrOTP
	}
}

func (s *Service) allowOTP(ctx context.Context, db querier, mobile string) error {
	if s.otpAllowed != nil {
		return s.otpAllowed(ctx, db, mobile)
	}
	return nil
}
