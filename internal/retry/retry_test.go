package retry

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func fastConfig(attempts int) Config {
	return Config{MaxAttempts: attempts, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond}
}

var errTransient = errors.New("transient")

func TestDo_SucceedsFirstAttempt(t *testing.T) {
	calls := 0
	err := Do(context.Background(), fastConfig(3), func(attempt int) error {
		calls++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 call, got %d", calls)
	}
}

func TestDo_RetriesUntilSuccess(t *testing.T) {
	var seen []int
	err := Do(context.Background(), fastConfig(5), func(attempt int) error {
		seen = append(seen, attempt)
		if attempt < 3 {
			return errTransient
		}
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fmt.Sprint(seen) != "[1 2 3]" {
		t.Fatalf("expected attempts [1 2 3], got %v", seen)
	}
}

func TestDo_StopsAtMaxAttemptsAndReturnsLastError(t *testing.T) {
	calls := 0
	err := Do(context.Background(), fastConfig(4), func(attempt int) error {
		calls++
		return fmt.Errorf("attempt %d failed", attempt)
	})
	if calls != 4 {
		t.Fatalf("expected 4 calls, got %d", calls)
	}
	if err == nil || err.Error() != "attempt 4 failed" {
		t.Fatalf("expected last error \"attempt 4 failed\", got %v", err)
	}
}

func TestDo_PermanentErrorStopsImmediatelyAndIsUnwrapped(t *testing.T) {
	root := errors.New("bad request")
	calls := 0
	err := Do(context.Background(), fastConfig(5), func(attempt int) error {
		calls++
		return Permanent(root)
	})
	if calls != 1 {
		t.Fatalf("expected 1 call for a permanent error, got %d", calls)
	}
	if err != root {
		t.Fatalf("expected the unwrapped root error to be returned, got %v (%T)", err, err)
	}
}

func TestDo_ContextErrorsAreNotRetried(t *testing.T) {
	for _, ctxErr := range []error{context.Canceled, context.DeadlineExceeded} {
		calls := 0
		err := Do(context.Background(), fastConfig(5), func(attempt int) error {
			calls++
			return fmt.Errorf("wrapped: %w", ctxErr)
		})
		if calls != 1 {
			t.Fatalf("%v: expected 1 call, got %d", ctxErr, calls)
		}
		if !errors.Is(err, ctxErr) {
			t.Fatalf("%v: expected returned error to wrap it, got %v", ctxErr, err)
		}
	}
}

func TestDo_CancelDuringBackoffReturnsContextError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cfg := Config{MaxAttempts: 5, BaseDelay: time.Second, MaxDelay: time.Second}
	calls := 0
	start := time.Now()
	err := Do(ctx, cfg, func(attempt int) error {
		calls++
		cancel() // cancel while Do is about to sleep for 1s
		return errTransient
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected no further attempts after cancellation, got %d calls", calls)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("expected Do to abort the backoff promptly, took %v", elapsed)
	}
}

func TestDo_NonPositiveMaxAttemptsRunsOnce(t *testing.T) {
	for _, n := range []int{0, -3} {
		calls := 0
		Do(context.Background(), fastConfig(n), func(attempt int) error {
			calls++
			return errTransient
		})
		if calls != 1 {
			t.Fatalf("MaxAttempts=%d: expected 1 call, got %d", n, calls)
		}
	}
}

func TestPermanent_Nil(t *testing.T) {
	if Permanent(nil) != nil {
		t.Fatal("Permanent(nil) should be nil")
	}
}

func TestIsRetryable(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"plain", errTransient, true},
		{"permanent", Permanent(errTransient), false},
		{"wrapped permanent", fmt.Errorf("ctx: %w", Permanent(errTransient)), false},
		{"canceled", context.Canceled, false},
		{"deadline", fmt.Errorf("x: %w", context.DeadlineExceeded), false},
	}
	for _, c := range cases {
		if got := IsRetryable(c.err); got != c.want {
			t.Errorf("%s: IsRetryable = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestBackoffDelay_ExponentialWithCapAndJitter checks the delay doubles per
// attempt, never exceeds MaxDelay plus at most 20% jitter, and is never
// below the un-jittered base.
func TestBackoffDelay_ExponentialWithCapAndJitter(t *testing.T) {
	cfg := Config{BaseDelay: 100 * time.Millisecond, MaxDelay: 1 * time.Second}
	expectedBase := []time.Duration{100, 200, 400, 800, 1000, 1000}
	for i, base := range expectedBase {
		attempt := i + 1
		base *= time.Millisecond
		for n := 0; n < 50; n++ {
			d := backoffDelay(cfg, attempt)
			if d < base || d > base+base/5 {
				t.Fatalf("attempt %d: delay %v outside [%v, %v]", attempt, d, base, base+base/5)
			}
		}
	}
}

func TestBackoffDelay_ZeroBase(t *testing.T) {
	if d := backoffDelay(Config{}, 1); d != 0 {
		t.Fatalf("expected 0 delay for zero BaseDelay, got %v", d)
	}
}
