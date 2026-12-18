package agent

import (
	"math/big"
	"strings"
)

// Sums are never computed with float. Values are parsed into big.Rat and
// printed with two decimals.

// parseDecimal reads "148.80", "148,80", "1.284,30" and "1284.30 EUR".
func parseDecimal(s string) (*big.Rat, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, false
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r == '.', r == ',', r == '-':
			b.WriteRune(r)
		case r == '+', r == ' ', r == '\u00a0', r == '\'', r == '€', r == '$', r == '%':
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			// Währungskürzel wie EUR oder CHF am Rand
		default:
			return nil, false
		}
	}
	t := b.String()
	if t == "" || t == "-" {
		return nil, false
	}
	hasDot, hasComma := strings.Contains(t, "."), strings.Contains(t, ",")
	switch {
	case hasDot && hasComma:
		if strings.LastIndex(t, ",") > strings.LastIndex(t, ".") {
			t = strings.ReplaceAll(t, ".", "")
			t = strings.Replace(t, ",", ".", 1)
		} else {
			t = strings.ReplaceAll(t, ",", "")
		}
	case hasComma:
		if strings.Count(t, ",") > 1 {
			return nil, false
		}
		t = strings.Replace(t, ",", ".", 1)
	case strings.Count(t, ".") > 1:
		return nil, false
	}
	if strings.LastIndex(t, "-") > 0 {
		return nil, false
	}
	r, ok := new(big.Rat).SetString(t)
	return r, ok
}

// decimalString prints machine-readable with two decimals: 1284.30.
func decimalString(r *big.Rat) string { return r.FloatString(2) }

// decimalDE prints for people: 1.284,30.
func decimalDE(r *big.Rat) string {
	s := r.FloatString(2)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	out := b.String() + "," + frac
	if neg {
		out = "-" + out
	}
	return out
}
