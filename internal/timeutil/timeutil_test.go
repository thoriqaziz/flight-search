package timeutil

import (
	"testing"
	"time"
)

func TestParseWithOffset(t *testing.T) {
	// All three represent the same instant: 2025-12-14T23:45:00Z.
	inputs := []string{
		"2025-12-15T06:45:00+07:00",     // RFC3339
		"2025-12-15T06:45:00+0700",      // offset without colon (Batik Air)
		"2025-12-15T06:45:00.000+07:00", // fractional seconds
		"  2025-12-15T06:45:00+07:00 ",  // surrounding whitespace
		"2025-12-14T23:45:00Z",
	}
	want := time.Date(2025, 12, 14, 23, 45, 0, 0, time.UTC)
	for _, in := range inputs {
		got, err := ParseWithOffset(in)
		if err != nil {
			t.Errorf("ParseWithOffset(%q): unexpected error: %v", in, err)
			continue
		}
		if !got.Equal(want) {
			t.Errorf("ParseWithOffset(%q) = %v, want instant %v", in, got.UTC(), want)
		}
	}
}

func TestParseWithOffset_PreservesOffset(t *testing.T) {
	got, err := ParseWithOffset("2025-12-15T08:50:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	if _, off := got.Zone(); off != 8*3600 {
		t.Fatalf("expected +08:00 offset to be preserved, got %ds", off)
	}
}

func TestParseWithOffset_Invalid(t *testing.T) {
	for _, in := range []string{"", "2025-12-15", "2025-12-15T06:45:00", "15/12/2025 06:45", "garbage"} {
		if _, err := ParseWithOffset(in); err == nil {
			t.Errorf("ParseWithOffset(%q): expected error", in)
		}
	}
}

func TestParseWithZoneName(t *testing.T) {
	// 06:00 WIB (UTC+7) and 09:00 WIT (UTC+9) are the same instant.
	wib, err := ParseWithZoneName("2025-12-15T06:00:00", "Asia/Jakarta")
	if err != nil {
		t.Fatalf("Asia/Jakarta: %v", err)
	}
	wit, err := ParseWithZoneName("2025-12-15T08:00:00", "Asia/Jayapura")
	if err != nil {
		t.Fatalf("Asia/Jayapura: %v", err)
	}
	if !wib.Equal(wit) {
		t.Fatalf("expected 06:00 WIB == 08:00 WIT, got %v vs %v", wib.UTC(), wit.UTC())
	}
	if want := time.Date(2025, 12, 14, 23, 0, 0, 0, time.UTC); !wib.Equal(want) {
		t.Fatalf("expected %v, got %v", want, wib.UTC())
	}
}

func TestParseWithZoneName_Errors(t *testing.T) {
	if _, err := ParseWithZoneName("2025-12-15T06:00:00", "Mars/Olympus"); err == nil {
		t.Error("expected error for unknown timezone")
	}
	if _, err := ParseWithZoneName("2025-12-15 06:00", "Asia/Jakarta"); err == nil {
		t.Error("expected error for malformed local datetime")
	}
}

func TestParseDurationString(t *testing.T) {
	cases := map[string]int{
		"1h 50m":    110,
		"2h":        120,
		"45m":       45,
		"1H30M":     90,
		" 3h 5m ":   185,
		"0h 0m":     0,
		"12h 15min": 735,
	}
	for in, want := range cases {
		got, err := ParseDurationString(in)
		if err != nil {
			t.Errorf("ParseDurationString(%q): unexpected error: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("ParseDurationString(%q) = %d, want %d", in, got, want)
		}
	}
	for _, in := range []string{"", "   ", "90", "abc"} {
		if _, err := ParseDurationString(in); err == nil {
			t.Errorf("ParseDurationString(%q): expected error", in)
		}
	}
}

func TestFormatMinutes(t *testing.T) {
	cases := map[int]string{
		0:   "0m",
		45:  "45m",
		60:  "1h",
		110: "1h 50m",
		225: "3h 45m",
		-5:  "0m",
	}
	for in, want := range cases {
		if got := FormatMinutes(in); got != want {
			t.Errorf("FormatMinutes(%d) = %q, want %q", in, got, want)
		}
	}
}
