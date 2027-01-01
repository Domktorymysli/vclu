package omproject

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Domktorymysli/vclu/pkg/omparser"
)

// dropUnwritten leaves out the objects of modules om.lua cannot define, so no object
// refers to an undefined mm_ (#430).
func (p *Project) dropUnwritten(objects []Object, modules []Module, unwritten map[uint64]bool, label string) []Object {
	// a module listed again in a form om.lua carries is written
	for _, m := range modules {
		delete(unwritten, m.Serial)
	}
	if len(unwritten) == 0 {
		return objects
	}
	count := map[uint64]int{}
	kept := objects[:0]
	for _, o := range objects {
		if unwritten[o.Module] {
			count[o.Module]++
			continue
		}
		kept = append(kept, o)
	}
	serials := make([]uint64, 0, len(unwritten))
	for s := range unwritten {
		serials = append(serials, s)
	}
	sort.Slice(serials, func(i, j int) bool { return serials[i] < serials[j] })
	for _, s := range serials {
		p.warn(fmt.Sprintf("%s: module %d has an address or type in a form vclu cannot read; left out with its %d objects", label, s, count[s]))
	}
	return kept
}

// zwaveFirmware is the comment OM writes after a Z-Wave device's module line (serial, firmware
// type and API): the parser tells a device's firmware by it. TF-Bus lines stay as they were.
func zwaveFirmware(m Module) string {
	if !reZWaveType.MatchString(m.Type) || m.FwType == "" || m.FwAPI == "" {
		return ""
	}
	return fmt.Sprintf(" -- %d %s %s", m.Serial, m.FwType, m.FwAPI)
}

// noteZWave reports the objects of Z-Wave devices whose classes vclu does not map: they stay
// in om.lua and the agent's notes, without a type. A device's settings are not reported: there
// is nothing to control, and nearly every device has them. A roller's slat setting is TF-Bus only.
func (p *Project) noteZWave(c *CLU, label string) {
	zwave := map[uint64]bool{}
	for _, m := range c.Modules {
		if reZWaveType.MatchString(m.Type) {
			zwave[m.Serial] = true
		}
	}
	if len(zwave) == 0 {
		return
	}
	other := map[int]int{}
	for i := range c.Objects {
		o := &c.Objects[i]
		if !zwave[o.Module] {
			continue
		}
		o.Lamel = ""
		if cl := omparser.ObjectClass(o.Class); !cl.IsZWave() && cl != omparser.ClassZWaveConfig {
			other[o.Class]++
		}
	}
	if len(other) == 0 {
		return
	}
	classes := make([]int, 0, len(other))
	n := 0
	for cl, k := range other {
		classes = append(classes, cl)
		n += k
	}
	sort.Ints(classes)
	list := make([]string, len(classes))
	for i, cl := range classes {
		list[i] = fmt.Sprintf("%d (%d)", cl, other[cl])
	}
	p.warn(fmt.Sprintf("%s: %d objects of Z-Wave devices have classes vclu does not map yet: %s; they are listed for the agent, not registered",
		label, n, strings.Join(list, ", ")))
}
