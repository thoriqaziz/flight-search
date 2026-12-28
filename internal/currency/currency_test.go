package currency

import "testing"

func TestFormat(t *testing.T) {
	cases := []struct {
		amount float64
		code   string
		want   string
	}{
		{1250000, "IDR", "Rp 1.250.000"},
		{999, "IDR", "Rp 999"},
		{1000, "IDR", "Rp 1.000"},
		{0, "IDR", "Rp 0"},
		{1250000.6, "IDR", "Rp 1.250.001"}, // IDR has no decimals: rounds
		{1234.5, "USD", "$1,234.50"},
		{1234567.891, "USD", "$1,234,567.89"},
		{0.005, "USD", "$0.01"},
		{99.999, "USD", "$100.00"}, // rounding carries into the whole part
		{250, "SGD", "S$250.00"},
		{1500, "MYR", "RM 1,500.00"},
		{-1500, "IDR", "-Rp 1.500"},
		{1500, " idr ", "Rp 1.500"},   // code is trimmed and case-insensitive
		{1500, "EUR", "EUR 1,500.00"}, // unknown code falls back to "<CODE> "
	}
	for _, c := range cases {
		if got := Format(c.amount, c.code); got != c.want {
			t.Errorf("Format(%v, %q) = %q, want %q", c.amount, c.code, got, c.want)
		}
	}
}

func TestGroupThousands(t *testing.T) {
	cases := map[string]string{
		"1":          "1",
		"123":        "123",
		"1234":       "1.234",
		"123456":     "123.456",
		"1234567":    "1.234.567",
		"1234567890": "1.234.567.890",
	}
	for in, want := range cases {
		if got := groupThousands(in, '.'); got != want {
			t.Errorf("groupThousands(%q) = %q, want %q", in, got, want)
		}
	}
}
