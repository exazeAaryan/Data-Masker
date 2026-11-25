// Package fpe implements NIST SP 800-38G FF1 format-preserving encryption.
package fpe

import (
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"math/big"
)

type FF1 struct {
	block cipher.Block
	radix int
}

func NewFF1(key []byte, radix int) (*FF1, error) {
	if radix < 2 || radix > 65535 {
		return nil, errors.New("fpe: bad radix")
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return &FF1{block: b, radix: radix}, nil
}

// MinLen is the shortest input FF1 allows for this radix (radix^n >= 1,000,000).
func (f *FF1) MinLen() int {
	n, p := 2, big.NewInt(int64(f.radix*f.radix))
	for p.Cmp(big.NewInt(1_000_000)) < 0 {
		n++
		p.Mul(p, big.NewInt(int64(f.radix)))
	}
	return n
}

func (f *FF1) Encrypt(tweak []byte, x []int) ([]int, error) { return f.run(tweak, x, false) }
func (f *FF1) Decrypt(tweak []byte, x []int) ([]int, error) { return f.run(tweak, x, true) }

func (f *FF1) run(tweak []byte, x []int, decrypt bool) ([]int, error) {
	n := len(x)
	if n < f.MinLen() {
		return nil, errors.New("fpe: input too short")
	}
	for _, d := range x {
		if d < 0 || d >= f.radix {
			return nil, errors.New("fpe: numeral out of range")
		}
	}
	u := n / 2
	v := n - u
	R := big.NewInt(int64(f.radix))
	pv := new(big.Int).Exp(R, big.NewInt(int64(v)), nil)
	b := (new(big.Int).Sub(pv, big.NewInt(1)).BitLen() + 7) / 8
	d := 4*((b+3)/4) + 4
	t := len(tweak)

	P := []byte{1, 2, 1, byte(f.radix >> 16), byte(f.radix >> 8), byte(f.radix), 10, byte(u),
		byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n),
		byte(t >> 24), byte(t >> 16), byte(t >> 8), byte(t)}
	pad := (16 - (t+b+1)%16) % 16

	A, B := append([]int(nil), x[:u]...), append([]int(nil), x[u:]...)
	round := func(i int, src []int, dst []int, m int) []int {
		Q := make([]byte, 0, t+pad+1+b)
		Q = append(Q, tweak...)
		Q = append(Q, make([]byte, pad)...)
		Q = append(Q, byte(i))
		Q = append(Q, num(src, f.radix).FillBytes(make([]byte, b))...)
		y := f.y(P, Q, d)
		mod := new(big.Int).Exp(R, big.NewInt(int64(m)), nil)
		c := num(dst, f.radix)
		if decrypt {
			c.Sub(c, y)
		} else {
			c.Add(c, y)
		}
		c.Mod(c, mod)
		return str(c, f.radix, m)
	}
	if !decrypt {
		for i := 0; i < 10; i++ {
			m := u
			if i%2 == 1 {
				m = v
			}
			C := round(i, B, A, m)
			A, B = B, C
		}
	} else {
		for i := 9; i >= 0; i-- {
			m := u
			if i%2 == 1 {
				m = v
			}
			C := round(i, A, B, m)
			B, A = A, C
		}
	}
	return append(A, B...), nil
}

func (f *FF1) y(P, Q []byte, d int) *big.Int {
	data := append(append([]byte{}, P...), Q...)
	r := make([]byte, 16)
	for i := 0; i < len(data); i += 16 {
		for j := 0; j < 16; j++ {
			r[j] ^= data[i+j]
		}
		f.block.Encrypt(r, r)
	}
	s := append([]byte{}, r...)
	for j := 1; len(s) < d; j++ {
		blk := append([]byte{}, r...)
		blk[12] ^= byte(j >> 24)
		blk[13] ^= byte(j >> 16)
		blk[14] ^= byte(j >> 8)
		blk[15] ^= byte(j)
		f.block.Encrypt(blk, blk)
		s = append(s, blk...)
	}
	return new(big.Int).SetBytes(s[:d])
}

func num(x []int, radix int) *big.Int {
	r, n := big.NewInt(int64(radix)), new(big.Int)
	for _, d := range x {
		n.Mul(n, r)
		n.Add(n, big.NewInt(int64(d)))
	}
	return n
}

func str(c *big.Int, radix, m int) []int {
	out := make([]int, m)
	r, c2, mod := big.NewInt(int64(radix)), new(big.Int).Set(c), new(big.Int)
	for i := m - 1; i >= 0; i-- {
		c2.DivMod(c2, r, mod)
		out[i] = int(mod.Int64())
	}
	return out
}
