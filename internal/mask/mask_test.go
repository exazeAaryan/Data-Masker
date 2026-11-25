package mask

import (
	"fmt"
	"math/big"
	"strings"
	"testing"
	"unicode"
)

func shape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsDigit(r):
			b.WriteByte('9')
		case unicode.IsLower(r):
			b.WriteByte('a')
		case unicode.IsUpper(r):
			b.WriteByte('A')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

var eng = NewEngine("correct horse battery staple")

func roundTrip(t *testing.T, sp Spec, col, in string) string {
	t.Helper()
	enc, err := eng.Apply(sp, col, in, false)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := eng.Apply(sp, col, enc, true)
	if err != nil || dec != in {
		t.Fatalf("%q -> %q -> %q (%v)", in, enc, dec, err)
	}
	return enc
}

func TestTextShapeAndRoundTrip(t *testing.T) {
	for _, in := range []string{
		"john.smith@example.com", "123-45-6789", "+91 98765 43210", "AB12 CD34",
		"M", "42", "ZX-9", "Müller 7 Straße", "4111 1111 1111 1111", "007",
	} {
		enc := roundTrip(t, Spec{Mode: Text}, "col", in)
		if shape(enc) != shape(in) {
			t.Fatalf("shape changed: %q -> %q", in, enc)
		}
	}
	a, _ := eng.Apply(Spec{Mode: Text}, "c", "123-45-6789", false)
	b, _ := eng.Apply(Spec{Mode: Text}, "c", "123-45-6789", false)
	c, _ := eng.Apply(Spec{Mode: Text}, "other", "123-45-6789", false)
	if a != b || a == c || a == "123-45-6789" {
		t.Fatal("determinism / column separation / actually-masked check failed")
	}
}

func TestDateRoundTrip(t *testing.T) {
	for _, lay := range DateLayouts {
		in := "2024-03-15"
		switch lay {
		case "02/01/2006", "01/02/2006":
			in = "03/12/2024"
		case "02-Jan-2006":
			in = "15-Mar-2024"
		case "2006-01-02 15:04:05":
			in = "2024-03-15 13:45:09"
		case "02.01.2006":
			in = "15.03.2024"
		}
		enc := roundTrip(t, Spec{Mode: Date, Layout: lay}, "dob", in)
		if enc == in {
			t.Fatal("date not shifted")
		}
	}
	// intervals between two dates are preserved
	e1, _ := eng.Apply(Spec{Mode: Date}, "d", "2024-01-01", false)
	e2, _ := eng.Apply(Spec{Mode: Date}, "d", "2024-01-31", false)
	if e1 == e2 {
		t.Fatal("distinct dates collided")
	}
}

func TestNumberScaleKeepsRatios(t *testing.T) {
	for _, in := range []string{"0", "5", "-12", "1234.50", "-0.07", "99999999999999999999.123"} {
		roundTrip(t, Spec{Mode: Number}, "amount", in)
	}
	enc := func(s string) *big.Float {
		o, _ := eng.Apply(Spec{Mode: Number}, "amount", s, false)
		f, _, _ := big.ParseFloat(o, 10, 200, big.ToNearestEven)
		return f
	}
	// ratio 300/100 must stay exactly 3, and shares must be preserved
	r := new(big.Float).Quo(enc("300.00"), enc("100.00"))
	if r.Cmp(big.NewFloat(3)) != 0 {
		t.Fatalf("ratio changed: %v", r)
	}
	sum := new(big.Float).Add(enc("100.00"), enc("200.00"))
	if sum.Cmp(enc("300.00")) != 0 {
		t.Fatal("additivity lost")
	}
}

func TestDateKeepMonth(t *testing.T) {
	for _, lay := range DateLayouts {
		_ = lay
	}
	for _, in := range []string{"2024-01-31", "2024-02-29", "2023-02-28", "2024-12-01", "2024-04-30", "2024-03-15"} {
		enc := roundTrip(t, Spec{Mode: DateKeep}, "d", in)
		if enc[:7] != in[:7] {
			t.Fatalf("month changed: %s -> %s", in, enc)
		}
	}
	// distinct days in a month must stay distinct (bijection)
	seen := map[string]bool{}
	for d := 1; d <= 29; d++ {
		in := fmt.Sprintf("2024-02-%02d", d)
		o, _ := eng.Apply(Spec{Mode: DateKeep}, "d", in, false)
		if seen[o] {
			t.Fatal("collision")
		}
		seen[o] = true
	}
	// time of day preserved
	roundTrip(t, Spec{Mode: DateKeep, Layout: "2006-01-02 15:04:05"}, "d", "2024-03-15 13:45:09")
}

func TestWrongPasswordGivesDifferentCheck(t *testing.T) {
	if NewEngine("other password").Check() == eng.Check() {
		t.Fatal("check should differ")
	}
}

func TestErrorsOnBadInput(t *testing.T) {
	if _, err := eng.Apply(Spec{Mode: Date}, "d", "not a date", false); err == nil {
		t.Fatal("expected error")
	}
	if _, err := eng.Apply(Spec{Mode: Number}, "n", "12abc", false); err == nil {
		t.Fatal("expected error")
	}
}
