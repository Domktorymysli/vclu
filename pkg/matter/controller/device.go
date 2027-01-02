package controller

import (
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Kinds of the functions vclu makes objects of; each is also the object's expose type,
// except contact, which is exposed as "binary_sensor".
const (
	KindSwitch      = "switch"
	KindLight       = "light"
	KindDimmer      = "dimmer"
	KindContact     = "contact"
	KindMotion      = "motion"
	KindTemperature = "temperature"
	KindHumidity    = "humidity"
	KindIlluminance = "illuminance"
	KindPower       = "power"
	KindEnergy      = "energy"
)

// Cluster IDs (Matter Application Cluster Specification).
const (
	clusterOnOff       = 0x0006
	clusterLevel       = 0x0008
	clusterDescriptor  = 0x001D
	clusterBasic       = 0x0028
	clusterOpCreds     = 0x003E
	clusterBoolean     = 0x0045
	clusterPowerMeas   = 0x0090
	clusterEnergyMeas  = 0x0091
	clusterColor       = 0x0300
	clusterIlluminance = 0x0400
	clusterTemperature = 0x0402
	clusterHumidity    = 0x0405
	clusterOccupancy   = 0x0406
)

// Device types that make an On/Off endpoint a light rather than a switch.
var lightTypes = map[uint32]bool{0x0100: true, 0x0101: true, 0x010C: true, 0x010D: true}

const (
	deviceTypeAggregator = 0x000E
	deviceTypeContact    = 0x0015
	maxEndpoints         = 64 // a node with more is read up to here
	maxFunctions         = 32
	maxText              = 64 // runes of a name, an area or a string from the device
	maxID                = 40
)

// Function is one object vclu makes of a device: an endpoint's switch, light or sensor.
type Function struct {
	// Key names it within the device: "" for the device's first function, else its kind
	// ("power"), with the endpoint when the kind repeats ("temperature_3").
	Key      string `json:"key"`
	Kind     string `json:"kind"`
	Endpoint uint16 `json:"endpoint"`
	Color    bool   `json:"color,omitempty"` // a dimmer with Color Control
}

// Path is the function's registry path: matter.<id> or matter.<id>.<key>.
func (f Function) Path(id string) string {
	if f.Key == "" {
		return "matter." + id
	}
	return "matter." + id + "." + f.Key
}

// Device is a commissioned node as vclu keeps it.
type Device struct {
	ID           string     `json:"id"` // matter.<id> in the registry; never changes
	NodeID       uint64     `json:"nodeId,string"`
	Name         string     `json:"name"`
	Area         string     `json:"area,omitempty"`
	VendorID     uint16     `json:"vendorId"`
	ProductID    uint16     `json:"productId"`
	VendorName   string     `json:"vendorName,omitempty"`
	ProductName  string     `json:"productName,omitempty"`
	SerialNumber string     `json:"serialNumber,omitempty"`
	Functions    []Function `json:"functions"`
	Added        time.Time  `json:"added"`
}

// endpointInfo is what the Descriptor cluster says of one endpoint.
type endpointInfo struct {
	id      uint16
	types   []uint32
	servers []uint32
}

// functionsOf turns the endpoints into functions: actuators first, then sensors, each by
// endpoint, so the first one (the object matter.<id>) is the plug or the light.
func functionsOf(eps []endpointInfo) []Function {
	sort.Slice(eps, func(i, j int) bool { return eps[i].id < eps[j].id })
	var act, sens []Function
	for i, ep := range eps {
		if i >= maxEndpoints {
			break
		}
		if ep.id == 0 || contains(ep.types, deviceTypeAggregator) {
			continue
		}
		has := map[uint32]bool{}
		for _, c := range ep.servers {
			has[c] = true
		}
		light := false
		for _, t := range ep.types {
			light = light || lightTypes[t]
		}
		// Boolean State is a contact only on a Contact Sensor: a leak or rain sensor's true is the alarm
		if has[clusterBoolean] && contains(ep.types, deviceTypeContact) {
			sens = append(sens, Function{Kind: KindContact, Endpoint: ep.id})
		}
		if has[clusterOnOff] {
			switch {
			case has[clusterLevel] && (light || has[clusterColor]):
				act = append(act, Function{Kind: KindDimmer, Endpoint: ep.id, Color: has[clusterColor]})
			case light:
				act = append(act, Function{Kind: KindLight, Endpoint: ep.id})
			default:
				act = append(act, Function{Kind: KindSwitch, Endpoint: ep.id})
			}
		}
		for _, s := range []struct {
			cluster uint32
			kind    string
		}{
			{clusterOccupancy, KindMotion}, {clusterTemperature, KindTemperature},
			{clusterHumidity, KindHumidity}, {clusterIlluminance, KindIlluminance}, {clusterPowerMeas, KindPower},
			{clusterEnergyMeas, KindEnergy},
		} {
			if has[s.cluster] {
				sens = append(sens, Function{Kind: s.kind, Endpoint: ep.id})
			}
		}
	}
	all := append(act, sens...)
	if len(all) > maxFunctions {
		all = all[:maxFunctions]
	}
	used := map[string]bool{}
	for i := range all {
		f := &all[i]
		switch {
		case i == 0:
			f.Key = ""
		case !used[f.Kind]:
			f.Key = f.Kind
		default:
			f.Key = f.Kind + "_" + strconv.Itoa(int(f.Endpoint))
		}
		used[f.Kind] = true
	}
	return all
}

func contains(s []uint32, v uint32) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// CleanText makes a string from a device or a person safe to keep and show: no control or
// format characters (bidi overrides), spaces folded, at most maxText runes.
func CleanText(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	var b strings.Builder
	n, space := 0, false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = b.Len() > 0
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError {
			continue
		}
		if n >= maxText {
			break
		}
		if space {
			b.WriteByte(' ')
			n++
			space = false
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

var translit = strings.NewReplacer("ą", "a", "ć", "c", "ę", "e", "ł", "l", "ń", "n", "ó", "o", "ś", "s", "ź", "z", "ż", "z",
	"ä", "a", "ö", "o", "ü", "u", "ß", "ss")

// Slug makes the object id from a name: lower case a-z, 0-9 and _, at most maxID bytes,
// "device" when nothing is left; "gniazdko_salon" from "Gniazdko salon".
func Slug(name string) string {
	s := translit.Replace(strings.ToLower(name))
	var b strings.Builder
	under := false
	for _, r := range s {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if !ok {
			under = b.Len() > 0
			continue
		}
		if b.Len() >= maxID {
			break
		}
		if under {
			b.WriteByte('_')
			under = false
		}
		b.WriteRune(r)
	}
	out := strings.TrimRight(b.String(), "_")
	if out == "" {
		return "device"
	}
	if out[0] >= '0' && out[0] <= '9' {
		out = "d_" + out
	}
	return out
}

// uniqueID is base, or base_2, base_3... when taken.
func uniqueID(base string, taken func(string) bool) string {
	if !taken(base) {
		return base
	}
	for i := 2; ; i++ {
		id := base + "_" + strconv.Itoa(i)
		if !taken(id) {
			return id
		}
	}
}

// ValidID reports whether id has the form Slug gives.
func ValidID(id string) bool {
	if id == "" || len(id) > maxID+8 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}
