package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// cacheClient wraps the Redis driver behind the small set of
// operations the service uses: rendered detail payloads, activity
// counters and a mirror of bookmark keys for operator inspection.
// A nil client is valid and every method degrades to a no op, which
// is how local runs without REDIS_URL behave.
type cacheClient struct {
	rdb *redis.Client
	ttl time.Duration
}

// openCache parses REDIS_URL with the go-redis driver and verifies
// reachability with a ping before the listener opens.
func openCache(ctx context.Context, redisURL string, ttl time.Duration) (*cacheClient, error) {
	options, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("parse REDIS_URL: %w", err)
	}
	options.DialTimeout = 3 * time.Second
	options.ReadTimeout = 2 * time.Second
	options.WriteTimeout = 2 * time.Second
	options.PoolSize = 8
	client := &cacheClient{rdb: redis.NewClient(options), ttl: ttl}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := client.rdb.Ping(pingCtx).Err(); err != nil {
		client.rdb.Close()
		return nil, fmt.Errorf("connect redis: %w", err)
	}
	return client, nil
}

func (c *cacheClient) enabled() bool { return c != nil && c.rdb != nil }

func (c *cacheClient) Close() {
	if c.enabled() {
		c.rdb.Close()
	}
}

func (c *cacheClient) Ping(ctx context.Context) error {
	if !c.enabled() {
		return nil
	}
	return c.rdb.Ping(ctx).Err()
}

// detailKey namespaces cached renderings by entry, client profile
// and negotiated image width, since each combination renders a
// different payload for the same record.
func detailKey(entryID, profile string, width int) string {
	return fmt.Sprintf("entries:detail:%s:%s:%d", entryID, profile, width)
}

// GetDetail returns a cached rendered payload when present. Cache
// errors are reported as misses; the store stays authoritative.
func (c *cacheClient) GetDetail(ctx context.Context, key string) ([]byte, bool) {
	if !c.enabled() {
		return nil, false
	}
	raw, err := c.rdb.Get(ctx, key).Bytes()
	if err != nil || len(raw) == 0 {
		return nil, false
	}
	return raw, true
}

// SetDetail stores a rendered payload with the configured TTL.
func (c *cacheClient) SetDetail(ctx context.Context, key string, payload []byte) {
	if !c.enabled() || c.ttl <= 0 {
		return
	}
	_ = c.rdb.Set(ctx, key, payload, c.ttl).Err()
}

// InvalidateEntry drops every cached rendering of one entry after a
// write that changes what readers should see.
func (c *cacheClient) InvalidateEntry(ctx context.Context, entryID string) {
	if !c.enabled() {
		return
	}
	pattern := "entries:detail:" + entryID + ":*"
	iter := c.rdb.Scan(ctx, 0, pattern, 64).Iterator()
	keys := []string{}
	for iter.Next(ctx) {
		keys = append(keys, iter.Val())
	}
	if len(keys) > 0 {
		_ = c.rdb.Del(ctx, keys...).Err()
	}
}

// IncrCounter advances a named activity counter and returns the new
// value. Counters carry a day long expiry so a long lived cache
// does not accumulate stale series.
func (c *cacheClient) IncrCounter(ctx context.Context, name string) int64 {
	if !c.enabled() {
		return 0
	}
	key := "entries:counter:" + name
	value, err := c.rdb.Incr(ctx, key).Result()
	if err != nil {
		return 0
	}
	_ = c.rdb.Expire(ctx, key, 24*time.Hour).Err()
	return value
}

// Counter reads one activity counter for the metrics endpoint.
func (c *cacheClient) Counter(ctx context.Context, name string) int64 {
	if !c.enabled() {
		return 0
	}
	value, err := c.rdb.Get(ctx, "entries:counter:"+name).Int64()
	if err != nil {
		return 0
	}
	return value
}

// MirrorBookmarkKey records a bookmark key in Redis with its
// fingerprint and bookmark identifier, giving operators a live view
// of write traffic independent of the primary store.
func (c *cacheClient) MirrorBookmarkKey(ctx context.Context, key, fingerprint, bookmarkID string) {
	if !c.enabled() || strings.TrimSpace(key) == "" {
		return
	}
	payload, err := json.Marshal(map[string]string{
		"fingerprint": fingerprint,
		"bookmark_id": bookmarkID,
	})
	if err != nil {
		return
	}
	_ = c.rdb.Set(ctx, "entries:idempotency:"+key, payload, 24*time.Hour).Err()
}

// FlushServiceKeys removes every key this service owns. The reset
// path uses it so a replayed verification run starts clean.
func (c *cacheClient) FlushServiceKeys(ctx context.Context) error {
	if !c.enabled() {
		return nil
	}
	iter := c.rdb.Scan(ctx, 0, "entries:*", 128).Iterator()
	keys := []string{}
	for iter.Next(ctx) {
		keys = append(keys, iter.Val())
	}
	if err := iter.Err(); err != nil {
		return err
	}
	if len(keys) == 0 {
		return nil
	}
	return c.rdb.Del(ctx, keys...).Err()
}

// Stats reports keyspace size for readiness output.
func (c *cacheClient) Stats(ctx context.Context) (int64, error) {
	if !c.enabled() {
		return 0, nil
	}
	return c.rdb.DBSize(ctx).Result()
}
