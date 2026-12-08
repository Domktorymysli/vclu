package scene

import (
	"fmt"
	"math"
	"strconv"
)

// Path is SVG path data (SVG 1.1, "path data"), its curves flattened into polygons: what a
// client fills and hit-tests. Every subpath counts as closed for filling, the fill rule is nonzero.
type Path struct {
	subpaths [][][2]float64
}

// Curves are flattened into this many lines, arcs into one line per this many radians: enough
// for the bounds to be within 0.05 of the exact curve at the sizes of a scene.
const (
	curveSteps = 64
	arcStep    = math.Pi / 64
)

// ParsePath reads path data: the commands M L H V C S Q T A Z in both cases, numbers as SVG
// writes them (1-2, .5.5, 1e-3), arc flags without spaces (a1 1 0 01 2 2), repeated arguments
// meaning a repeated command (after M, a line).
func ParsePath(d string) (*Path, error) {
	s := pathScanner{d: d}
	p := &Path{}
	var cur, start, ctrl [2]float64
	var sub [][2]float64
	var prev byte
	flush := func() {
		if len(sub) > 1 {
			p.subpaths = append(p.subpaths, sub)
		}
		sub = nil
	}
	lineTo := func(q [2]float64) {
		if sub == nil {
			sub = [][2]float64{cur}
		}
		sub = append(sub, q)
		cur = q
	}
	var cmd byte
	for {
		s.space()
		if s.done() {
			break
		}
		if c := s.d[s.i]; isCommand(c) {
			if cmd == 0 && c|0x20 != 'm' {
				return nil, s.fail("a path starts with M")
			}
			cmd = c
			s.i++
		} else if cmd == 0 {
			return nil, s.fail("a path starts with M")
		} else if cmd == 'Z' || cmd == 'z' {
			return nil, s.fail("numbers after Z")
		}
		rel := cmd >= 'a'
		var base [2]float64
		if rel {
			base = cur
		}
		switch cmd | 0x20 {
		case 'm':
			x, y, err := s.pair()
			if err != nil {
				return nil, err
			}
			flush()
			cur = [2]float64{base[0] + x, base[1] + y}
			start = cur
			sub = [][2]float64{cur}
			if rel {
				cmd = 'l'
			} else {
				cmd = 'L'
			}
		case 'l':
			x, y, err := s.pair()
			if err != nil {
				return nil, err
			}
			lineTo([2]float64{base[0] + x, base[1] + y})
		case 'h':
			x, err := s.number()
			if err != nil {
				return nil, err
			}
			lineTo([2]float64{base[0] + x, cur[1]})
		case 'v':
			y, err := s.number()
			if err != nil {
				return nil, err
			}
			lineTo([2]float64{cur[0], base[1] + y})
		case 'c', 's':
			var c1 [2]float64
			if cmd|0x20 == 'c' {
				x, y, err := s.pair()
				if err != nil {
					return nil, err
				}
				c1 = [2]float64{base[0] + x, base[1] + y}
			} else if prev|0x20 == 'c' || prev|0x20 == 's' {
				c1 = [2]float64{2*cur[0] - ctrl[0], 2*cur[1] - ctrl[1]}
			} else {
				c1 = cur
			}
			x2, y2, err := s.pair()
			if err != nil {
				return nil, err
			}
			x, y, err := s.pair()
			if err != nil {
				return nil, err
			}
			c2, end := [2]float64{base[0] + x2, base[1] + y2}, [2]float64{base[0] + x, base[1] + y}
			p0 := cur
			for i := 1; i <= curveSteps; i++ {
				t := float64(i) / curveSteps
				u := 1 - t
				lineTo([2]float64{
					u*u*u*p0[0] + 3*u*u*t*c1[0] + 3*u*t*t*c2[0] + t*t*t*end[0],
					u*u*u*p0[1] + 3*u*u*t*c1[1] + 3*u*t*t*c2[1] + t*t*t*end[1],
				})
			}
			ctrl = c2
		case 'q', 't':
			var c1 [2]float64
			if cmd|0x20 == 'q' {
				x, y, err := s.pair()
				if err != nil {
					return nil, err
				}
				c1 = [2]float64{base[0] + x, base[1] + y}
			} else if prev|0x20 == 'q' || prev|0x20 == 't' {
				c1 = [2]float64{2*cur[0] - ctrl[0], 2*cur[1] - ctrl[1]}
			} else {
				c1 = cur
			}
			x, y, err := s.pair()
			if err != nil {
				return nil, err
			}
			end := [2]float64{base[0] + x, base[1] + y}
			p0 := cur
			for i := 1; i <= curveSteps; i++ {
				t := float64(i) / curveSteps
				u := 1 - t
				lineTo([2]float64{u*u*p0[0] + 2*u*t*c1[0] + t*t*end[0], u*u*p0[1] + 2*u*t*c1[1] + t*t*end[1]})
			}
			ctrl = c1
		case 'a':
			rx, err := s.number()
			if err != nil {
				return nil, err
			}
			ry, err := s.number()
			if err != nil {
				return nil, err
			}
			rot, err := s.number()
			if err != nil {
				return nil, err
			}
			large, err := s.flag()
			if err != nil {
				return nil, err
			}
			sweep, err := s.flag()
			if err != nil {
				return nil, err
			}
			x, y, err := s.pair()
			if err != nil {
				return nil, err
			}
			for _, q := range arcPoints(cur, [2]float64{base[0] + x, base[1] + y}, rx, ry, rot, large, sweep) {
				lineTo(q)
			}
		case 'z':
			if sub != nil {
				lineTo(start)
			}
			flush()
			cur = start
		}
		prev = cmd
	}
	flush()
	return p, nil
}

// arcPoints flattens an elliptical arc as SVG 1.1 implementation notes F.6.5 and F.6.6 say:
// radii of zero make a line, radii too small for the endpoints are scaled up.
func arcPoints(p0, p1 [2]float64, rx, ry, rotDeg float64, large, sweep bool) [][2]float64 {
	if p0 == p1 {
		return nil
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 {
		return [][2]float64{p1}
	}
	phi := rotDeg * math.Pi / 180
	cos, sin := math.Cos(phi), math.Sin(phi)
	dx, dy := (p0[0]-p1[0])/2, (p0[1]-p1[1])/2
	x1, y1 := cos*dx+sin*dy, -sin*dx+cos*dy
	if l := x1*x1/(rx*rx) + y1*y1/(ry*ry); l > 1 {
		rx, ry = rx*math.Sqrt(l), ry*math.Sqrt(l)
	}
	num := rx*rx*ry*ry - rx*rx*y1*y1 - ry*ry*x1*x1
	den := rx*rx*y1*y1 + ry*ry*x1*x1
	k := math.Sqrt(math.Max(0, num/den))
	if large == sweep {
		k = -k
	}
	cx1, cy1 := k*rx*y1/ry, -k*ry*x1/rx
	cx, cy := cos*cx1-sin*cy1+(p0[0]+p1[0])/2, sin*cx1+cos*cy1+(p0[1]+p1[1])/2
	angle := func(ux, uy, vx, vy float64) float64 { return math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy) }
	t1 := angle(1, 0, (x1-cx1)/rx, (y1-cy1)/ry)
	dt := angle((x1-cx1)/rx, (y1-cy1)/ry, (-x1-cx1)/rx, (-y1-cy1)/ry)
	if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	} else if sweep && dt < 0 {
		dt += 2 * math.Pi
	}
	n := max(1, int(math.Ceil(math.Abs(dt)/arcStep)))
	out := make([][2]float64, 0, n)
	for i := 1; i <= n; i++ {
		if i == n {
			out = append(out, p1)
			break
		}
		t := t1 + dt*float64(i)/float64(n)
		ex, ey := rx*math.Cos(t), ry*math.Sin(t)
		out = append(out, [2]float64{cos*ex - sin*ey + cx, sin*ex + cos*ey + cy})
	}
	return out
}

// Bounds is the box around the path's points: x, y, w, h.
func (p *Path) Bounds() [4]float64 {
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, sub := range p.subpaths {
		for _, q := range sub {
			minX, minY, maxX, maxY = math.Min(minX, q[0]), math.Min(minY, q[1]), math.Max(maxX, q[0]), math.Max(maxY, q[1])
		}
	}
	if math.IsInf(minX, 1) {
		return [4]float64{}
	}
	return [4]float64{minX, minY, maxX - minX, maxY - minY}
}

// Contains is whether a point is inside the filled path, by the nonzero rule.
func (p *Path) Contains(x, y float64) bool {
	wind := 0
	for _, sub := range p.subpaths {
		for i := range sub {
			a, b := sub[i], sub[(i+1)%len(sub)]
			cross := (b[0]-a[0])*(y-a[1]) - (x-a[0])*(b[1]-a[1])
			if a[1] <= y {
				if b[1] > y && cross > 0 {
					wind++
				}
			} else if b[1] <= y && cross < 0 {
				wind--
			}
		}
	}
	return wind != 0
}

// RectContains is whether a point is inside a rectangle with rounded corners (r is clamped to
// half the shorter side, as a client draws it).
func RectContains(x, y, w, h, r, px, py float64) bool {
	if w <= 0 || h <= 0 || px < x || py < y || px > x+w || py > y+h {
		return false
	}
	r = math.Max(0, math.Min(r, math.Min(w, h)/2))
	cx := math.Max(x+r, math.Min(px, x+w-r))
	cy := math.Max(y+r, math.Min(py, y+h-r))
	return (px-cx)*(px-cx)+(py-cy)*(py-cy) <= r*r
}

// EllipseContains is whether a point is inside a whole ellipse.
func EllipseContains(cx, cy, rx, ry, px, py float64) bool {
	if rx <= 0 || ry <= 0 {
		return false
	}
	dx, dy := (px-cx)/rx, (py-cy)/ry
	return dx*dx+dy*dy <= 1
}

type pathScanner struct {
	d string
	i int
}

func isCommand(c byte) bool {
	switch c | 0x20 {
	case 'm', 'l', 'h', 'v', 'c', 's', 'q', 't', 'a', 'z':
		return true
	}
	return false
}

func (s *pathScanner) done() bool { return s.i >= len(s.d) }

func (s *pathScanner) space() {
	for s.i < len(s.d) && (s.d[s.i] == ' ' || s.d[s.i] == '\t' || s.d[s.i] == '\n' || s.d[s.i] == '\r' || s.d[s.i] == ',') {
		s.i++
	}
}

func (s *pathScanner) fail(msg string) error { return fmt.Errorf("path data at %d: %s", s.i, msg) }

func (s *pathScanner) number() (float64, error) {
	s.space()
	start := s.i
	if s.i < len(s.d) && (s.d[s.i] == '+' || s.d[s.i] == '-') {
		s.i++
	}
	digits := 0
	for s.i < len(s.d) && s.d[s.i] >= '0' && s.d[s.i] <= '9' {
		s.i++
		digits++
	}
	if s.i < len(s.d) && s.d[s.i] == '.' {
		s.i++
		for s.i < len(s.d) && s.d[s.i] >= '0' && s.d[s.i] <= '9' {
			s.i++
			digits++
		}
	}
	if digits == 0 {
		s.i = start
		return 0, s.fail("a number expected")
	}
	if s.i < len(s.d) && (s.d[s.i] == 'e' || s.d[s.i] == 'E') {
		j := s.i + 1
		if j < len(s.d) && (s.d[j] == '+' || s.d[j] == '-') {
			j++
		}
		if j < len(s.d) && s.d[j] >= '0' && s.d[j] <= '9' {
			for j < len(s.d) && s.d[j] >= '0' && s.d[j] <= '9' {
				j++
			}
			s.i = j
		}
	}
	v, err := strconv.ParseFloat(s.d[start:s.i], 64)
	if err != nil {
		return 0, s.fail("a number expected")
	}
	return v, nil
}

func (s *pathScanner) pair() (float64, float64, error) {
	x, err := s.number()
	if err != nil {
		return 0, 0, err
	}
	y, err := s.number()
	return x, y, err
}

// flag is an arc flag: a single 0 or 1, needing no space after it.
func (s *pathScanner) flag() (bool, error) {
	s.space()
	if s.i < len(s.d) && (s.d[s.i] == '0' || s.d[s.i] == '1') {
		s.i++
		return s.d[s.i-1] == '1', nil
	}
	return false, s.fail("an arc flag (0 or 1) expected")
}
