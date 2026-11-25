// Package mask provides reversible, type-aware masking without any stored
// mapping: every transform is derived from a key (password -> PBKDF2).
package mask

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	"maskvault/internal/fpe"
)

type Mode string

const (
	Keep     Mode = "keep"
	Text     Mode = "text"     // shape-preserving: digits->digits, a-z->a-z, A-Z->A-Z, punctuation kept
	Date     Mode = "date"     // shift every date by a secret number of days
	Number   Mode = "number"   // y = k*x, k a large secret integer: ratios/shares/growth stay exact
	DateKeep Mode = "datekeep" // keep year+month, rotate only the day within the month
)

// Spec describes how one column is masked.
type Spec struct {
	Mode   Mode   `json:"mode"`
	Layout string `json:"layout,omitempty"` // Go time layout for Date mode
}

// DateLayouts offered in the UI (Go reference-time layouts).
var DateLayouts = []string{"2006-01-02", "02/01/2006", "01/02/2006", "02-Jan-2006", "2006-01-02 15:04:05", "02.01.2006"}

// Engine holds the key material derived from the password.
type Engine struct{ master []byte }

const kdfIterations = 600_000

// NewEngine derives the master key. The salt is a fixed, app-specific
// constant (no files needed); use a long passphrase.
func NewEngine(password string) *Engine {
	return &Engine{master: pbkdf2([]byte(password), []byte("MaskVault/v1/fpe"), kdfIterations, 32)}
}

// Check is a short password fingerprint so a wrong password can be detected
// (FPE itself cannot tell). Store it only in the local profile.
func (e *Engine) Check() string {
	return hex.EncodeToString(e.mac("check")[:4])
}

func (e *Engine) mac(parts ...string) []byte {
	h := hmac.New(sha256.New, e.master)
	h.Write([]byte(strings.Join(parts, "\x00")))
	return h.Sum(nil)
}

// Apply masks (decrypt=false) or unmasks (decrypt=true) one cell.
func (e *Engine) Apply(s Spec, column, value string, decrypt bool) (string, error) {
	if value == "" || s.Mode == Keep || s.Mode == "" {
		return value, nil
	}
	switch s.Mode {
	case Text:
		return e.text(column, value, decrypt)
	case Date:
		return e.date(s.Layout, column, value, decrypt)
	case Number:
		return e.number(column, value, decrypt)
	case DateKeep:
		return e.dateKeep(s.Layout, column, value, decrypt)
	}
	return "", fmt.Errorf("unknown mode %q", s.Mode)
}

// ---------- Text / ID: shape-preserving ----------

var classes = []struct {
	alpha string
	tag   byte
}{{"0123456789", 'd'}, {"abcdefghijklmnopqrstuvwxyz", 'l'}, {"ABCDEFGHIJKLMNOPQRSTUVWXYZ", 'u'}}

func (e *Engine) text(column, value string, decrypt bool) (string, error) {
	runes := []rune(value)
	for _, cl := range classes {
		var pos []int
		var seq []int
		for i, r := range runes {
			if idx := strings.IndexRune(cl.alpha, r); idx >= 0 {
				pos = append(pos, i)
				seq = append(seq, idx)
			}
		}
		if len(seq) == 0 {
			continue
		}
		out, err := e.transformSeq(column, cl.tag, len(cl.alpha), seq, decrypt)
		if err != nil {
			return "", err
		}
		for k, p := range pos {
			runes[p] = rune(cl.alpha[out[k]])
		}
	}
	return string(runes), nil
}

// transformSeq uses FF1 when the sequence is long enough. FF1 forbids tiny
// domains, so shorter runs use a keyed per-position shift (reversible, but
// weaker: short fragments carry little entropy anyway).
func (e *Engine) transformSeq(column string, tag byte, radix int, seq []int, decrypt bool) ([]int, error) {
	f, err := fpe.NewFF1(e.master, radix)
	if err != nil {
		return nil, err
	}
	tweak := []byte(column + "\x00" + string(tag))
	if len(seq) >= f.MinLen() {
		if decrypt {
			return f.Decrypt(tweak, seq)
		}
		return f.Encrypt(tweak, seq)
	}
	out := make([]int, len(seq))
	for p, x := range seq {
		k := int(binary.BigEndian.Uint32(e.mac("short", column, string(tag), fmt.Sprint(len(seq)), fmt.Sprint(p))[:4])) % radix
		if decrypt {
			k = radix - k
		}
		out[p] = (x + k) % radix
	}
	return out, nil
}

// ---------- Date: secret day shift ----------

func (e *Engine) date(layout, column, value string, decrypt bool) (string, error) {
	if layout == "" {
		layout = DateLayouts[0]
	}
	t, err := time.Parse(layout, strings.TrimSpace(value))
	if err != nil {
		return "", fmt.Errorf("%q is not a date in format %s", value, layout)
	}
	days := 400 + int(binary.BigEndian.Uint32(e.mac("date", column)[:4])%3000) // 400..3399 days
	if decrypt {
		days = -days
	}
	return t.AddDate(0, 0, days).Format(layout), nil
}

// ---------- Date: keep month, rotate day ----------

func (e *Engine) dateKeep(layout, column, value string, decrypt bool) (string, error) {
	if layout == "" {
		layout = DateLayouts[0]
	}
	t, err := time.Parse(layout, strings.TrimSpace(value))
	if err != nil {
		return "", fmt.Errorf("%q is not a date in format %s", value, layout)
	}
	off := 1 + int(binary.BigEndian.Uint32(e.mac("datekeep", column)[:4])%27) // 1..27
	dim := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if decrypt {
		off = dim - off%dim
	}
	day := (t.Day()-1+off)%dim + 1
	return time.Date(t.Year(), t.Month(), day, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location()).Format(layout), nil
}

// ---------- Number: y = k*x (scale only) ----------

var numRe = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

func (e *Engine) number(column, value string, decrypt bool) (string, error) {
	v := strings.TrimSpace(value)
	if !numRe.MatchString(v) {
		return "", fmt.Errorf("%q is not a plain number (remove currency symbols / thousand separators first)", value)
	}
	m := e.mac("num", column)
	k := big.NewInt(int64(1000 + binary.BigEndian.Uint32(m[:4])%99000)) // 1000..99999

	dec := 0
	if i := strings.IndexByte(v, '.'); i >= 0 {
		dec = len(v) - i - 1
	}
	x, _ := new(big.Int).SetString(strings.Replace(v, ".", "", 1), 10)
	if decrypt {
		q, r := new(big.Int).QuoRem(x, k, new(big.Int))
		if r.Sign() != 0 {
			return "", errors.New("value was not masked with this password/column")
		}
		x = q
	} else {
		x.Mul(x, k)
	}
	return formatScaled(x, dec), nil
}

func formatScaled(x *big.Int, dec int) string {
	neg := x.Sign() < 0
	s := new(big.Int).Abs(x).String()
	if dec > 0 {
		for len(s) <= dec {
			s = "0" + s
		}
		s = s[:len(s)-dec] + "." + s[len(s)-dec:]
	}
	if neg {
		s = "-" + s
	}
	return s
}

// pbkdf2 is PBKDF2-HMAC-SHA256 (RFC 8018).
func pbkdf2(password, salt []byte, iter, keyLen int) []byte {
	prf := hmac.New(sha256.New, password)
	hLen := prf.Size()
	blocks := (keyLen + hLen - 1) / hLen
	dk := make([]byte, 0, blocks*hLen)
	u := make([]byte, hLen)
	for b := 1; b <= blocks; b++ {
		prf.Reset()
		prf.Write(salt)
		prf.Write([]byte{byte(b >> 24), byte(b >> 16), byte(b >> 8), byte(b)})
		dk = prf.Sum(dk)
		t := dk[len(dk)-hLen:]
		copy(u, t)
		for i := 2; i <= iter; i++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(u[:0])
			for j := range t {
				t[j] ^= u[j]
			}
		}
	}
	return dk[:keyLen]
}

// Suggest guesses a sensible mode for a column from its contents.
func Suggest(cells []string) Spec {
	nonEmpty, nums := 0, 0
	layoutHits := make([]int, len(DateLayouts))
	for _, c := range cells {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		nonEmpty++
		if numRe.MatchString(c) {
			nums++
		}
		for i, l := range DateLayouts {
			if _, err := time.Parse(l, c); err == nil {
				layoutHits[i]++
			}
		}
	}
	if nonEmpty == 0 {
		return Spec{Mode: Text}
	}
	for i, h := range layoutHits {
		if h == nonEmpty {
			return Spec{Mode: DateKeep, Layout: DateLayouts[i]}
		}
	}
	// IDs with leading zeros are not numbers worth scaling; keep numbers only if all parse
	if nums == nonEmpty {
		return Spec{Mode: Number}
	}
	return Spec{Mode: Text}
}
