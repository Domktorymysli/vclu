package scene

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Themes are the app's colours a scene names as tokens ($accent, $text/80, ...). Every client
// maps the same names; their values follow the client's light and dark theme.
var Themes = map[string]map[string]string{
	"dark": {
		"bg": "#141A21", "surface": "#1B2430", "surface2": "#1E2833", "raised": "#26313D", "border": "#2A3441",
		"dim": "#2A3441", "text": "#E6EDF3", "text2": "#9DA7B3", "accent": "#27C2A8", "onAccent": "#10161C",
		"warn": "#FF7A45", "danger": "#F2545B", "ok": "#2FAE5F",
	},
	"light": {
		"bg": "#F2F5F8", "surface": "#FFFFFF", "surface2": "#EEF2F5", "raised": "#E4E9EE", "border": "#D4DAE0",
		"dim": "#C9D0D6", "text": "#141A21", "text2": "#6B7785", "accent": "#1FA88E", "onAccent": "#FFFFFF",
		"warn": "#E8692F", "danger": "#D93F46", "ok": "#2A9D57",
	},
}

// RGBA is a colour: red, green and blue 0..255, alpha 0..1.
type RGBA [4]float64

// Token maps a theme token to its colour: "$name" or "$name/AA" (AA the alpha in hex). Anything
// else, an unknown token included, comes back unchanged.
func Token(s string, theme map[string]string) string {
	if !strings.HasPrefix(s, "$") {
		return s
	}
	name, alpha, _ := strings.Cut(s[1:], "/")
	base, ok := theme[name]
	if !ok {
		return s
	}
	return base + alpha
}

// ParseColor reads #rgb, #rgba, #rrggbb and #rrggbbaa.
func ParseColor(s string) (RGBA, bool) {
	if !strings.HasPrefix(s, "#") {
		return RGBA{}, false
	}
	h := s[1:]
	if len(h) == 3 || len(h) == 4 {
		var b strings.Builder
		for _, c := range h {
			b.WriteRune(c)
			b.WriteRune(c)
		}
		h = b.String()
	}
	if len(h) != 6 && len(h) != 8 {
		return RGBA{}, false
	}
	n, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return RGBA{}, false
	}
	if len(h) == 6 {
		return RGBA{float64(n >> 16 & 255), float64(n >> 8 & 255), float64(n & 255), 1}, true
	}
	return RGBA{float64(n >> 24 & 255), float64(n >> 16 & 255), float64(n >> 8 & 255), float64(n&255) / 255}, true
}

// Mix goes from a to b by k (0..1), every channel alike, alpha included.
func Mix(a, b RGBA, k float64) RGBA {
	var c RGBA
	for i := range c {
		c[i] = a[i] + float64((b[i]-a[i])*k) // rounded before the sum, as in motion.go
	}
	return c
}

// Scale is the colour at k (0..1) on a scale of evenly spaced colours.
func Scale(cols []RGBA, k float64) RGBA {
	if len(cols) == 1 {
		return cols[0]
	}
	s := k * float64(len(cols)-1)
	i := min(int(math.Floor(s)), len(cols)-2)
	return Mix(cols[i], cols[i+1], s-float64(i))
}

// Fog mixes c towards the fog colour by k, keeping c's alpha: the depth of a node at z gives
// k = Depth(z).
func Fog(c, fog RGBA, k float64) RGBA {
	m := Mix(c, fog, k)
	m[3] = c[3]
	return m
}

// String writes c as #rrggbbaa, channels rounded.
func (c RGBA) String() string {
	r := func(v float64) int { return int(math.Floor(math.Max(0, math.Min(255, v)) + .5)) }
	return fmt.Sprintf("#%02x%02x%02x%02x", r(c[0]), r(c[1]), r(c[2]), r(c[3]*255))
}
