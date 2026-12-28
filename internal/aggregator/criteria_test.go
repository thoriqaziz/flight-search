package aggregator

import (
	"testing"
	"time"

	"flight-search/internal/models"
)

func flightOn(date string) models.Flight {
	dep, _ := time.Parse(time.RFC3339, date+"T15:15:00+07:00")
	return models.Flight{
		FlightNumber:  "QZ7250",
		Departure:     models.Endpoint{Airport: "CGK"},
		Arrival:       models.Endpoint{Airport: "DPS"},
		DepartureTime: dep,
	}
}

func TestFilterByCriteria_RejectsWrongDate(t *testing.T) {
	flights := []models.Flight{flightOn("2025-12-15")}
	params := models.SearchParams{Origin: "CGK", Destination: "DPS", Date: "2025-12-14"}

	got := filterByCriteria(flights, params)
	if len(got) != 0 {
		t.Fatalf("expected a flight on 2025-12-15 to be excluded from a 2025-12-14 search, got %d results", len(got))
	}
}

func TestFilterByCriteria_AcceptsMatchingDate(t *testing.T) {
	flights := []models.Flight{flightOn("2025-12-15")}
	params := models.SearchParams{Origin: "CGK", Destination: "DPS", Date: "2025-12-15"}

	got := filterByCriteria(flights, params)
	if len(got) != 1 {
		t.Fatalf("expected the matching flight to be kept, got %d results", len(got))
	}
}

func TestFilterByCriteria_RejectsWrongRoute(t *testing.T) {
	f := flightOn("2025-12-15")
	params := models.SearchParams{Origin: "CGK", Destination: "SUB", Date: "2025-12-15"}

	got := filterByCriteria([]models.Flight{f}, params)
	if len(got) != 0 {
		t.Fatalf("expected a CGK->DPS flight to be excluded from a CGK->SUB search, got %d results", len(got))
	}
}

func TestFilterByCriteria_AirportMatchIsCaseInsensitive(t *testing.T) {
	params := models.SearchParams{Origin: "cgk", Destination: "Dps", Date: "2025-12-15"}
	if got := filterByCriteria([]models.Flight{flightOn("2025-12-15")}, params); len(got) != 1 {
		t.Fatalf("expected lowercase/mixed-case airport codes to match, got %d results", len(got))
	}
}

func TestFilterByCriteria_RejectsWrongOrigin(t *testing.T) {
	params := models.SearchParams{Origin: "SUB", Destination: "DPS", Date: "2025-12-15"}
	if got := filterByCriteria([]models.Flight{flightOn("2025-12-15")}, params); len(got) != 0 {
		t.Fatalf("expected a CGK departure to be excluded from a SUB search, got %d results", len(got))
	}
}

func TestFilterByCriteria_EmptyFieldsMatchAnything(t *testing.T) {
	f := flightOn("2025-12-15")
	for name, params := range map[string]models.SearchParams{
		"no criteria":      {},
		"origin only":      {Origin: "CGK"},
		"destination only": {Destination: "DPS"},
		"date only":        {Date: "2025-12-15"},
	} {
		if got := filterByCriteria([]models.Flight{f}, params); len(got) != 1 {
			t.Errorf("%s: expected unset fields to act as wildcards, got %d results", name, len(got))
		}
	}
}

// TestFilterByCriteria_DateUsesDepartureLocalTime proves the date is
// compared in the departure airport's own timezone, not UTC: a 00:30 WIB
// departure on the 15th is still 17:30 UTC on the 14th.
func TestFilterByCriteria_DateUsesDepartureLocalTime(t *testing.T) {
	dep, err := time.Parse(time.RFC3339, "2025-12-15T00:30:00+07:00")
	if err != nil {
		t.Fatal(err)
	}
	f := models.Flight{
		Departure:     models.Endpoint{Airport: "CGK"},
		Arrival:       models.Endpoint{Airport: "DPS"},
		DepartureTime: dep,
	}
	if got := filterByCriteria([]models.Flight{f}, models.SearchParams{Date: "2025-12-15"}); len(got) != 1 {
		t.Error("expected an early-morning local departure to match its local date")
	}
	if got := filterByCriteria([]models.Flight{f}, models.SearchParams{Date: "2025-12-14"}); len(got) != 0 {
		t.Error("expected the flight not to match its UTC date")
	}
}

// TestFilterByCriteria_OvernightArrivalMatchesByDeparture proves an
// overnight flight is matched on its departure date, not its arrival date.
func TestFilterByCriteria_OvernightArrivalMatchesByDeparture(t *testing.T) {
	dep, _ := time.Parse(time.RFC3339, "2025-12-15T23:00:00+07:00")
	arr, _ := time.Parse(time.RFC3339, "2025-12-16T01:50:00+08:00")
	f := models.Flight{
		Departure:     models.Endpoint{Airport: "CGK"},
		Arrival:       models.Endpoint{Airport: "DPS"},
		DepartureTime: dep,
		ArrivalTime:   arr,
	}
	if got := filterByCriteria([]models.Flight{f}, models.SearchParams{Date: "2025-12-15"}); len(got) != 1 {
		t.Error("expected overnight flight to match its departure date")
	}
	if got := filterByCriteria([]models.Flight{f}, models.SearchParams{Date: "2025-12-16"}); len(got) != 0 {
		t.Error("expected overnight flight not to match its arrival date")
	}
}

func TestFilterByCriteria_KeepsOnlyMatchesInOrder(t *testing.T) {
	a := flightOn("2025-12-15")
	a.FlightNumber = "A"
	wrongDate := flightOn("2025-12-16")
	wrongDate.FlightNumber = "WRONG-DATE"
	wrongDest := flightOn("2025-12-15")
	wrongDest.FlightNumber = "WRONG-DEST"
	wrongDest.Arrival.Airport = "SUB"
	b := flightOn("2025-12-15")
	b.FlightNumber = "B"

	got := filterByCriteria([]models.Flight{a, wrongDate, wrongDest, b}, models.SearchParams{Origin: "CGK", Destination: "DPS", Date: "2025-12-15"})
	if len(got) != 2 || got[0].FlightNumber != "A" || got[1].FlightNumber != "B" {
		numbers := make([]string, len(got))
		for i, f := range got {
			numbers[i] = f.FlightNumber
		}
		t.Fatalf("expected [A B] in input order, got %v", numbers)
	}
}

func TestFilterByCriteria_EmptyInputReturnsEmptyNonNil(t *testing.T) {
	got := filterByCriteria(nil, models.SearchParams{Origin: "CGK"})
	if got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil slice, got %#v", got)
	}
}
