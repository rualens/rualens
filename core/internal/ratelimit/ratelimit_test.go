package ratelimit

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// TestLimiter needs a Valkey or Redis server at RUALENS_TEST_REDIS_URL.
func TestLimiter(t *testing.T) {
	url := os.Getenv("RUALENS_TEST_REDIS_URL")
	if url == "" {
		t.Skip("RUALENS_TEST_REDIS_URL not set")
	}
	opt, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	// Two clients stand for two API replicas.
	a, b := redis.NewClient(opt), redis.NewClient(opt)
	t.Cleanup(func() { a.Close(); b.Close() })
	la, lb := New(a), New(b)
	ctx := context.Background()
	key := "test:" + uuid.NewString()
	window := 2 * time.Second

	for i := range 3 {
		l := la
		if i%2 == 1 {
			l = lb
		}
		if wait, err := l.Allow(ctx, key, 3, window); err != nil || wait != 0 {
			t.Fatalf("request %d: wait %v, err %v", i+1, wait, err)
		}
	}
	wait, err := lb.Allow(ctx, key, 3, window)
	if err != nil || wait <= 0 || wait > window {
		t.Fatalf("request over the limit: wait %v, err %v", wait, err)
	}
	if wait, _ := la.Allow(ctx, "test:"+uuid.NewString(), 3, window); wait != 0 {
		t.Errorf("another key is limited: %v", wait)
	}
	time.Sleep(wait + 100*time.Millisecond)
	if wait, err := la.Allow(ctx, key, 3, window); err != nil || wait != 0 {
		t.Errorf("after the window: wait %v, err %v", wait, err)
	}
}
