package display

import (
	"testing"
	"time"
)

func TestDatesNameTheirZone(t *testing.T) {
	accra := time.Date(2026, 12, 24, 5, 28, 41, 0, time.FixedZone("test", 2*60*60))
	if got := Time(accra); got != "24 Dec 2026, 03:28 UTC" {
		t.Fatalf("Time() = %q", got)
	}
	if got := Day(accra); got != "24 Dec 2026" {
		t.Fatalf("Day() = %q", got)
	}
	if Time(time.Time{})+Day(time.Time{})+Ago(time.Time{}, accra) != "" {
		t.Fatal("a missing time must render nothing")
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		age  time.Duration
		want string
	}{
		{30 * time.Second, "just now"}, {-30 * time.Second, "just now"},
		{time.Minute, "1 minute ago"}, {59 * time.Minute, "59 minutes ago"},
		{time.Hour, "1 hour ago"}, {23 * time.Hour, "23 hours ago"},
		{25 * time.Hour, "yesterday"}, {49 * time.Hour, "2 days ago"},
		{40 * 24 * time.Hour, "14 Nov 2026"},
		{-5 * time.Minute, "in 5 minutes"}, {-time.Hour, "in 1 hour"}, {-72 * time.Hour, "in 3 days"},
	} {
		if got := Ago(now.Add(-test.age), now); got != test.want {
			t.Errorf("Ago(%s) = %q, want %q", test.age, got, test.want)
		}
	}
}

func TestSizes(t *testing.T) {
	// format.test.cjs holds the scripts to the same list.
	for size, want := range map[int64]string{
		-1: "0 B", 0: "0 B", 1023: "1023 B", 1024: "1 KB", 1536: "1.5 KB", 1048575: "1 MB",
		20 << 20: "20 MB", 366 << 20: "366 MB", 1536 << 20: "1.5 GB", 5 << 30: "5 GB",
		10752 << 20: "10.5 GB", 3 << 40: "3 TB", 5000 << 40: "5000 TB",
	} {
		if got := Bytes(size); got != want {
			t.Errorf("Bytes(%d) = %q, want %q", size, got, want)
		}
	}
	for size, want := range map[int]string{-1: "unlimited", 0: "0 MB", 512: "512 MB", 5 * 1024: "5 GB"} {
		if got := Megabytes(size); got != want {
			t.Errorf("Megabytes(%d) = %q, want %q", size, got, want)
		}
	}
}

func TestPrices(t *testing.T) {
	for _, test := range []struct {
		hundredths int64
		code, want string
	}{
		{1900, "USD", "$19.00"}, {125050, "GHS", "GH₵1,250.50"}, {123456789, "KES", "KES 1,234,567.89"},
		{900000, "XOF", "XOF 9,000"}, {0, "EUR", "€0.00"},
	} {
		if got := Price(test.hundredths, test.code); got != test.want {
			t.Errorf("Price(%d, %s) = %q, want %q", test.hundredths, test.code, got, test.want)
		}
	}
	for raw, want := range map[string]int64{"19": 1900, "19.5": 1950, " 1,250.50 ": 125050, "0": 0, "0.05": 5} {
		if got, ok := ParseAmount(raw); !ok || got != want {
			t.Errorf("ParseAmount(%q) = %d, %v, want %d", raw, got, ok, want)
		}
	}
	for _, raw := range []string{"", "-1", "+1", "1.", ".5", "1.234", "ten", "1.2.3", "99999999", "123456789"} {
		if got, ok := ParseAmount(raw); ok {
			t.Errorf("ParseAmount(%q) = %d, want a refusal", raw, got)
		}
	}
	if Amount(1900) != "19" || Amount(1950) != "19.50" {
		t.Fatalf("Amount() = %q, %q", Amount(1900), Amount(1950))
	}
}

func TestCurrencies(t *testing.T) {
	last := ""
	for _, currency := range Currencies() {
		if len(currency.Code) != 3 || currency.Name == "" || currency.Code <= last {
			t.Errorf("currency %+v is incomplete or out of order", currency)
		}
		last = currency.Code
	}
	if _, ok := FindCurrency(DefaultCurrency); !ok {
		t.Fatal("the default currency is missing")
	}
}
