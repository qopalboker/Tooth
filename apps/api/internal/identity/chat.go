package identity

import (
	"context"
	"crypto/hmac"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

func (s *Service) ChatCursor(scope string, seq int64) string {
	value := strconv.FormatInt(seq, 10)
	return value + "." + s.digest("chat-stream", scope, value)
}

func (s *Service) ParseChatCursor(scope, cursor string) (int64, error) {
	value, signature, ok := strings.Cut(cursor, ".")
	seq, err := strconv.ParseInt(value, 10, 64)
	if !ok || err != nil || seq < 0 || !hmac.Equal([]byte(signature), []byte(s.digest("chat-stream", scope, value))) {
		return 0, ErrInvalid
	}
	return seq, nil
}

func (s *Service) LimitChatConnections(ctx context.Context, realm, actorID string) error {
	key := "identity:chat-connect:" + s.digest(realm, actorID)
	var count *redis.IntCmd
	_, err := s.cache.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		count = pipe.Incr(ctx, key)
		pipe.ExpireNX(ctx, key, time.Minute)
		return nil
	})
	if err != nil {
		return err
	}
	if count.Val() > 40 {
		return ErrRate
	}
	return nil
}
