package services

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

// Seluruh perhitungan memakai big.Rat (pecahan eksak) agar pembulatan kemasan
// tidak terganggu kesalahan floating point.

var decRe = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

// ParseDec menerima "12,5" atau "12.5" (koma/titik sebagai desimal; pemisah ribuan tidak didukung).
func ParseDec(s string) (*big.Rat, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", ".")
	if !decRe.MatchString(s) {
		return nil, fmt.Errorf("angka tidak valid: %q", s)
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, fmt.Errorf("angka tidak valid: %q", s)
	}
	return r, nil
}

// R mem-parsing angka dari database (DECIMAL dibaca sebagai string); kosong/rusak = 0.
func R(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(strings.TrimSpace(s))
	if !ok {
		return new(big.Rat)
	}
	return r
}

func rz() *big.Rat               { return new(big.Rat) }
func add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func ri(n int64) *big.Rat        { return new(big.Rat).SetInt64(n) }
func maxR(a, b *big.Rat) *big.Rat {
	if a.Cmp(b) >= 0 {
		return a
	}
	return b
}
func minR(a, b *big.Rat) *big.Rat {
	if a.Cmp(b) <= 0 {
		return a
	}
	return b
}
func orZero(r *big.Rat) *big.Rat {
	if r == nil {
		return rz()
	}
	return r
}

// Fmt memformat dengan p angka desimal (pembulatan setengah menjauhi nol).
func Fmt(r *big.Rat, p int) string { return r.FloatString(p) }

// Round membulatkan ke p desimal (sesuai kolom DECIMAL yang akan menyimpannya).
func Round(r *big.Rat, p int) *big.Rat { return R(r.FloatString(p)) }

// CeilInt membulatkan ke atas ke bilangan bulat (untuk r >= 0).
func CeilInt(r *big.Rat) int64 {
	q, m := new(big.Int), new(big.Int)
	q.DivMod(r.Num(), r.Denom(), m)
	if m.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	return q.Int64()
}

// SumStr menjumlahkan angka desimal (string) dan memformatnya dengan p desimal.
func SumStr(vals []string, p int) string {
	t := rz()
	for _, v := range vals {
		t = add(t, R(v))
	}
	return Fmt(t, p)
}
