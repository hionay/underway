package run

import (
	"context"
	"testing"
	"time"
)

// A child that outlives the command holds its stdout open; Output must not wait for it.
func TestExecLeftoverChild(t *testing.T) {
	t.Run("timeout", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		start := time.Now()
		if _, err := (Exec{}).Output(ctx, "sh", "-c", "sleep 8; :"); err == nil {
			t.Error("no error for a killed command")
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("returned after %s", d)
		}
	})
	t.Run("finished", func(t *testing.T) { // it did its work: the output counts, and there is no error
		t.Parallel()
		start := time.Now()
		out, err := (Exec{}).Output(context.Background(), "sh", "-c", "sleep 8 & echo hi")
		if err != nil || string(out) != "hi\n" {
			t.Errorf("got %q, %v", out, err)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("returned after %s", d)
		}
	})
}
