package providers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"flight-search/internal/models"
	"flight-search/internal/ratelimit"
	"flight-search/internal/retry"
)

// TestAirAsiaProvider_RetriesOnServerErrorThenSucceeds proves the retry path
// actually runs end-to-end through a real provider: an upstream that fails
// twice with a transient 503 and then succeeds should still return a
// successful result, not the initial failure.
func TestAirAsiaProvider_RetriesOnServerErrorThenSucceeds(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&attempts, 1) < 3 {
			http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok","flights":[]}`))
	}))
	defer srv.Close()

	p := NewAirAsiaProvider(srv.URL, http.DefaultClient, unlimitedLimiter(), fastRetryConfig(5))
	_, err := p.Search(context.Background(), models.SearchParams{Origin: "CGK", Destination: "DPS", Date: "2025-12-15"})
	if err != nil {
		t.Fatalf("expected eventual success after retries, got error: %v", err)
	}
	if got := atomic.LoadInt32(&attempts); got != 3 {
		t.Fatalf("expected exactly 3 attempts (2 failures + 1 success), got %d", got)
	}
}

// TestAirAsiaProvider_DoesNotRetryOnClientError proves a definitive 4xx
// response is treated as non-retryable: retrying the exact same bad request
// would just waste attempts and time.
func TestAirAsiaProvider_DoesNotRetryOnClientError(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		http.Error(w, "bad request", http.StatusBadRequest)
	}))
	defer srv.Close()

	p := NewAirAsiaProvider(srv.URL, http.DefaultClient, unlimitedLimiter(), fastRetryConfig(5))
	_, err := p.Search(context.Background(), models.SearchParams{Origin: "CGK", Destination: "DPS", Date: "2025-12-15"})
	if err == nil {
		t.Fatal("expected an error for a 400 response")
	}
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Fatalf("expected exactly 1 attempt (400 is not retryable), got %d", got)
	}
}

// TestAirAsiaProvider_ExhaustsRetriesOnPersistentServerError proves a
// consistently failing upstream still eventually gives up (bounded by
// MaxAttempts) rather than retrying forever.
func TestAirAsiaProvider_ExhaustsRetriesOnPersistentServerError(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	p := NewAirAsiaProvider(srv.URL, http.DefaultClient, unlimitedLimiter(), fastRetryConfig(3))
	_, err := p.Search(context.Background(), models.SearchParams{Origin: "CGK", Destination: "DPS", Date: "2025-12-15"})
	if err == nil {
		t.Fatal("expected an error once retries are exhausted")
	}
	if got := atomic.LoadInt32(&attempts); got != 3 {
		t.Fatalf("expected exactly 3 attempts, got %d", got)
	}
}

// TestAirAsiaProvider_RateLimiterThrottlesRequests proves the configured
// rate limiter is actually consulted before each HTTP call: once its burst
// is exhausted, a subsequent search must wait for a token to refill.
func TestAirAsiaProvider_RateLimiterThrottlesRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok","flights":[]}`))
	}))
	defer srv.Close()

	limiter := ratelimit.New(100, 1) // burst of 1, refills every 10ms
	p := NewAirAsiaProvider(srv.URL, http.DefaultClient, limiter, noRetryConfig())
	params := models.SearchParams{Origin: "CGK", Destination: "DPS", Date: "2025-12-15"}

	if _, err := p.Search(context.Background(), params); err != nil {
		t.Fatalf("unexpected error on first (burst) search: %v", err)
	}

	start := time.Now()
	if _, err := p.Search(context.Background(), params); err != nil {
		t.Fatalf("unexpected error on second search: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 5*time.Millisecond {
		t.Fatalf("expected second search to be throttled by the rate limiter, took only %v", elapsed)
	}
}

// TestAirAsiaProvider_RetriesOnTooManyRequests proves 429 is treated as
// transient (the provider is asking us to back off, not rejecting the
// request outright).
func TestAirAsiaProvider_RetriesOnTooManyRequests(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&attempts, 1) == 1 {
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		w.Write([]byte(`{"status":"ok","flights":[]}`))
	}))
	defer srv.Close()

	p := NewAirAsiaProvider(srv.URL, http.DefaultClient, unlimitedLimiter(), fastRetryConfig(3))
	if _, err := p.Search(context.Background(), testParams); err != nil {
		t.Fatalf("expected success after a 429 retry, got %v", err)
	}
	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Fatalf("expected 2 attempts, got %d", got)
	}
}

// TestAirAsiaProvider_RetriesOnMalformedJSON proves a garbled body (e.g. a
// truncated response) is retried like any other transient failure.
func TestAirAsiaProvider_RetriesOnMalformedJSON(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&attempts, 1) == 1 {
			w.Write([]byte(`{"status":"ok","flights":[`))
			return
		}
		w.Write([]byte(`{"status":"ok","flights":[]}`))
	}))
	defer srv.Close()

	p := NewAirAsiaProvider(srv.URL, http.DefaultClient, unlimitedLimiter(), fastRetryConfig(3))
	if _, err := p.Search(context.Background(), testParams); err != nil {
		t.Fatalf("expected success after retrying malformed JSON, got %v", err)
	}
	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Fatalf("expected 2 attempts, got %d", got)
	}
}

// TestProvider_InvalidURLIsNotRetried proves a configuration error fails
// fast instead of burning retry attempts.
func TestProvider_InvalidURLIsNotRetried(t *testing.T) {
	cfg := retry.Config{MaxAttempts: 5, BaseDelay: 200 * time.Millisecond}
	p := NewAirAsiaProvider("://not a url", http.DefaultClient, unlimitedLimiter(), cfg)
	start := time.Now()
	if _, err := p.Search(context.Background(), testParams); err == nil {
		t.Fatal("expected an error for an invalid provider URL")
	}
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("expected config error to fail without backoff, took %v", elapsed)
	}
}

// TestProvider_ContextCancelStopsRetries proves a cancelled search stops
// retrying instead of running the remaining attempts.
func TestProvider_ContextCancelStopsRetries(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	cfg := retry.Config{MaxAttempts: 10, BaseDelay: time.Second, MaxDelay: time.Second}
	p := NewAirAsiaProvider(srv.URL, http.DefaultClient, unlimitedLimiter(), cfg)
	_, err := p.Search(ctx, testParams)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Fatalf("expected 1 attempt before the deadline hit, got %d", got)
	}
}

// TestProvider_RateLimiterConsultedOnEveryRetry proves retries also go
// through the limiter, so a flaky upstream can't be hammered past its
// rate limit.
func TestProvider_RateLimiterConsultedOnEveryRetry(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&attempts, 1) < 3 {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{"status":"ok","flights":[]}`))
	}))
	defer srv.Close()

	limiter := ratelimit.New(50, 1) // one token every 20ms
	retryCfg := retry.Config{MaxAttempts: 3, BaseDelay: time.Microsecond, MaxDelay: time.Microsecond}
	p := NewAirAsiaProvider(srv.URL, http.DefaultClient, limiter, retryCfg)

	start := time.Now()
	if _, err := p.Search(context.Background(), testParams); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Backoff is ~0, so the only thing spacing out the 3 attempts is the
	// limiter: burst 1 + 2 refills at 20ms => >= ~40ms.
	if elapsed := time.Since(start); elapsed < 30*time.Millisecond {
		t.Fatalf("expected retries to be throttled by the limiter, 3 attempts took only %v", elapsed)
	}
}

// TestProvider_RateLimiterWaitRespectsContext proves a search waiting on
// an exhausted limiter returns when its context ends, without calling the
// upstream.
func TestProvider_RateLimiterWaitRespectsContext(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.Write([]byte(`{"status":"ok","flights":[]}`))
	}))
	defer srv.Close()

	limiter := ratelimit.New(0.1, 1) // next token in 10s
	p := NewAirAsiaProvider(srv.URL, http.DefaultClient, limiter, fastRetryConfig(3))
	if _, err := p.Search(context.Background(), testParams); err != nil {
		t.Fatalf("first search: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err := p.Search(ctx, testParams)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded while waiting on limiter, got %v", err)
	}
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Fatalf("expected upstream to be called only once, got %d", got)
	}
}

// TestProvider_SharedLimiterAcrossProviders proves one limiter instance
// throttles every provider it's given, not just one.
func TestProvider_SharedLimiterAcrossProviders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"success","flights":[]}`))
	}))
	defer srv.Close()

	limiter := ratelimit.New(50, 1)
	a := NewAirAsiaProvider(srv.URL, http.DefaultClient, limiter, noRetryConfig())
	g := NewGarudaProvider(srv.URL, http.DefaultClient, limiter, noRetryConfig())

	if _, err := a.Search(context.Background(), testParams); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := g.Search(context.Background(), testParams); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 10*time.Millisecond {
		t.Fatalf("expected second provider to wait on the shared limiter, took %v", elapsed)
	}
}

func TestIsRetryableHTTPError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"network error", errors.New("connection refused"), true},
		{"config error", &configError{errors.New("bad url")}, false},
		{"wrapped config error", fmt.Errorf("x: %w", &configError{errors.New("bad url")}), false},
		{"400", &httpStatusError{statusCode: 400}, false},
		{"401", &httpStatusError{statusCode: 401}, false},
		{"404", &httpStatusError{statusCode: 404}, false},
		{"429", &httpStatusError{statusCode: 429}, true},
		{"500", &httpStatusError{statusCode: 500}, true},
		{"502", &httpStatusError{statusCode: 502}, true},
		{"503", &httpStatusError{statusCode: 503}, true},
	}
	for _, c := range cases {
		if got := isRetryableHTTPError(c.err); got != c.want {
			t.Errorf("%s: isRetryableHTTPError = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestNewResilientClient_Defaults(t *testing.T) {
	c := newResilientClient(nil, nil, retry.Config{})
	if c.httpClient != http.DefaultClient {
		t.Error("expected nil http client to default to http.DefaultClient")
	}
	if c.retryCfg != retry.DefaultConfig() {
		t.Errorf("expected zero retry config to default, got %+v", c.retryCfg)
	}
}
