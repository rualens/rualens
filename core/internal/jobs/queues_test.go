package jobs

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
)

// TestQueues needs a Valkey or Redis server at RUALENS_TEST_REDIS_URL.
func TestQueues(t *testing.T) {
	url := os.Getenv("RUALENS_TEST_REDIS_URL")
	if url == "" {
		t.Skip("RUALENS_TEST_REDIS_URL not set")
	}
	opt, err := RedisOpt(url)
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(opt, nil)
	t.Cleanup(func() { c.Close() })
	ctx := context.Background()
	qs, err := c.Queues(ctx)
	if err != nil || len(qs) != 2 {
		t.Fatalf("Queues() = %+v, %v", qs, err)
	}
	before := qs[0].Pending
	if err := c.EnqueueFetch(ctx, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if qs, err = c.Queues(ctx); err != nil || qs[0].Name != queueDefault || qs[0].Pending != before+1 {
		t.Errorf("after a fetch: %+v, %v", qs, err)
	}
}
