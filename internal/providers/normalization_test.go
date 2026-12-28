package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"flight-search/internal/models"
)

var testParams = models.SearchParams{Origin: "CGK", Destination: "DPS", Date: "2025-12-15"}

func serveJSON(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func byNumber(flights []models.Flight) map[string]models.Flight {
	m := make(map[string]models.Flight, len(flights))
	for _, f := range flights {
		m[f.FlightNumber] = f
	}
	return m
}

// ---------------------------------------------------------------- AirAsia

const airasiaFixture = `{
  "status": "ok",
  "flights": [
    {
      "flight_code": "QZ7510", "airline": "AirAsia",
      "from_airport": "CGK", "to_airport": "DPS",
      "depart_time": "2025-12-15T04:45:00+07:00", "arrive_time": "2025-12-15T07:25:00+08:00",
      "duration_hours": 1.67, "direct_flight": true,
      "price_idr": 650000, "seats": 67, "cabin_class": "economy",
      "baggage_note": "Cabin baggage only, checked bags additional fee"
    },
    {
      "flight_code": "QZ7250", "airline": "AirAsia",
      "from_airport": "CGK", "to_airport": "DPS",
      "depart_time": "2025-12-15T15:15:00+07:00", "arrive_time": "2025-12-15T20:35:00+08:00",
      "duration_hours": 4.33, "direct_flight": false,
      "stops": [{"airport": "SOC", "wait_time_minutes": 95}],
      "price_idr": 485000, "seats": 88, "cabin_class": "economy"
    },
    {
      "flight_code": "QZ9999", "airline": "AirAsia",
      "from_airport": "CGK", "to_airport": "DPS",
      "depart_time": "2025-12-15T10:00:00+07:00", "arrive_time": "2025-12-15T14:00:00+08:00",
      "direct_flight": false,
      "price_idr": 500000, "seats": 10, "cabin_class": "economy"
    },
    {
      "flight_code": "QZBADTIME", "airline": "AirAsia",
      "from_airport": "CGK", "to_airport": "DPS",
      "depart_time": "15/12/2025 06:00", "arrive_time": "2025-12-15T08:00:00+08:00",
      "direct_flight": true, "price_idr": 500000, "seats": 1
    },
    {
      "flight_code": "QZBACKWARDS", "airline": "AirAsia",
      "from_airport": "CGK", "to_airport": "DPS",
      "depart_time": "2025-12-15T10:00:00+07:00", "arrive_time": "2025-12-15T10:00:00+08:00",
      "direct_flight": true, "price_idr": 500000, "seats": 1
    },
    {
      "flight_code": "QZFREE", "airline": "AirAsia",
      "from_airport": "CGK", "to_airport": "DPS",
      "depart_time": "2025-12-15T10:00:00+07:00", "arrive_time": "2025-12-15T13:00:00+08:00",
      "direct_flight": true, "price_idr": 0, "seats": 1
    }
  ]
}`

func TestAirAsiaProvider_Normalization(t *testing.T) {
	srv := serveJSON(t, airasiaFixture)
	p := NewAirAsiaProvider(srv.URL, http.DefaultClient, unlimitedLimiter(), noRetryConfig())
	flights, err := p.Search(context.Background(), testParams)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got := byNumber(flights)
	if len(flights) != 3 {
		t.Fatalf("expected 3 valid flights (bad time, backwards schedule and zero price skipped), got %d: %v", len(flights), keys(got))
	}
	for _, skipped := range []string{"QZBADTIME", "QZBACKWARDS", "QZFREE"} {
		if _, ok := got[skipped]; ok {
			t.Errorf("expected invalid flight %s to be skipped", skipped)
		}
	}

	direct := got["QZ7510"]
	if direct.ID != "QZ7510_AirAsia" || direct.Provider != "AirAsia" {
		t.Errorf("unexpected id/provider: %q / %q", direct.ID, direct.Provider)
	}
	if direct.Airline != (models.Airline{Name: "AirAsia", Code: "QZ"}) {
		t.Errorf("expected airline code derived from flight number, got %+v", direct.Airline)
	}
	// 04:45 WIB -> 07:25 WITA is 1h40m of real time, regardless of the
	// rounded duration_hours (1.67) the provider sends.
	if direct.Duration.TotalMinutes != 100 || direct.Duration.Formatted != "1h 40m" {
		t.Errorf("expected 100m / \"1h 40m\", got %+v", direct.Duration)
	}
	if direct.Price != (models.Price{Amount: 650000, Currency: "IDR", Formatted: "Rp 650.000"}) {
		t.Errorf("unexpected price: %+v", direct.Price)
	}
	if direct.Stops != 0 || len(direct.StopAirports) != 0 || direct.StopAirports == nil {
		t.Errorf("expected direct flight with empty (non-nil) stop list, got %d %v", direct.Stops, direct.StopAirports)
	}
	if direct.Aircraft != nil {
		t.Errorf("AirAsia doesn't supply aircraft; expected nil, got %q", *direct.Aircraft)
	}
	if direct.Amenities == nil || len(direct.Amenities) != 0 {
		t.Errorf("expected empty (non-nil) amenities, got %v", direct.Amenities)
	}
	if direct.Baggage.CarryOn != "Cabin baggage only, checked bags additional fee" || direct.Baggage.Checked != "" {
		t.Errorf("unexpected baggage: %+v", direct.Baggage)
	}
	if direct.Departure.DateTime != "2025-12-15T04:45:00+07:00" || direct.Arrival.DateTime != "2025-12-15T07:25:00+08:00" {
		t.Errorf("expected local offsets preserved, got %s -> %s", direct.Departure.DateTime, direct.Arrival.DateTime)
	}
	if direct.Departure.Timestamp != direct.DepartureTime.Unix() || direct.Arrival.Timestamp != direct.ArrivalTime.Unix() {
		t.Error("timestamps don't match parsed times")
	}

	connecting := got["QZ7250"]
	if connecting.Stops != 1 || !reflect.DeepEqual(connecting.StopAirports, []string{"SOC"}) {
		t.Errorf("expected 1 stop via SOC, got %d %v", connecting.Stops, connecting.StopAirports)
	}
	if connecting.Duration.TotalMinutes != 260 {
		t.Errorf("expected 260 minutes (15:15+07 -> 20:35+08), got %d", connecting.Duration.TotalMinutes)
	}

	noDetail := got["QZ9999"]
	if noDetail.Stops != 1 || len(noDetail.StopAirports) != 0 {
		t.Errorf("non-direct flight without stop detail should count as 1 stop, got %d %v", noDetail.Stops, noDetail.StopAirports)
	}
}

// ---------------------------------------------------------------- Batik Air

const batikFixture = `{
  "code": 200,
  "message": "OK",
  "results": [
    {
      "flightNumber": "ID6514", "airlineName": "Batik Air", "airlineIATA": "ID",
      "origin": "CGK", "destination": "DPS",
      "departureDateTime": "2025-12-15T07:15:00+0700", "arrivalDateTime": "2025-12-15T10:00:00+0800",
      "travelTime": "1h 45m", "numberOfStops": 0,
      "fare": {"basePrice": 980000, "taxes": 120000, "totalPrice": 1100000, "currencyCode": "IDR", "class": "Y"},
      "seatsAvailable": 32, "aircraftModel": "Airbus A320",
      "baggageInfo": "7kg cabin, 20kg checked",
      "onboardServices": ["Snack", "Beverage"]
    },
    {
      "flightNumber": "ID7042", "airlineName": "Batik Air", "airlineIATA": "ID",
      "origin": "CGK", "destination": "DPS",
      "departureDateTime": "2025-12-15T18:45:00+0700", "arrivalDateTime": "2025-12-15T23:50:00+0800",
      "travelTime": "4h 5m", "numberOfStops": 1,
      "connections": [{"stopAirport": "UPG", "stopDuration": "55m"}],
      "fare": {"basePrice": 850000, "taxes": 100000, "totalPrice": 950000, "currencyCode": "IDR", "class": "C"},
      "seatsAvailable": 41, "aircraftModel": "Boeing 737-800",
      "baggageInfo": "7kg cabin"
    }
  ]
}`

func TestBatikAirProvider_Normalization(t *testing.T) {
	srv := serveJSON(t, batikFixture)
	p := NewBatikAirProvider(srv.URL, http.DefaultClient, unlimitedLimiter(), noRetryConfig())
	flights, err := p.Search(context.Background(), testParams)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(flights) != 2 {
		t.Fatalf("expected 2 flights, got %d", len(flights))
	}
	got := byNumber(flights)

	direct := got["ID6514"]
	// Colon-less offsets must parse: 07:15+0700 -> 10:00+0800 is 1h45m.
	if direct.Duration.TotalMinutes != 105 {
		t.Errorf("expected 105 minutes, got %d", direct.Duration.TotalMinutes)
	}
	if direct.Departure.DateTime != "2025-12-15T07:15:00+07:00" {
		t.Errorf("expected RFC3339 output with colon offset, got %s", direct.Departure.DateTime)
	}
	// Total fare (base + taxes) is what the customer pays.
	if direct.Price.Amount != 1100000 || direct.Price.Formatted != "Rp 1.100.000" {
		t.Errorf("expected total price 1,100,000, got %+v", direct.Price)
	}
	if direct.CabinClass != "economy" {
		t.Errorf("expected fare class Y -> economy, got %q", direct.CabinClass)
	}
	if direct.Aircraft == nil || *direct.Aircraft != "Airbus A320" {
		t.Errorf("unexpected aircraft: %v", direct.Aircraft)
	}
	if direct.Baggage != (models.Baggage{CarryOn: "7kg cabin", Checked: "20kg checked"}) {
		t.Errorf("unexpected baggage split: %+v", direct.Baggage)
	}
	if !reflect.DeepEqual(direct.Amenities, []string{"Snack", "Beverage"}) {
		t.Errorf("unexpected amenities: %v", direct.Amenities)
	}

	connecting := got["ID7042"]
	if connecting.Stops != 1 || !reflect.DeepEqual(connecting.StopAirports, []string{"UPG"}) {
		t.Errorf("expected 1 stop via UPG, got %d %v", connecting.Stops, connecting.StopAirports)
	}
	if connecting.CabinClass != "business" {
		t.Errorf("expected fare class C -> business, got %q", connecting.CabinClass)
	}
	if connecting.Baggage != (models.Baggage{CarryOn: "7kg cabin"}) {
		t.Errorf("unexpected baggage without comma: %+v", connecting.Baggage)
	}
	if connecting.Amenities == nil {
		t.Error("expected non-nil amenities when provider omits them")
	}
}

func TestBatikAirProvider_APIErrorCode(t *testing.T) {
	srv := serveJSON(t, `{"code": 500, "message": "upstream maintenance", "results": []}`)
	p := NewBatikAirProvider(srv.URL, http.DefaultClient, unlimitedLimiter(), noRetryConfig())
	_, err := p.Search(context.Background(), testParams)
	if err == nil || err.Error() != "Batik Air API error: upstream maintenance" {
		t.Fatalf("expected Batik Air API error, got %v", err)
	}
}

func TestMapBatikFareClass(t *testing.T) {
	cases := map[string]string{
		"Y": "economy", "economy": "economy", "ECONOMY": "economy",
		"C": "business", "business": "business",
		"F": "first", "First": "first",
		"PREMIUM": "premium", "": "",
	}
	for in, want := range cases {
		if got := mapBatikFareClass(in); got != want {
			t.Errorf("mapBatikFareClass(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSplitBaggageInfo(t *testing.T) {
	cases := []struct{ in, carry, checked string }{
		{"7kg cabin, 20kg checked", "7kg cabin", "20kg checked"},
		{"7kg cabin,20kg checked, extra", "7kg cabin", "20kg checked, extra"},
		{"  7kg cabin  ", "7kg cabin", ""},
		{"", "", ""},
	}
	for _, c := range cases {
		carry, checked := splitBaggageInfo(c.in)
		if carry != c.carry || checked != c.checked {
			t.Errorf("splitBaggageInfo(%q) = (%q, %q), want (%q, %q)", c.in, carry, checked, c.carry, c.checked)
		}
	}
}

// ---------------------------------------------------------------- Lion Air

const lionFixture = `{
  "success": true,
  "data": {
    "available_flights": [
      {
        "id": "JT740",
        "carrier": {"name": "Lion Air", "iata": "JT"},
        "route": {
          "from": {"code": "CGK", "name": "Soekarno-Hatta", "city": "Jakarta"},
          "to": {"code": "DPS", "name": "Ngurah Rai", "city": "Denpasar"}
        },
        "schedule": {
          "departure": "2025-12-15T05:30:00", "departure_timezone": "Asia/Jakarta",
          "arrival": "2025-12-15T08:15:00", "arrival_timezone": "Asia/Makassar"
        },
        "flight_time": 105, "is_direct": true,
        "pricing": {"total": 950000, "currency": "IDR", "fare_type": "ECONOMY"},
        "seats_left": 45, "plane_type": "Boeing 737-900ER",
        "services": {
          "wifi_available": false, "meals_included": false,
          "baggage_allowance": {"cabin": "7 kg", "hold": "20 kg"}
        }
      },
      {
        "id": "JT650",
        "carrier": {"name": "Lion Air", "iata": "JT"},
        "route": {
          "from": {"code": "CGK", "city": "Jakarta"},
          "to": {"code": "DPS", "city": "Denpasar"}
        },
        "schedule": {
          "departure": "2025-12-15T16:20:00", "departure_timezone": "Asia/Jakarta",
          "arrival": "2025-12-15T21:10:00", "arrival_timezone": "Asia/Makassar"
        },
        "flight_time": 230, "is_direct": false,
        "layovers": [{"airport": "SUB", "duration_minutes": 75}],
        "pricing": {"total": 780000, "currency": "IDR", "fare_type": "Business"},
        "seats_left": 52, "plane_type": "Boeing 737-800",
        "services": {"wifi_available": true, "meals_included": true, "baggage_allowance": {"cabin": "7 kg"}}
      },
      {
        "id": "JTBADZONE",
        "carrier": {"name": "Lion Air", "iata": "JT"},
        "route": {"from": {"code": "CGK"}, "to": {"code": "DPS"}},
        "schedule": {
          "departure": "2025-12-15T05:30:00", "departure_timezone": "Asia/Nowhere",
          "arrival": "2025-12-15T08:15:00", "arrival_timezone": "Asia/Makassar"
        },
        "is_direct": true,
        "pricing": {"total": 950000, "currency": "IDR", "fare_type": "ECONOMY"}
      }
    ]
  }
}`

func TestLionAirProvider_Normalization(t *testing.T) {
	srv := serveJSON(t, lionFixture)
	p := NewLionAirProvider(srv.URL, http.DefaultClient, unlimitedLimiter(), noRetryConfig())
	flights, err := p.Search(context.Background(), testParams)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := byNumber(flights)
	if len(flights) != 2 {
		t.Fatalf("expected 2 flights (unknown timezone skipped), got %d: %v", len(flights), keys(got))
	}

	direct := got["JT740"]
	// Named zones resolve to offsets: 05:30 WIB (+07) -> 08:15 WITA (+08).
	if direct.Departure.DateTime != "2025-12-15T05:30:00+07:00" || direct.Arrival.DateTime != "2025-12-15T08:15:00+08:00" {
		t.Errorf("unexpected datetimes: %s -> %s", direct.Departure.DateTime, direct.Arrival.DateTime)
	}
	if direct.Duration.TotalMinutes != 105 {
		t.Errorf("expected 105 minutes, got %d", direct.Duration.TotalMinutes)
	}
	if direct.Departure.City != "Jakarta" || direct.Arrival.City != "Denpasar" {
		t.Errorf("unexpected cities: %q -> %q", direct.Departure.City, direct.Arrival.City)
	}
	if direct.CabinClass != "economy" {
		t.Errorf("expected fare type lowercased, got %q", direct.CabinClass)
	}
	if direct.Amenities == nil || len(direct.Amenities) != 0 {
		t.Errorf("expected no amenities, got %v", direct.Amenities)
	}
	if direct.Baggage != (models.Baggage{CarryOn: "7 kg", Checked: "20 kg"}) {
		t.Errorf("unexpected baggage: %+v", direct.Baggage)
	}

	connecting := got["JT650"]
	if connecting.Stops != 1 || !reflect.DeepEqual(connecting.StopAirports, []string{"SUB"}) {
		t.Errorf("expected stop count derived from layovers (1 via SUB), got %d %v", connecting.Stops, connecting.StopAirports)
	}
	if !reflect.DeepEqual(connecting.Amenities, []string{"wifi", "meal"}) {
		t.Errorf("expected amenities derived from service flags, got %v", connecting.Amenities)
	}
	if connecting.CabinClass != "business" {
		t.Errorf("expected \"business\", got %q", connecting.CabinClass)
	}
}

func TestLionAirProvider_SuccessFalse(t *testing.T) {
	srv := serveJSON(t, `{"success": false, "data": {"available_flights": []}}`)
	p := NewLionAirProvider(srv.URL, http.DefaultClient, unlimitedLimiter(), noRetryConfig())
	if _, err := p.Search(context.Background(), testParams); err == nil {
		t.Fatal("expected error when response reports success=false")
	}
}

// ---------------------------------------------------------------- Shared helpers

func TestBuildFlight_Validation(t *testing.T) {
	dep := time.Date(2025, 12, 15, 6, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	valid := buildFlightParams{
		Provider: "Test", FlightNumber: "XX1",
		DepTime: dep, ArrTime: dep.Add(2 * time.Hour),
		Price: models.Price{Amount: 100, Currency: "IDR"},
	}
	if _, err := buildFlight(valid); err != nil {
		t.Fatalf("valid params rejected: %v", err)
	}

	cases := map[string]func(p *buildFlightParams){
		"missing flight number": func(p *buildFlightParams) { p.FlightNumber = "" },
		"arrival before dep":    func(p *buildFlightParams) { p.ArrTime = dep.Add(-time.Minute) },
		"arrival equals dep":    func(p *buildFlightParams) { p.ArrTime = dep },
		"zero price":            func(p *buildFlightParams) { p.Price.Amount = 0 },
		"negative price":        func(p *buildFlightParams) { p.Price.Amount = -1 },
	}
	for name, mutate := range cases {
		p := valid
		mutate(&p)
		if _, err := buildFlight(p); err == nil {
			t.Errorf("%s: expected validation error", name)
		}
	}
}

func TestExtractAirlineCode(t *testing.T) {
	cases := map[string]string{"QZ7510": "QZ", "GA400": "GA", "ID6514": "ID", "QZ": "QZ", "123": "", "": ""}
	for in, want := range cases {
		if got := extractAirlineCode(in); got != want {
			t.Errorf("extractAirlineCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatGarudaBaggage(t *testing.T) {
	cases := []struct {
		in   garudaBaggage
		want models.Baggage
	}{
		{garudaBaggage{CarryOn: 1, Checked: 2}, models.Baggage{CarryOn: "1 piece", Checked: "2 pieces"}},
		{garudaBaggage{CarryOn: 1, Checked: 0}, models.Baggage{CarryOn: "1 piece"}},
		{garudaBaggage{CarryOn: -1, Checked: 3}, models.Baggage{Checked: "3 pieces"}},
	}
	for _, c := range cases {
		if got := formatGarudaBaggage(c.in); got != c.want {
			t.Errorf("formatGarudaBaggage(%+v) = %+v, want %+v", c.in, got, c.want)
		}
	}
}

func keys(m map[string]models.Flight) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
