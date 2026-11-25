package fpe

import (
	"encoding/hex"
	"reflect"
	"testing"
)

func digits(s string, alpha string) []int {
	out := make([]int, len(s))
	for i, c := range s {
		for j, a := range alpha {
			if a == c {
				out[i] = j
			}
		}
	}
	return out
}

func TestNISTVectors(t *testing.T) {
	const d10, d36 = "0123456789", "0123456789abcdefghijklmnopqrstuvwxyz"
	k128, _ := hex.DecodeString("2B7E151628AED2A6ABF7158809CF4F3C")
	k256, _ := hex.DecodeString("2B7E151628AED2A6ABF7158809CF4F3CEF4359D8D580AA4F7F036D6F04FC6A94")
	cases := []struct {
		key   []byte
		radix int
		alpha string
		tweak string
		pt    string
		ct    string
	}{
		{k128, 10, d10, "", "0123456789", "2433477484"},
		{k128, 10, d10, "39383736353433323130", "0123456789", "6124200773"},
		{k128, 36, d36, "3737373770717273373737", "0123456789abcdefghi", "a9tv40mll9kdu509eum"},
		{k256, 10, d10, "", "0123456789", "6657667009"},
	}
	for i, c := range cases {
		f, _ := NewFF1(c.key, c.radix)
		tw, _ := hex.DecodeString(c.tweak)
		got, err := f.Encrypt(tw, digits(c.pt, c.alpha))
		if err != nil {
			t.Fatal(err)
		}
		if want := digits(c.ct, c.alpha); !reflect.DeepEqual(got, want) {
			t.Fatalf("case %d: got %v want %v", i, got, want)
		}
		back, _ := f.Decrypt(tw, got)
		if !reflect.DeepEqual(back, digits(c.pt, c.alpha)) {
			t.Fatalf("case %d: decrypt mismatch", i)
		}
	}
}
