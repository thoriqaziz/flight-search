package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"flight-search/internal/models"
)

const garudaFixture = `{
  "status": "success",
  "flights": [
    {
      "flight_id": "GA400",
      "airline": "Garuda Indonesia",
      "airline_code": "GA",
      "departure": {"airport": "CGK", "city": "Jakarta", "time": "2025-12-15T06:00:00+07:00", "terminal": "3"},
      "arrival": {"airport": "DPS", "city": "Denpasar", "time": "2025-12-15T08:50:00+08:00", "terminal": "I"},
      "duration_minutes": 110,
      "stops": 0,
      "aircraft": "Boeing 737-800",
      "price": {"amount": 1250000, "currency": "IDR"},
      "available_seats": 28,
      "fare_class": "economy",
      "baggage": {"carry_on": 1, "checked": 2},
      "amenities": ["wifi", "meal"]
    },
    {
      "flight_id": "GA315",
      "airline": "Garuda Indonesia",
      "airline_code": "GA",
      "departure": {"airport": "CGK", "city": "Jakarta", "time": "2025-12-15T14:00:00+07:00", "terminal": "3"},
      "arrival": {"airport": "SUB", "city": "Surabaya", "time": "2025-12-15T15:30:00+07:00", "terminal": "2"},
      "duration_minutes": 90,
      "stops": 0,
      "aircraft": "Boeing 737",
      "price": {"amount": 1850000, "currency": "IDR"},
      "segments": [
        {
          "flight_number": "GA315",
          "departure": {"airport": "CGK", "time": "2025-12-15T14:00:00+07:00"},
          "arrival": {"airport": "SUB", "time": "2025-12-15T15:30:00+07:00"},
          "duration_minutes": 90
        },
        {
          "flight_number": "GA332",
          "departure": {"airport": "SUB", "time": "2025-12-15T17:15:00+07:00"},
          "arrival": {"airport": "DPS", "time": "2025-12-15T18:45:00+08:00"},
          "duration_minutes": 90,
          "layover_minutes": 105
        }
      ],
      "available_seats": 22,
      "fare_class": "economy",
      "baggage": {"carry_on": 1, "checked": 2}
    }
  ]
}`

func TestGarudaProvider_Search(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(garudaFixture))
	}))
	defer srv.Close()

	p := NewGarudaProvider(srv.URL, http.DefaultClient, unlimitedLimiter(), noRetryConfig())
	flights, err := p.Search(context.Background(), models.SearchParams{Origin: "CGK", Destination: "DPS", Date: "2025-12-15"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(flights) != 2 {
		t.Fatalf("expected 2 flights, got %d", len(flights))
	}

	direct := flights[0]
	if direct.Duration.TotalMinutes != 110 {
		t.Errorf("GA400: expected 110 minute duration, got %d", direct.Duration.TotalMinutes)
	}
	if direct.Stops != 0 {
		t.Errorf("GA400: expected 0 stops, got %d", direct.Stops)
	}
	if direct.Price.Formatted != "Rp 1.250.000" {
		t.Errorf("GA400: expected formatted price \"Rp 1.250.000\", got %q", direct.Price.Formatted)
	}

	connecting := flights[1]
	// The fixture's top-level fields lie (arrival airport SUB, stops 0);
	// the segment chain says otherwise and must win.
	if connecting.Arrival.Airport != "DPS" {
		t.Errorf("GA315: expected resolved arrival airport DPS (from segments), got %s", connecting.Arrival.Airport)
	}
	if connecting.Stops != 1 {
		t.Errorf("GA315: expected 1 stop (from segment count), got %d", connecting.Stops)
	}
	if len(connecting.StopAirports) != 1 || connecting.StopAirports[0] != "SUB" {
		t.Errorf("GA315: expected stop airports [SUB], got %v", connecting.StopAirports)
	}
	// Ground truth is the actual elapsed wall-clock time between first
	// departure (14:00+07:00) and final arrival (18:45+08:00): 3h45m = 225
	// minutes. This deliberately does NOT match duration_minutes (90),
	// nor the naive sum of segment durations + layover (90+105+90=285,
	// which double-counts a timezone-crossing segment whose own stated
	// duration_minutes ignores the WIB->WITA change).
	if connecting.Duration.TotalMinutes != 225 {
		t.Errorf("GA315: expected 225 minute total duration derived from timestamps, got %d", connecting.Duration.TotalMinutes)
	}
}

func TestGarudaProvider_UpstreamFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	p := NewGarudaProvider(srv.URL, http.DefaultClient, unlimitedLimiter(), noRetryConfig())
	_, err := p.Search(context.Background(), models.SearchParams{Origin: "CGK", Destination: "DPS", Date: "2025-12-15"})
	if err == nil {
		t.Fatal("expected error for HTTP 500 upstream response")
	}
}

func TestGarudaProvider_MalformedJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status": "success", "flights": [ not json`))
	}))
	defer srv.Close()

	p := NewGarudaProvider(srv.URL, http.DefaultClient, unlimitedLimiter(), noRetryConfig())
	_, err := p.Search(context.Background(), models.SearchParams{Origin: "CGK", Destination: "DPS", Date: "2025-12-15"})
	if err == nil {
		t.Fatal("expected error for malformed JSON")
	}
}
