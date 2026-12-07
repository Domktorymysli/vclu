package scene

import (
	"math"
	"strconv"
	"strings"
)

// Ctx is what a client resolves a scene's values in: the widget's variables from /values, the
// parameters of the symbol being drawn, the viewer's language and theme, the scene's translations.
type Ctx struct {
	Values map[string]any
	Params map[string]any
	Lang   string
	I18n   map[string]map[string]string
	Theme  map[string]string
}

// Tr translates a string of the scene into the viewer's language; Polish is the source.
func (c *Ctx) Tr(s string) string {
	if c.Lang == "pl" || c.Lang == "" {
		return s
	}
	if t, ok := c.I18n[c.Lang][s]; ok {
		return t
	}
	return s
}

// Resolve gives a property's value: a theme token becomes its colour, {"p": name} the symbol's
// parameter, a binding its result. Anything else (a number, a gradient) is the value itself.
// Tweening is the renderer's: Resolve gives the target.
func (c *Ctx) Resolve(v any) any {
	switch x := v.(type) {
	case string:
		return Token(x, c.Theme)
	case map[string]any:
		if p, ok := x["p"].(string); ok {
			return c.Resolve(c.Params[p])
		}
		if _, ok := x["bind"].(string); ok {
			r := c.Eval(x)
			if s, ok := r.(string); ok {
				return Token(s, c.Theme)
			}
			return r
		}
	}
	return v
}

// Var is the variable a binding names: "$name" is the symbol parameter holding the name.
func (c *Ctx) Var(name string) string {
	if strings.HasPrefix(name, "$") {
		s, _ := c.Params[name[1:]].(string)
		return s
	}
	return name
}

// Eval gives a binding's result, nil when it has none (the property keeps its default):
//   - map: the entry for the value (booleans "true"/"false", numbers in their shortest form,
//     strings as they are), else the "else" entry;
//   - range with to: the value's place in range carried over to to (clamped, default to [0, 1]);
//   - range with colors: the colour at that place on the scale, as #rrggbbaa;
//   - format: the value written by Format, the format translated first;
//   - nothing more: the value itself.
//
// abs takes the absolute value of a number first.
func (c *Ctx) Eval(b map[string]any) any {
	name, _ := b["bind"].(string)
	raw := c.Values[c.Var(name)]
	if abs, _ := b["abs"].(bool); abs {
		if n, ok := number(raw); ok {
			raw = math.Abs(n)
		}
	}
	if m, ok := b["map"].(map[string]any); ok {
		if k, ok := mapKey(raw); ok {
			if r, ok := m[k]; ok {
				return r
			}
		}
		return m["else"]
	}
	if rg, ok := b["range"].([]any); ok && len(rg) == 2 {
		v, ok := number(raw)
		a0, ok0 := number(rg[0])
		a1, ok1 := number(rg[1])
		if !ok || !ok0 || !ok1 || a0 == a1 {
			return nil
		}
		k := math.Max(0, math.Min(1, (v-a0)/(a1-a0)))
		if cols, ok := b["colors"].([]any); ok && len(cols) > 0 {
			scale := make([]RGBA, 0, len(cols))
			for _, col := range cols {
				s, _ := col.(string)
				rgba, ok := ParseColor(Token(s, c.Theme))
				if !ok {
					return nil
				}
				scale = append(scale, rgba)
			}
			return Scale(scale, k).String()
		}
		t0, t1 := 0.0, 1.0
		if to, ok := b["to"].([]any); ok && len(to) == 2 {
			t0, _ = number(to[0])
			t1, _ = number(to[1])
		}
		return t0 + float64((t1-t0)*k) // rounded before the sum, as in motion.go
	}
	if f, ok := b["format"].(string); ok {
		return Format(c.Tr(f), raw, c.Lang)
	}
	return raw
}

func mapKey(v any) (string, bool) {
	switch x := v.(type) {
	case bool:
		return strconv.FormatBool(x), true
	case string:
		return x, true
	}
	if n, ok := number(v); ok {
		return strconv.FormatFloat(n, 'f', -1, 64), true
	}
	return "", false
}

// Truthy is whether a value shows a node or runs a pulse: a number above 0.5, true, a non-empty
// string other than "false".
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != "" && x != "false"
	}
	if n, ok := number(v); ok {
		return n > .5
	}
	return true
}

// Text is a resolved value as the text a viewer reads: a string translated, a number in its
// shortest form.
func (c *Ctx) Text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return c.Tr(x)
	case bool:
		return strconv.FormatBool(x)
	}
	if n, ok := number(v); ok {
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	return ""
}
