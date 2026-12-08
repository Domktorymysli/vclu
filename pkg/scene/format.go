package scene

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// Directives of a format: %d, %.Nf (N 0..6), %s and %%. Anything else is literal text.
var directive = regexp.MustCompile(`%(?:\.([0-6]))?([dfs%])`)

// NoValue is what a number directive gives for a value that is not a number.
const NoValue = "–"

// Format writes v into f in the viewer's language: Polish has a decimal comma, other languages a
// point. Numbers are rounded half away from zero on their exact binary value, as JavaScript's
// toFixed does, and a negative number that rounds to zero is written without its sign.
func Format(f string, v any, lang string) string {
	var b strings.Builder
	last := 0
	for _, m := range directive.FindAllStringSubmatchIndex(f, -1) {
		b.WriteString(f[last:m[0]])
		last = m[1]
		verb := f[m[4]:m[5]]
		prec := -1
		if m[2] >= 0 {
			prec, _ = strconv.Atoi(f[m[2]:m[3]])
		}
		switch {
		case verb == "%":
			b.WriteByte('%')
		case verb == "s":
			if s, ok := v.(string); ok {
				b.WriteString(s)
			} else {
				b.WriteString(NoValue)
			}
		case verb == "f" && prec < 0:
			b.WriteString(f[m[0]:m[1]]) // a bare %f is no directive
		default:
			n, ok := number(v)
			if !ok {
				b.WriteString(NoValue)
				break
			}
			if verb == "d" {
				prec = 0
			}
			s := Fixed(n, prec)
			if lang == "pl" {
				s = strings.Replace(s, ".", ",", 1)
			}
			b.WriteString(s)
		}
	}
	b.WriteString(f[last:])
	return b.String()
}

// Fixed writes x with prec decimals, rounded half away from zero on its exact binary value.
func Fixed(x float64, prec int) string {
	neg := x < 0
	if neg {
		x = -x
	}
	scaled := new(big.Float).SetPrec(256).SetFloat64(x)
	scaled.Mul(scaled, new(big.Float).SetPrec(256).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(prec)), nil)))
	scaled.Add(scaled, new(big.Float).SetPrec(256).SetFloat64(0.5))
	n, _ := scaled.Int(nil)
	s := n.String()
	if prec > 0 {
		if len(s) <= prec {
			s = strings.Repeat("0", prec-len(s)+1) + s
		}
		s = s[:len(s)-prec] + "." + s[len(s)-prec:]
	}
	if neg && strings.Trim(s, "0.") != "" {
		s = "-" + s
	}
	return s
}

// number is v as a finite number: JSON numbers and Go's numeric types. Booleans and strings are
// not numbers.
func number(v any) (float64, bool) {
	var n float64
	switch x := v.(type) {
	case float64:
		n = x
	case float32:
		n = float64(x)
	case int:
		n = float64(x)
	case int64:
		n = float64(x)
	default:
		return 0, false
	}
	return n, !math.IsNaN(n) && !math.IsInf(n, 0)
}
