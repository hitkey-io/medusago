package services_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/redis/go-redis/v9"

	"github.com/hitkey-io/medusago/packages/core/utils/src/dal"
	"github.com/hitkey-io/medusago/packages/modules/caching/src/types"
	"github.com/hitkey-io/medusago/packages/modules/providers/caching-redis/src/services"
)

// Ports of the upstream integration tests tag-set-expiry.spec.ts and
// tag-set-pruning.spec.ts (identity hasher, so the tag key is readable).

const tagTestTag = "Product:list:*"

func tagProvider(t *testing.T, prefix string) (*services.RedisCachingProvider, *redis.Client) {
	t.Helper()
	url := os.Getenv("MEDUSA_TEST_REDIS_URL")
	if url == "" {
		t.Skip("MEDUSA_TEST_REDIS_URL not set")
	}
	opt, _ := redis.ParseURL(url)
	rc := redis.NewClient(opt)
	p := services.NewRedisCachingProvider(rc, prefix, func(s string) string { return s }, nil, services.Options{})
	_ = p.Flush(context.Background())
	t.Cleanup(func() { _ = p.Flush(context.Background()); _ = rc.Close() })
	return p, rc
}

func ttl(n int) *int { return &n }

func set(t *testing.T, p *services.RedisCachingProvider, key string, seconds *int, extra ...func(*types.ProviderSetOptions)) {
	t.Helper()
	data := dal.NewRecord()
	data.Set("key", key)
	o := types.ProviderSetOptions{Key: key, Data: data, TTL: seconds, Tags: []string{tagTestTag}}
	for _, f := range extra {
		f(&o)
	}
	if err := p.Set(context.Background(), o); err != nil {
		t.Fatal(err)
	}
}

func TestTagSetExpiry(t *testing.T) {
	prefix := "mc-test-expiry:"
	tagKey := prefix + "tag:" + tagTestTag
	p, rc := tagProvider(t, prefix)
	ctx := context.Background()
	reset := func() { _ = p.Flush(ctx) }

	// expires the tag set 60s after its entry
	set(t, p, "a", ttl(100))
	if s := rc.TTL(ctx, tagKey).Val().Seconds(); s <= 100 || s > 160 {
		t.Fatalf("tag ttl %v", s)
	}
	reset()
	// does not shorten the tag set when a shorter-lived entry is added
	set(t, p, "long", ttl(3600))
	set(t, p, "short", ttl(1))
	if s := rc.TTL(ctx, tagKey).Val().Seconds(); s <= 3600 {
		t.Fatalf("shortened to %v", s)
	}
	reset()
	// extends the tag set when a longer-lived entry is added
	set(t, p, "short", ttl(1))
	set(t, p, "long", ttl(3600))
	if s := rc.TTL(ctx, tagKey).Val().Seconds(); s <= 3600 {
		t.Fatalf("not extended: %v", s)
	}
	reset()
	// keeps the tag set without expiry while it indexes an entry without TTL
	set(t, p, "forever", ttl(0))
	set(t, p, "short", ttl(1))
	if d := rc.TTL(ctx, tagKey).Val(); d != -1 {
		t.Fatalf("ttl %v", d)
	}
	reset()
	set(t, p, "short", ttl(1))
	set(t, p, "forever", ttl(0))
	if d := rc.TTL(ctx, tagKey).Val(); d != -1 {
		t.Fatalf("ttl %v", d)
	}
	reset()
	// invalidates a long-lived entry by tag after a shorter-lived one was added
	set(t, p, "long", ttl(3600))
	set(t, p, "short", ttl(1))
	if rc.TTL(ctx, tagKey).Val().Seconds() <= 61 {
		rc.Unlink(ctx, tagKey)
	}
	tr := true
	if err := p.Clear(ctx, types.ProviderClearOptions{Tags: []string{tagTestTag}, Options: true, AutoInvalidate: &tr}); err != nil {
		t.Fatal(err)
	}
	if v, _ := p.Get(ctx, "long", nil); v != nil {
		t.Fatalf("long kept: %v", v)
	}
}

func TestTagSetPruning(t *testing.T) {
	prefix := "mc-test-pruning:"
	tagKey := prefix + "tag:" + tagTestTag
	p, rc := tagProvider(t, prefix)
	ctx := context.Background()
	tr, f := true, false
	// what Redis leaves once an entry (and its reverse index) expired: the
	// key is still a member of the tag set
	seedExpired := func(n int) {
		for i := 0; i < n; i++ {
			key := fmt.Sprintf("dead-%d", i)
			set(t, p, key, nil)
			rc.Unlink(ctx, prefix+key, prefix+"tags:"+key)
		}
	}
	seedExpired(1200) // more than one SSCAN batch
	if n := rc.SCard(ctx, tagKey).Val(); n != 1200 {
		t.Fatalf("seeded %d", n)
	}
	if err := p.Clear(ctx, types.ProviderClearOptions{Tags: []string{tagTestTag}, Options: true, AutoInvalidate: &tr}); err != nil {
		t.Fatal(err)
	}
	if n := rc.SCard(ctx, tagKey).Val(); n != 0 {
		t.Fatalf("auto clear left %d", n)
	}
	seedExpired(200)
	if err := p.Clear(ctx, types.ProviderClearOptions{Tags: []string{tagTestTag}}); err != nil {
		t.Fatal(err)
	}
	if n := rc.SCard(ctx, tagKey).Val(); n != 0 {
		t.Fatalf("explicit clear left %d", n)
	}
	// keeps live entries that opted out of auto-invalidation indexed
	seedExpired(50)
	set(t, p, "kept", nil, func(o *types.ProviderSetOptions) { o.HasOptions = true; o.AutoInvalidate = &f })
	set(t, p, "live", nil)
	if err := p.Clear(ctx, types.ProviderClearOptions{Tags: []string{tagTestTag}, Options: true, AutoInvalidate: &tr}); err != nil {
		t.Fatal(err)
	}
	if m := rc.SMembers(ctx, tagKey).Val(); len(m) != 1 || m[0] != prefix+"kept" {
		t.Fatalf("members %v", m)
	}
	if v, _ := p.Get(ctx, "kept", nil); v == nil {
		t.Fatal("kept cleared")
	}
	if v, _ := p.Get(ctx, "live", nil); v != nil {
		t.Fatal("live kept")
	}
	if err := p.Clear(ctx, types.ProviderClearOptions{Tags: []string{tagTestTag}}); err != nil {
		t.Fatal(err)
	}
	if v, _ := p.Get(ctx, "kept", nil); v != nil {
		t.Fatal("kept not cleared by an explicit clear")
	}
}

// TestTagIndexInteropWithNode: entries indexed by the upstream provider
// (Node.js, same Lua scripts) and by Go share the tag sets: the tag set
// expiry is only extended whichever runtime writes, and a Go clear removes
// the entries Node.js wrote (pruning the expired ones).
func TestTagIndexInteropWithNode(t *testing.T) {
	prefix := "mc-test-interop:"
	tagKey := prefix + "tag:" + tagTestTag
	p, rc := tagProvider(t, prefix)
	ctx := context.Background()
	ref := os.Getenv("MEDUSA_REFERENCE_DIR")
	if ref == "" {
		cur, _ := filepath.Abs(".")
		for {
			ref = filepath.Join(cur, "reference/medusa")
			if _, err := os.Stat(ref); err == nil || filepath.Dir(cur) == cur {
				break
			}
			cur = filepath.Dir(cur)
		}
	}
	if _, err := os.Stat(filepath.Join(ref, "packages/modules/providers/caching-redis/dist")); err != nil {
		t.Skip("built reference not available")
	}
	set(t, p, "go-long", ttl(3600))
	input, _ := json.Marshal(map[string]any{"prefix": prefix, "tag": tagTestTag, "entries": []any{
		map[string]any{"key": "node-short", "ttl": 1}, map[string]any{"key": "node-dead", "ttl": 3600},
	}})
	cmd := exec.Command("node", "testdata/interop.js", ref, os.Getenv("MEDUSA_TEST_REDIS_URL"), string(input))
	cmd.Stderr = os.Stderr
	if out, err := cmd.Output(); err != nil {
		t.Fatalf("node: %v %s", err, out)
	}
	if s := rc.TTL(ctx, tagKey).Val().Seconds(); s <= 3600 {
		t.Fatalf("node shortened the tag set: %v", s)
	}
	rc.Unlink(ctx, prefix+"node-dead", prefix+"tags:node-dead")
	tr := true
	if err := p.Clear(ctx, types.ProviderClearOptions{Tags: []string{tagTestTag}, Options: true, AutoInvalidate: &tr}); err != nil {
		t.Fatal(err)
	}
	if n := rc.SCard(ctx, tagKey).Val(); n != 0 {
		t.Fatalf("left %d members", n)
	}
	for _, k := range []string{"go-long", "node-short"} {
		if v, _ := p.Get(ctx, k, nil); v != nil {
			t.Fatalf("%s kept", k)
		}
	}
}
