// Package display holds the panel's one format for dates, sizes and prices.
// The scripts use the same formats from web/static/format.js.
package display

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Time renders a moment. It always names its time zone.
func Time(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format("2 Jan 2006, 15:04 UTC")
}

// Day renders a calendar day.
func Day(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format("2 Jan 2006")
}

// Ago renders how long ago something happened. Pages always pair it with the
// exact time.
func Ago(value, now time.Time) string {
	if value.IsZero() {
		return ""
	}
	age := now.Sub(value)
	switch {
	case age <= -24*time.Hour:
		return "in " + count(int(-age/(24*time.Hour)), "day")
	case age <= -time.Hour:
		return "in " + count(int(-age/time.Hour), "hour")
	case age <= -time.Minute:
		return "in " + count(int(-age/time.Minute), "minute")
	case age < time.Minute:
		return "just now"
	case age < time.Hour:
		return count(int(age/time.Minute), "minute") + " ago"
	case age < 24*time.Hour:
		return count(int(age/time.Hour), "hour") + " ago"
	case age < 48*time.Hour:
		return "yesterday"
	case age < 30*24*time.Hour:
		return count(int(age/(24*time.Hour)), "day") + " ago"
	default:
		return Day(value)
	}
}

func count(value int, noun string) string {
	if value == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(value) + " " + noun + "s"
}

// Bytes renders a size. One KB is 1,024 bytes.
func Bytes(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", max(size, 0))
	}
	units := []string{"KB", "MB", "GB", "TB"}
	value, unit := float64(size)/1024, 0
	for ; unit < len(units)-1 && rounded(value) >= 1024; unit++ {
		value /= 1024
	}
	return strconv.FormatFloat(rounded(value), 'f', -1, 64) + " " + units[unit]
}

// rounded keeps one decimal below 100 and none above it.
func rounded(value float64) float64 {
	if value < 99.95 {
		return math.Round(value*10) / 10
	}
	return math.Round(value)
}

// Megabytes renders a size kept in megabytes. A negative one has no limit.
func Megabytes(size int) string {
	if size < 0 {
		return "unlimited"
	}
	if size == 0 {
		return "0 MB"
	}
	return Bytes(int64(size) << 20)
}

// Currency is one that plan prices can be shown in.
type Currency struct {
	Code, Name, Symbol string
	// Whole marks a currency that is not divided into hundredths.
	Whole bool
}

// DefaultCurrency is used until the administrator chooses another.
const DefaultCurrency = "USD"

var currencies = []Currency{
	{Code: "AED", Name: "UAE dirham"},
	{Code: "ARS", Name: "Argentine peso"},
	{Code: "AUD", Name: "Australian dollar", Symbol: "A$"},
	{Code: "BDT", Name: "Bangladeshi taka", Symbol: "৳"},
	{Code: "BRL", Name: "Brazilian real", Symbol: "R$"},
	{Code: "CAD", Name: "Canadian dollar", Symbol: "CA$"},
	{Code: "CHF", Name: "Swiss franc"},
	{Code: "CLP", Name: "Chilean peso", Whole: true},
	{Code: "CNY", Name: "Chinese yuan", Symbol: "CN¥"},
	{Code: "COP", Name: "Colombian peso"},
	{Code: "CZK", Name: "Czech koruna"},
	{Code: "DKK", Name: "Danish krone"},
	{Code: "EGP", Name: "Egyptian pound"},
	{Code: "ETB", Name: "Ethiopian birr"},
	{Code: "EUR", Name: "Euro", Symbol: "€"},
	{Code: "GBP", Name: "Pound sterling", Symbol: "£"},
	{Code: "GHS", Name: "Ghanaian cedi", Symbol: "GH₵"},
	{Code: "HKD", Name: "Hong Kong dollar", Symbol: "HK$"},
	{Code: "HUF", Name: "Hungarian forint"},
	{Code: "IDR", Name: "Indonesian rupiah"},
	{Code: "ILS", Name: "Israeli new shekel", Symbol: "₪"},
	{Code: "INR", Name: "Indian rupee", Symbol: "₹"},
	{Code: "JPY", Name: "Japanese yen", Symbol: "¥", Whole: true},
	{Code: "KES", Name: "Kenyan shilling"},
	{Code: "KRW", Name: "South Korean won", Symbol: "₩", Whole: true},
	{Code: "MAD", Name: "Moroccan dirham"},
	{Code: "MXN", Name: "Mexican peso", Symbol: "MX$"},
	{Code: "MYR", Name: "Malaysian ringgit"},
	{Code: "NGN", Name: "Nigerian naira", Symbol: "₦"},
	{Code: "NOK", Name: "Norwegian krone"},
	{Code: "NZD", Name: "New Zealand dollar", Symbol: "NZ$"},
	{Code: "PHP", Name: "Philippine peso", Symbol: "₱"},
	{Code: "PKR", Name: "Pakistani rupee"},
	{Code: "PLN", Name: "Polish złoty"},
	{Code: "RON", Name: "Romanian leu"},
	{Code: "RWF", Name: "Rwandan franc", Whole: true},
	{Code: "SAR", Name: "Saudi riyal"},
	{Code: "SEK", Name: "Swedish krona"},
	{Code: "SGD", Name: "Singapore dollar", Symbol: "S$"},
	{Code: "THB", Name: "Thai baht", Symbol: "฿"},
	{Code: "TRY", Name: "Turkish lira", Symbol: "₺"},
	{Code: "TZS", Name: "Tanzanian shilling"},
	{Code: "UGX", Name: "Ugandan shilling", Whole: true},
	{Code: "USD", Name: "US dollar", Symbol: "$"},
	{Code: "VND", Name: "Vietnamese dong", Symbol: "₫", Whole: true},
	{Code: "XAF", Name: "Central African CFA franc", Whole: true},
	{Code: "XOF", Name: "West African CFA franc", Whole: true},
	{Code: "ZAR", Name: "South African rand"},
	{Code: "ZMW", Name: "Zambian kwacha"},
}

// Currencies lists every choice, by code.
func Currencies() []Currency { return append([]Currency(nil), currencies...) }

// FindCurrency returns the currency with this code.
func FindCurrency(code string) (Currency, bool) {
	for _, currency := range currencies {
		if currency.Code == code {
			return currency, true
		}
	}
	return Currency{}, false
}

// Price renders an amount kept in hundredths, such as $1,250.00 or XOF 9,000.
func Price(hundredths int64, code string) string {
	currency, ok := FindCurrency(code)
	if !ok {
		currency = Currency{Code: code}
	}
	amount := grouped(hundredths / 100)
	if !currency.Whole || hundredths%100 != 0 {
		amount += fmt.Sprintf(".%02d", hundredths%100)
	}
	if currency.Symbol == "" {
		return strings.TrimSpace(currency.Code + " " + amount)
	}
	return currency.Symbol + amount
}

// Amount renders an amount kept in hundredths as a form field takes it.
func Amount(hundredths int64) string {
	if hundredths%100 == 0 {
		return strconv.FormatInt(hundredths/100, 10)
	}
	return fmt.Sprintf("%d.%02d", hundredths/100, hundredths%100)
}

// ParseAmount reads a typed amount, such as 19 or 1,250.50, in hundredths.
func ParseAmount(raw string) (int64, bool) {
	units, fraction, decimal := strings.Cut(strings.ReplaceAll(strings.TrimSpace(raw), ",", ""), ".")
	if units == "" || len(units) > 8 || decimal && (fraction == "" || len(fraction) > 2) {
		return 0, false
	}
	value, err := strconv.ParseUint(units+(fraction + "00")[:2], 10, 31)
	return int64(value), err == nil
}

func grouped(value int64) string {
	digits := strconv.FormatInt(value, 10)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return digits
}
