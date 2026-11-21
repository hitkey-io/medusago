package http

import (
	"errors"
	"math"
	"time"

	"github.com/redis/go-redis/v9"

	noderedis "github.com/hitkey-io/medusago/packages/core/utils/src/node-redis"
)

// This file reproduces connect-redis 11 (the express-session store the
// express loader uses when projectConfig.redisUrl is set, over a node-redis
// client). Keys are <prefix><sid> (node-redis has no key prefix), values are
// JSON.stringify(session) and the expiry is set with SET ... EX / EXPIRE, so
// Node and Go servers can share the same Redis sessions.

// RedisStoreOptions mirrors the connect-redis constructor options.
type RedisStoreOptions struct {
	Client *noderedis.Client
	// Prefix of the keys; nil means the connect-redis default "sess:".
	Prefix *string
	// Ttl in seconds, used when the session cookie has no expiry
	// (connect-redis default: one day).
	Ttl          int
	DisableTTL   bool
	DisableTouch bool
}

// RedisStore mirrors connect-redis RedisStore.
type RedisStore struct {
	client       *noderedis.Client
	prefix       string
	ttl          int
	disableTTL   bool
	disableTouch bool
}

// NewRedisStore mirrors `new RedisStore(options)`.
func NewRedisStore(o RedisStoreOptions) *RedisStore {
	s := &RedisStore{client: o.Client, prefix: "sess:", ttl: 86400, disableTTL: o.DisableTTL, disableTouch: o.DisableTouch}
	if o.Prefix != nil {
		s.prefix = *o.Prefix
	}
	if o.Ttl != 0 {
		s.ttl = o.Ttl
	}
	return s
}

func (s *RedisStore) key(sid string) string { return s.prefix + sid }

// Get mirrors RedisStore.get: no data (or an empty string) is no session.
func (s *RedisStore) Get(sid string) ([]byte, bool, error) {
	ctx, cancel := s.client.Context()
	defer cancel()
	data, err := s.client.Get(ctx, s.key(sid)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if len(data) == 0 {
		return nil, false, nil
	}
	return data, true, nil
}

// Set mirrors RedisStore.set: SET key value EX ttl (no expiry with
// disableTTL) while the ttl is positive, else the session is destroyed.
func (s *RedisStore) Set(sid string, data []byte, expires time.Time) error {
	ttl := s.getTTL(expires)
	if ttl <= 0 {
		return s.Destroy(sid)
	}
	ctx, cancel := s.client.Context()
	defer cancel()
	args := []any{"set", s.key(sid), string(data)}
	if !s.disableTTL {
		args = append(args, "EX", ttl)
	}
	return s.client.Do(ctx, args...).Err()
}

// Touch mirrors RedisStore.touch: EXPIRE key ttl.
func (s *RedisStore) Touch(sid string, _ []byte, expires time.Time) error {
	if s.disableTouch || s.disableTTL {
		return nil
	}
	ctx, cancel := s.client.Context()
	defer cancel()
	return s.client.Do(ctx, "expire", s.key(sid), s.getTTL(expires)).Err()
}

// Destroy mirrors RedisStore.destroy.
func (s *RedisStore) Destroy(sid string) error {
	ctx, cancel := s.client.Context()
	defer cancel()
	return s.client.Del(ctx, s.key(sid)).Err()
}

// getTTL mirrors RedisStore.getTTL: seconds until cookie.expires rounded
// up, or the store ttl for sessions without an expiry.
func (s *RedisStore) getTTL(expires time.Time) int {
	if expires.IsZero() {
		return s.ttl
	}
	ms := expires.UnixMilli() - time.Now().UnixMilli()
	return int(math.Ceil(float64(ms) / 1000))
}
