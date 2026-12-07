package zitadel

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWaitForPAT(t *testing.T) {
	poll, grace := patPoll, patGrace
	patPoll, patGrace = 5*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { patPoll, patGrace = poll, grace })
	running := func(context.Context) bool { return true }
	starting := func(context.Context) bool { return false }
	missing := filepath.Join(t.TempDir(), "admin.pat")

	t.Run("token", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "admin.pat")
		if err := os.WriteFile(path, []byte("secret\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if pat, err := waitForPAT(context.Background(), path, running); err != nil || pat != "secret" {
			t.Errorf("waitForPAT = %q, %v", pat, err)
		}
	})

	// After a restore of the zitadel database alone, Zitadel runs but never
	// writes the file again.
	t.Run("running without token", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := waitForPAT(ctx, missing, running)
		if err == nil || !strings.Contains(err.Error(), "zitadel-bootstrap volume") {
			t.Errorf("waitForPAT error = %v, want one about the zitadel-bootstrap volume", err)
		}
	})

	// While Zitadel starts, the file may still come: wait until the deadline.
	t.Run("starting", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		if _, err := waitForPAT(ctx, missing, starting); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("waitForPAT error = %v, want the deadline", err)
		}
	})
}
