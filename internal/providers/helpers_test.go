package providers

import (
	"time"

	"flight-search/internal/ratelimit"
	"flight-search/internal/retry"
)

// unlimitedLimiter returns a limiter that never blocks (a refill rate of 0
// makes Wait a no-op), so tests aren't slowed by rate limiting.
func unlimitedLimiter() *ratelimit.Limiter {
	return ratelimit.New(0, 1)
}

// noRetryConfig makes exactly one attempt. MaxAttempts must be non-zero:
// newResilientClient treats a zero value as "use the default config".
func noRetryConfig() retry.Config {
	return retry.Config{MaxAttempts: 1}
}

// fastRetryConfig retries up to maxAttempts times with tiny backoff delays
// so retry-path tests run quickly.
func fastRetryConfig(maxAttempts int) retry.Config {
	return retry.Config{MaxAttempts: maxAttempts, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond}
}
