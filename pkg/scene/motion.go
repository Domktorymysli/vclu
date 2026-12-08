package scene

import "math"

// The behaviours' arithmetic. Every product is rounded before it is added (float64(...)), so Go
// does not fuse them into one instruction on arm64 and gives JavaScript's results everywhere.
// Times are seconds; a client advances a behaviour's own clock by
// the frame's time times its speed, so a change of speed never makes a node jump. With reduced
// motion the clocks stand still; tweens still run.

// Wander is the position at clock t of a node wandering inside bounds (x, y, w, h), and the sign
// of its horizontal speed, by which a client turns the node (with a dead zone of 0.004 against
// flickering). seed is widgetID + nodeID.
func Wander(seed string, bounds [4]float64, t float64) (x, y, vx float64) {
	r := NewRand(Hash(seed))
	f := [4]float64{.12 + float64(r.Float()*.08), .27 + float64(r.Float()*.15), .1 + float64(r.Float()*.07), .21 + float64(r.Float()*.13)}
	var p [4]float64
	for i := range p {
		p[i] = r.Float() * 2 * math.Pi
	}
	nx := float64(.65*math.Sin(float64(f[0]*t)+p[0])) + float64(.35*math.Sin(float64(f[1]*t)+p[1]))
	ny := float64(.6*math.Sin(float64(f[2]*t)+p[2])) + float64(.4*math.Sin(float64(f[3]*t)+p[3]))
	vx = float64(.65*f[0]*math.Cos(float64(f[0]*t)+p[0])) + float64(.35*f[1]*math.Cos(float64(f[1]*t)+p[1]))
	return bounds[0] + float64(bounds[2]*(.5+float64(.5*nx))), bounds[1] + float64(bounds[3]*(.5+float64(.5*ny))), vx
}

// Member is one member of a school: its place around the school's centre (-1..1), the phase of
// its own drift and its size.
type Member struct {
	OX float64 `json:"ox"`
	OY float64 `json:"oy"`
	Ph float64 `json:"ph"`
	Sz float64 `json:"sz"`
}

// School gives the members of a school; seed is widgetID + nodeID + "m". The centre wanders as
// Wander(widgetID + nodeID, ...).
func School(seed string, count int) []Member {
	r := NewRand(Hash(seed))
	ms := make([]Member, min(count, MaxSchool))
	for i := range ms {
		ms[i] = Member{OX: float64(r.Float()*2) - 1, OY: float64(r.Float()*2) - 1, Ph: r.Float() * 2 * math.Pi, Sz: .8 + float64(r.Float()*.4)}
	}
	return ms
}

// Offset is where a member is from the school's centre at clock w (the frame time, not scaled by
// the school's speed), for the school's spread.
func (m Member) Offset(w float64, spread [2]float64) (dx, dy float64) {
	return (m.OX + float64(.25*math.Sin(float64(w*.9)+m.Ph))) * spread[0], (m.OY + float64(.3*math.Sin(float64(w*1.3)+float64(m.Ph*2)))) * spread[1]
}

// SwayPhase is the starting phase of a swaying node; seed is widgetID + nodeID. Its angle is
// amp * sin(2π t / period + phase).
func SwayPhase(seed string) float64 { return NewRand(Hash(seed)).Float() * 2 * math.Pi }

// Particle is an emitted particle as it is born: its x (y is the emitter's), drift phase, size.
type Particle struct {
	X  float64 `json:"x"`
	Ph float64 `json:"ph"`
	Sz float64 `json:"sz"`
}

// Emit gives the first n particles of an emitter (from = x, y, width); seed is widgetID + nodeID.
// A particle is born each time the emitter's clock (advanced by rate per second) passes a whole
// number, while fewer than its max live. At age a of life l it is at
// (X + vel.x a + drift sin(2.5 a + Ph), y + vel.y a), scaled by Sz, faded by ParticleAlpha(a / l).
func Emit(seed string, from [3]float64, n int) []Particle {
	r := NewRand(Hash(seed))
	ps := make([]Particle, n)
	for i := range ps {
		ps[i] = Particle{X: from[0] + float64(r.Float()*from[2]), Ph: r.Float() * 2 * math.Pi, Sz: .65 + float64(r.Float()*.7)}
	}
	return ps
}

// ParticleAlpha is a particle's opacity at k = age / life: in over the first tenth, out over the
// last three tenths.
func ParticleAlpha(k float64) float64 { return math.Max(0, math.Min(1, math.Min(k/.1, (1-k)/.3))) }

// Pulse is the place (0..1) in a pulse at phase (0..1, advanced by frame time / period while the
// pulse is on): a ring grows with the phase, otherwise it breathes. scale and opacity go from
// their first value at 0 to their second at 1. A pulse that is off rests at 0, and a ring that is
// off is hidden.
func Pulse(phase float64, ring bool) float64 {
	if ring {
		return phase
	}
	return .5 - float64(.5*math.Cos(2*math.Pi*phase))
}

// Tween moves a shown value towards its target over a frame of dt seconds; ms is the tween's
// time. Colours move channel by channel, alpha included.
func Tween(cur, target, dt, ms float64) float64 {
	return cur + float64((target-cur)*(1-math.Exp(-dt*1000/math.Max(1, ms/3))))
}

// Depth is what z (0 front .. 1 back) does to a group: its scale factor, and how far its colours
// go towards the fog colour (the largest of its own and its parents').
func Depth(z float64) (scale, fog float64) { return 1 - float64(.45*z), .75 * z }
