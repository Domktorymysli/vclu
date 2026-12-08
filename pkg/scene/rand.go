package scene

// Hash is FNV-1a (32 bit) over the bytes of s. A client seeds a node's behaviour with
// Hash(widgetID + nodeID), so every screen draws the same fish in the same place.
func Hash(s string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return h
}

// Rand is mulberry32: the random numbers of a seeded behaviour, the same in every client.
type Rand struct{ s uint32 }

// NewRand starts the sequence of seed.
func NewRand(seed uint32) *Rand { return &Rand{s: seed} }

// Float gives the next number in [0, 1).
func (r *Rand) Float() float64 {
	r.s += 0x6D2B79F5
	t := (r.s ^ r.s>>15) * (1 | r.s)
	t = (t + (t^t>>7)*(61|t)) ^ t
	return float64(t^t>>14) / 4294967296
}
