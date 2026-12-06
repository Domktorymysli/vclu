package scene

import "strconv"

// Region is a place on the scene a viewer can tap or drag, with the name a screen reader says.
// Its ID is the node's: "n" for the scene, then "/i" for the i-th child (counting every child,
// drawn or not), the same inside a symbol a use places. Clients seed behaviours with the same IDs.
type Region struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // "tap" or "drag"
	Label  string `json:"label"`
	Action string `json:"action,omitempty"`
	Layer  string `json:"layer,omitempty"`
	Arg    any    `json:"arg,omitempty"`
	Bind   string `json:"bind,omitempty"` // a drag's variable
}

// Regions lists the active regions of a scene in drawing order, so the last one containing a
// point is the one a tap goes to. A node hidden by show, or inside a group whose opacity is 0
// (a ring pulse that is off included), has none. Opacity is taken without tweens, as at the
// first frame.
func Regions(sc map[string]any, c *Ctx) []Region {
	w := walker{c: c}
	w.symbols, _ = sc["symbols"].(map[string]any)
	nodes, _ := sc["nodes"].([]any)
	w.children(nodes, "n")
	return w.out
}

type walker struct {
	c       *Ctx
	symbols map[string]any
	out     []Region
}

func (w *walker) children(list []any, id string) {
	for i, n := range list {
		w.node(n, id+"/"+strconv.Itoa(i))
	}
}

func (w *walker) node(v any, id string) {
	n, ok := v.(map[string]any)
	if !ok {
		return
	}
	if s, ok := n["show"]; ok && !Truthy(w.c.Resolve(s)) {
		return
	}
	switch n["kind"] {
	case "group":
		op := w.opacity(n)
		for _, b := range behaviours(n) {
			switch b["type"] {
			case "school", "emit":
				return // regions are not allowed in them
			case "pulse":
				on := b["when"] == nil || Truthy(w.c.Resolve(b["when"]))
				ring := b["mode"] == "ring"
				if !on && ring {
					op = 0
				}
				if o, ok := b["opacity"].([]any); ok && len(o) == 2 {
					phase, _ := number(b["phase"])
					k := 0.0
					if on {
						k = Pulse(phase, ring)
					}
					o0, _ := number(o[0])
					o1, _ := number(o[1])
					op *= o0 + (o1-o0)*k
				}
			}
		}
		if op <= .001 {
			return
		}
		w.add(n, id)
		ch, _ := n["children"].([]any)
		w.children(ch, id)
	case "use":
		name, _ := n["symbol"].(string)
		sym, _ := w.symbols[name].(map[string]any)
		nodes, _ := sym["nodes"].([]any)
		params := map[string]any{}
		if ps, ok := n["params"].(map[string]any); ok {
			for k, p := range ps {
				params[k] = w.c.Resolve(p)
			}
		}
		prev := w.c.Params
		w.c.Params = params
		w.children(nodes, id)
		w.c.Params = prev
	case "rect", "ellipse", "path":
		if w.opacity(n) <= .001 {
			return
		}
		w.add(n, id)
	}
}

func (w *walker) opacity(n map[string]any) float64 {
	if v, ok := number(w.c.Resolve(n["opacity"])); ok {
		return v
	}
	return 1
}

func (w *walker) add(n map[string]any, id string) {
	if t, ok := n["tap"].(map[string]any); ok {
		r := Region{ID: id, Kind: "tap", Label: w.c.Text(w.c.Resolve(t["label"]))}
		r.Action, _ = t["action"].(string)
		r.Layer, _ = t["layer"].(string)
		if a, ok := t["arg"]; ok {
			r.Arg = w.c.Resolve(a)
		}
		w.out = append(w.out, r)
	}
	if d, ok := n["drag"].(map[string]any); ok {
		r := Region{ID: id, Kind: "drag", Label: w.c.Text(w.c.Resolve(d["label"]))}
		r.Action, _ = d["action"].(string)
		bind, _ := d["bind"].(string)
		r.Bind = w.c.Var(bind)
		w.out = append(w.out, r)
	}
}

// behaviours is a group's behave: one object or a list of them.
func behaviours(n map[string]any) []map[string]any {
	switch b := n["behave"].(type) {
	case map[string]any:
		return []map[string]any{b}
	case []any:
		out := make([]map[string]any, 0, len(b))
		for _, x := range b {
			if m, ok := x.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}
