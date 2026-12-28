package aggregator

import (
	"reflect"
	"testing"

	"flight-search/internal/models"
)

func flight(provider string, price float64) models.Flight {
	return models.Flight{
		Provider:     provider,
		FlightNumber: "QZ7250",
		Departure:    models.Endpoint{Airport: "CGK", DateTime: "2025-12-15T15:15:00+07:00"},
		Arrival:      models.Endpoint{Airport: "DPS", DateTime: "2025-12-15T20:35:00+08:00"},
		Price:        models.Price{Amount: price, Currency: "IDR"},
	}
}

func TestMergeDuplicates_SameFlightAcrossProviders(t *testing.T) {
	input := []models.Flight{
		flight("OTA-A", 520000),
		flight("AirAsia", 485000),
		flight("OTA-B", 510000),
	}

	merged := mergeDuplicates(input)
	if len(merged) != 1 {
		t.Fatalf("expected 1 merged flight, got %d", len(merged))
	}

	best := merged[0]
	if best.Provider != "AirAsia" || best.Price.Amount != 485000 {
		t.Errorf("expected cheapest provider AirAsia @485000 to win, got %s @%v", best.Provider, best.Price.Amount)
	}
	if len(best.PriceComparison) != 3 {
		t.Fatalf("expected 3 price comparisons, got %d", len(best.PriceComparison))
	}
	if best.PriceComparison[0].Amount != 485000 {
		t.Errorf("expected comparisons sorted ascending by price, first was %v", best.PriceComparison[0].Amount)
	}
}

func TestMergeDuplicates_DistinctFlightsUntouched(t *testing.T) {
	a := flight("AirAsia", 485000)
	b := flight("Batik Air", 950000)
	b.FlightNumber = "ID7042"

	merged := mergeDuplicates([]models.Flight{a, b})
	if len(merged) != 2 {
		t.Fatalf("expected 2 distinct flights, got %d", len(merged))
	}
	for _, f := range merged {
		if f.PriceComparison != nil {
			t.Errorf("distinct flight %s should not have price comparisons", f.FlightNumber)
		}
	}
}

func TestMergeDuplicates_ComparisonCarriesProviderDetails(t *testing.T) {
	a := flight("AirAsia", 485000)
	a.Price.Formatted = "Rp 485.000"
	b := flight("OTA-A", 520000)
	b.Price.Formatted = "Rp 520.000"

	merged := mergeDuplicates([]models.Flight{b, a})
	want := []models.ProviderPrice{
		{Provider: "AirAsia", Amount: 485000, Currency: "IDR", Formatted: "Rp 485.000"},
		{Provider: "OTA-A", Amount: 520000, Currency: "IDR", Formatted: "Rp 520.000"},
	}
	if !reflect.DeepEqual(merged[0].PriceComparison, want) {
		t.Fatalf("unexpected comparisons:\n got  %+v\n want %+v", merged[0].PriceComparison, want)
	}
}

// TestMergeDuplicates_TieKeepsFirstSeen proves equal prices resolve
// deterministically to whichever provider appeared first.
func TestMergeDuplicates_TieKeepsFirstSeen(t *testing.T) {
	merged := mergeDuplicates([]models.Flight{
		flight("OTA-A", 500000),
		flight("AirAsia", 500000),
	})
	if merged[0].Provider != "OTA-A" {
		t.Fatalf("expected tie to keep first-seen provider OTA-A, got %s", merged[0].Provider)
	}
	if merged[0].PriceComparison[0].Provider != "OTA-A" || merged[0].PriceComparison[1].Provider != "AirAsia" {
		t.Fatalf("expected tied comparisons to keep input order, got %+v", merged[0].PriceComparison)
	}
}

// TestMergeDuplicates_KeyFields proves each part of the dedupe key matters:
// a different flight number, route or departure time is a different flight.
func TestMergeDuplicates_KeyFields(t *testing.T) {
	cases := map[string]func(f *models.Flight){
		"flight number":         func(f *models.Flight) { f.FlightNumber = "QZ7251" },
		"origin":                func(f *models.Flight) { f.Departure.Airport = "HLP" },
		"destination":           func(f *models.Flight) { f.Arrival.Airport = "LOP" },
		"departure (other day)": func(f *models.Flight) { f.Departure.DateTime = "2025-12-16T15:15:00+07:00" },
	}
	for name, mutate := range cases {
		other := flight("OTA-A", 500000)
		mutate(&other)
		if merged := mergeDuplicates([]models.Flight{flight("AirAsia", 485000), other}); len(merged) != 2 {
			t.Errorf("%s differs: expected 2 separate flights, got %d", name, len(merged))
		}
	}
}

// TestMergeDuplicates_ArrivalTimeNotInKey proves two listings of the same
// departure merge even if providers report slightly different arrivals.
func TestMergeDuplicates_ArrivalTimeNotInKey(t *testing.T) {
	other := flight("OTA-A", 500000)
	other.Arrival.DateTime = "2025-12-15T20:40:00+08:00"
	if merged := mergeDuplicates([]models.Flight{flight("AirAsia", 485000), other}); len(merged) != 1 {
		t.Fatalf("expected listings differing only by arrival time to merge, got %d", len(merged))
	}
}

func TestMergeDuplicates_PreservesFirstSeenOrder(t *testing.T) {
	x := flight("AirAsia", 485000)
	x.FlightNumber = "X"
	y := flight("Batik Air", 950000)
	y.FlightNumber = "Y"
	xDup := x
	xDup.Provider = "OTA-A"
	xDup.Price.Amount = 400000
	z := flight("Lion Air", 700000)
	z.FlightNumber = "Z"

	merged := mergeDuplicates([]models.Flight{x, y, xDup, z})
	var order []string
	for _, f := range merged {
		order = append(order, f.FlightNumber)
	}
	if !reflect.DeepEqual(order, []string{"X", "Y", "Z"}) {
		t.Fatalf("expected groups in first-seen order [X Y Z], got %v", order)
	}
	if merged[0].Provider != "OTA-A" {
		t.Errorf("expected cheaper later duplicate to win group X, got %s", merged[0].Provider)
	}
}

func TestMergeDuplicates_DoesNotMutateInput(t *testing.T) {
	input := []models.Flight{flight("OTA-A", 520000), flight("AirAsia", 485000)}
	mergeDuplicates(input)
	if input[0].Provider != "OTA-A" || input[1].Provider != "AirAsia" {
		t.Fatalf("expected input order untouched, got %s, %s", input[0].Provider, input[1].Provider)
	}
	if input[0].PriceComparison != nil || input[1].PriceComparison != nil {
		t.Fatal("expected input flights not to gain price comparisons")
	}
}

func TestMergeDuplicates_EmptyInput(t *testing.T) {
	if got := mergeDuplicates(nil); got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil slice, got %#v", got)
	}
}
