package scene

import (
	"math"
	"strconv"
)

// Drag is a drag region's mapping from a point to a value.
type Drag struct {
	Axis   string     `json:"axis"`             // "angle", "x" or "y"
	Center [2]float64 `json:"center,omitempty"` // angle: the centre, in the region's coordinates
	Angles [2]float64 `json:"angles,omitempty"` // angle: the first and last angle, degrees, 0 up and clockwise (default -135, 135)
	Track  [2]float64 `json:"track,omitempty"`  // x, y: the coordinates where the range starts and ends
	Range  [2]float64 `json:"range"`            // the values at the start and the end
	Step   float64    `json:"step,omitempty"`   // 0: no step
}

// Value is the value at a point given in the region's own coordinates (the client inverts the
// region's transform). An angle beyond the ends counts as the nearest end. The value is rounded
// to the step (half up), then to 4 decimals, and kept inside the range.
func (d Drag) Value(x, y float64) float64 {
	var k float64
	if d.Axis == "angle" {
		a0, a1 := d.Angles[0], d.Angles[1]
		if a0 == 0 && a1 == 0 {
			a0, a1 = -135, 135
		}
		a := math.Atan2(x-d.Center[0], -(y-d.Center[1])) * 180 / math.Pi
		k = (math.Max(a0, math.Min(a1, a)) - a0) / (a1 - a0)
	} else {
		c := y
		if d.Axis == "x" {
			c = x
		}
		k = math.Max(0, math.Min(1, (c-d.Track[0])/(d.Track[1]-d.Track[0])))
	}
	r0, r1 := d.Range[0], d.Range[1]
	v := r0 + (r1-r0)*k
	if d.Step > 0 {
		v = math.Floor(v/d.Step+.5) * d.Step
	}
	v, _ = strconv.ParseFloat(Fixed(v, 4), 64)
	return math.Max(math.Min(r0, r1), math.Min(math.Max(r0, r1), v))
}
