package omparser

import (
	"fmt"
	"sort"
	"strings"
)

// maxLeftOutIDs caps the objects a warning names per class.
const maxLeftOutIDs = 5

// classNames are Object Manager's names of the CLU objects vCLU has no proxy for.
var classNames = map[ObjectClass]string{
	6: "Timer", 14: "PIDcontroller", 15: "Calendar", 16: "Scheduler", 31: "Push",
	39: "SunriseSunsetCalendar", 46: "MultiFanACThermostat", 47: "Statistics", 48: "StatisticsPulse",
	74: "AirzoneAidoo", 75: "EnergyMeter",
}

// leftOutWarning names the CLU objects that got no proxy, by class, with the names Object
// Manager gives them; "" when there are none.
func leftOutWarning(leftOut map[ObjectClass][]string, names map[string]string) string {
	if len(leftOut) == 0 {
		return ""
	}
	classes := make([]int, 0, len(leftOut))
	for c := range leftOut {
		classes = append(classes, int(c))
	}
	sort.Ints(classes)
	parts := make([]string, 0, len(classes))
	for _, c := range classes {
		ids := leftOut[ObjectClass(c)]
		name := classNames[ObjectClass(c)]
		if name == "" {
			name = fmt.Sprintf("class %d", c)
		}
		list := make([]string, 0, maxLeftOutIDs)
		for _, id := range ids[:min(len(ids), maxLeftOutIDs)] {
			if n := names[id]; n != "" && n != id {
				id = n + " (" + id + ")"
			}
			list = append(list, id)
		}
		more := ""
		if len(ids) > maxLeftOutIDs {
			more = fmt.Sprintf(" and %d more", len(ids)-maxLeftOutIDs)
		}
		parts = append(parts, fmt.Sprintf("%d %s: %s%s", len(ids), name, strings.Join(list, ", "), more))
	}
	return "not registered, vCLU has no proxy for these objects (Lua modules do not see them): " + strings.Join(parts, "; ")
}
