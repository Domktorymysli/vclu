package omparser

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Regex patterns for parsing om.lua
var (
	// Header patterns
	reFwType    = regexp.MustCompile(`^-- FwType\s+(\w+)`)
	reFwVersion = regexp.MustCompile(`^-- FwVersion\s+(\w+)`)
	reHwType    = regexp.MustCompile(`^-- HwType\s+(\w+)`)
	reHwVersion = regexp.MustCompile(`^-- HwVersion\s+(\w+)`)

	// CLU definition: CLU212345678 = OBJECT:new(0, 0xC0A80003) or OBJECT:new(0, 0xC0A80003, "CLU212345678")
	reCLUDef = regexp.MustCompile(`^(CLU\d+)\s*=\s*OBJECT:new\s*\(\s*0\s*,\s*(0x[0-9A-Fa-f]+)(?:\s*,\s*"[^"]*")?\s*\)`)

	// GATE CLU definition: CLU511000022 = GATE:new(5000, 0xC0A80004, 0xFFFFFF00, 0xC0A80001, "", "")
	reGateDef = regexp.MustCompile(`^(CLU\d+)\s*=\s*GATE:new\s*\(\s*5000\s*,\s*(0x[0-9A-Fa-f]+)\s*,`)

	// CLU name comment: -- NAME_CLU DOM20=CLU212345678
	reCLUName = regexp.MustCompile(`^-- NAME_CLU\s+(\w+)=(CLU\d+)`)

	// CLU reference: CLU_0d1cf150 = OBJECT:new(1, 0xC0A80002) or OBJECT:new(1, 0xC0A80002, "CLU_0d1cf150")
	reCLURef = regexp.MustCompile(`^(CLU_?\w+)\s*=\s*OBJECT:new\s*\(\s*1\s*,\s*(0x[0-9A-Fa-f]+)(?:\s*,\s*"[^"]*")?\s*\)`)

	// Module definition: mm_330000027 = OBJECT:new(2, 0x13ab669b, 0x1e, "13ab669b") -- 330000027 02 01
	// (the comment, when written: serial, firmware type, firmware API)
	reModule = regexp.MustCompile(`^(mm_\d+)\s*=\s*OBJECT:new\s*\(\s*2\s*,\s*(0x[0-9A-Fa-f]+)\s*,\s*(0x[0-9A-Fa-f]+)\s*,\s*"(\w+)"\s*\)(?:\s*--\s*\d+\s+[0-9A-Fa-f]+\s+([0-9A-Fa-f]+))?`)

	// IO object: DOU5048 = OBJECT:new(4, mm_330000027, 0) or OBJECT:new(4, mm_330000027, 0, "DOU5048")
	// Any module-attached object matches: the `mm_<serial>` 2nd argument uniquely identifies
	// IO objects (DOUT/DIN/DIMM/ANA/ROLLER/ONE_WIRE/PANELSENS*/HUMIDITY/...). The class number
	// drives behaviour; unsupported classes are parsed but simply not exposed.
	reIOObject = regexp.MustCompile(`^\s*([A-Za-z][A-Za-z0-9_]*)\s*=\s*OBJECT:new\s*\(\s*(\d+)\s*,\s*(mm_\d+)\s*,\s*(\d+)(?:\s*,\s*"[^"]*")?\s*\)`)

	// Peripheral object: THE0855 = OBJECT:new(18, "THE0855")
	// The CLU's own objects (no module, no index). Thermostats (THE…), event schedulers and
	// schedulers are kept, none auto-exposed: a thermostat is a climate, exposed only by expose().
	// A CLU Z-Wave's presence sensors are kept too; the rest are named in one warning.
	rePeripheryObject = regexp.MustCompile(`^\s*([A-Za-z][A-Za-z0-9_]*)\s*=\s*OBJECT:new\s*\(\s*(\d+)\s*,\s*"[^"]*"\s*\)`)

	// GATE object: SAT0001 = GATE:new(100, "SAT0001"). A GATE's own objects, without a
	// module; which ones vCLU reads depends on the GATE (gateAlarmClasses on a GATE Alarm).
	reGateObject = regexp.MustCompile(`^\s*([A-Za-z][A-Za-z0-9_]*)\s*=\s*GATE:new\s*\(\s*(\d+)\s*,\s*"[^"]*"\s*\)`)

	// IO name comment: -- NAME_IO P1_DACHOWE_BOK=DOU5048
	reIOName = regexp.MustCompile(`^-- NAME_IO\s+(\S+)=(\w+)`)

	// Peripheral name comment: -- NAME_PERIPHERY aSalon=THE0855
	rePeripheryName = regexp.MustCompile(`^-- NAME_PERIPHERY\s+(\S+)=(\w+)`)

	// Roller settings: LamelMoveTimeout (feature 10, ms; 0 = no slats) ROL1234:set(10, 1500), and
	// MaxTime as feature 1, which only fv01 firmware has: ROL1234:set(1, 30000)
	reRollerSetting = regexp.MustCompile(`^(\w+):set\s*\(\s*(1|10)\s*,\s*([0-9.]+)\s*\)`)

	// Event handler: DIN1473:add_event(2, EventsFor_DIN1473_2)
	reEventAdd = regexp.MustCompile(`^(\w+):add_event\s*\(\s*(\d+)\s*,\s*(\w+)\s*\)`)
)

// Parse parses an om.lua file content and returns structured data
func Parse(content string) (*ParsedOM, error) {
	result := NewParsedOM()
	lines := strings.Split(content, "\n")

	// Temporary map for IO names (collected from comments)
	ioNames := make(map[string]string)
	lamelTimeouts := make(map[string]float64)
	fv01 := make(map[string]bool)
	// GATE objects, kept once the header says which GATE this is
	var gateObjects []GrentonObject
	leftOut := map[ObjectClass][]string{} // CLU objects without a proxy, by class
	var presence []GrentonObject

	for i, line := range lines {
		line = strings.TrimSpace(line)

		// Skip empty lines
		if line == "" {
			continue
		}

		// Parse header
		if matches := reFwType.FindStringSubmatch(line); matches != nil {
			result.CLU.FwType = matches[1]
			continue
		}
		if matches := reFwVersion.FindStringSubmatch(line); matches != nil {
			result.CLU.FwVersion = matches[1]
			continue
		}
		if matches := reHwType.FindStringSubmatch(line); matches != nil {
			result.CLU.HwType = matches[1]
			continue
		}
		if matches := reHwVersion.FindStringSubmatch(line); matches != nil {
			result.CLU.HwVersion = matches[1]
			continue
		}

		// Parse CLU definition
		if matches := reCLUDef.FindStringSubmatch(line); matches != nil {
			result.CLU.ID = matches[1]
			ip, _ := parseHexUint32(matches[2])
			result.CLU.IP = ip
			continue
		}

		// Parse GATE CLU definition
		if matches := reGateDef.FindStringSubmatch(line); matches != nil {
			result.CLU.ID = matches[1]
			ip, _ := parseHexUint32(matches[2])
			result.CLU.IP = ip
			result.CLU.IsGate = true
			continue
		}

		// Parse CLU name
		if matches := reCLUName.FindStringSubmatch(line); matches != nil {
			if matches[2] == result.CLU.ID {
				result.CLU.Name = matches[1]
			}
			continue
		}

		// Parse CLU reference
		if matches := reCLURef.FindStringSubmatch(line); matches != nil {
			ip, _ := parseHexUint32(matches[2])
			result.References = append(result.References, CLUReference{
				ID: matches[1],
				IP: ip,
			})
			continue
		}

		// Parse module
		if matches := reModule.FindStringSubmatch(line); matches != nil {
			addr, _ := parseHexUint32(matches[2])
			modType, _ := parseHexInt(matches[3])
			result.Modules = append(result.Modules, Module{
				ID:         matches[1],
				Address:    addr,
				ModuleType: modType,
				ZWave:      isZWaveType(matches[3]),
				Serial:     matches[4],
				FwAPI:      matches[5],
			})
			continue
		}

		// Parse IO name comment (collect for later)
		if matches := reIOName.FindStringSubmatch(line); matches != nil {
			ioNames[matches[2]] = matches[1]
			continue
		}

		// Parse peripheral name comment (collect for later)
		if matches := rePeripheryName.FindStringSubmatch(line); matches != nil {
			ioNames[matches[2]] = matches[1]
			continue
		}

		// Parse IO object
		if matches := reIOObject.FindStringSubmatch(line); matches != nil {
			classInt, err := strconv.Atoi(matches[2])
			if err != nil {
				return nil, fmt.Errorf("line %d: invalid class: %s", i+1, matches[2])
			}
			index, err := strconv.Atoi(matches[4])
			if err != nil {
				return nil, fmt.Errorf("line %d: invalid index: %s", i+1, matches[4])
			}

			obj := GrentonObject{
				ID:       matches[1],
				Class:    ObjectClass(classInt),
				ModuleID: matches[3],
				Index:    index,
			}
			result.Objects = append(result.Objects, obj)
			result.ObjectMap[obj.ID] = obj
			continue
		}

		// Parse peripheral object (thermometer attached directly to CLU, no module)
		if matches := rePeripheryObject.FindStringSubmatch(line); matches != nil {
			classInt, err := strconv.Atoi(matches[2])
			if err != nil {
				return nil, fmt.Errorf("line %d: invalid class: %s", i+1, matches[2])
			}

			class := ObjectClass(classInt)
			obj := GrentonObject{ID: matches[1], Class: class}
			if class == ClassPresenceSensor {
				presence = append(presence, obj) // kept once the header says it is a CLU Z-Wave
				continue
			}
			if !strings.HasPrefix(matches[1], "THE") && class != ClassEventScheduler && class != ClassScheduler {
				leftOut[class] = append(leftOut[class], matches[1])
				continue
			}
			result.Objects = append(result.Objects, obj)
			result.ObjectMap[obj.ID] = obj
			continue
		}

		// A GATE's own object: its class means something only on a known GATE
		if matches := reGateObject.FindStringSubmatch(line); matches != nil {
			classInt, err := strconv.Atoi(matches[2])
			if err != nil {
				return nil, fmt.Errorf("line %d: invalid class: %s", i+1, matches[2])
			}
			gateObjects = append(gateObjects, GrentonObject{ID: matches[1], Class: ObjectClass(classInt)})
			continue
		}

		if matches := reRollerSetting.FindStringSubmatch(line); matches != nil {
			if matches[2] == "1" {
				fv01[matches[1]] = true
			} else if v, err := strconv.ParseFloat(matches[3], 64); err == nil {
				lamelTimeouts[matches[1]] = v
			}
			continue
		}

		// Parse event handler
		if matches := reEventAdd.FindStringSubmatch(line); matches != nil {
			eventIndex, _ := strconv.Atoi(matches[2])
			result.Events = append(result.Events, EventHandler{
				ObjectID:   matches[1],
				EventIndex: eventIndex,
				Handler:    matches[3],
			})
			continue
		}
	}

	// A GATE MODBUS's Modbus objects, registered by the kind their settings give
	modbus := result.CLU.IsGateModbus()
	kinds := map[string]string{}
	if modbus {
		result.Modbus, result.ModbusSettings = readModbusObjects(lines)
		for _, o := range result.Modbus {
			kinds[o.ID] = o.Kind()
		}
	}

	// A GATE Alarm's alarm objects; the same classes on another CLU are something else
	alarm := result.CLU.IsGateAlarm()
	for _, obj := range gateObjects {
		if obj.Class.IsModbus() {
			if !modbus {
				result.Warnings = append(result.Warnings, fmt.Sprintf(
					"%s: class %d is a Modbus object only on a GATE MODBUS (FwType 00000001, HwType 00000012); this CLU has FwType %q, HwType %q, left out",
					obj.ID, obj.Class, result.CLU.FwType, result.CLU.HwType))
				continue
			}
			if _, dup := result.ObjectMap[obj.ID]; dup || kinds[obj.ID] == "" {
				continue // the GATE as a Modbus slave or server: nothing to read
			}
			obj.ModbusKind = kinds[obj.ID]
			result.Objects = append(result.Objects, obj)
			result.ObjectMap[obj.ID] = obj
			continue
		}
		if !obj.Class.IsGateAlarm() {
			continue // other GATE objects (HTTP requests, timers...) vCLU does not read
		}
		if !alarm {
			result.Warnings = append(result.Warnings, fmt.Sprintf(
				"%s: class %d is an alarm object only on a GATE Alarm (FwType 00000002, HwType 00000012); this CLU has FwType %q, HwType %q, left out",
				obj.ID, obj.Class, result.CLU.FwType, result.CLU.HwType))
			continue
		}
		if _, dup := result.ObjectMap[obj.ID]; dup {
			continue
		}
		result.Objects = append(result.Objects, obj)
		result.ObjectMap[obj.ID] = obj
	}

	// A Z-Wave class means something only on a Z-Wave device, and a TF-Bus class nothing there
	zwave := map[string]bool{}
	for _, m := range result.Modules {
		zwave[m.ID] = m.ZWave
	}
	for i, obj := range result.Objects {
		if obj.ModuleID == "" || zwave[obj.ModuleID] == obj.Class.IsZWave() || obj.Class.String() == "UNKNOWN" {
			continue
		}
		where := "a Z-Wave device"
		if !zwave[obj.ModuleID] {
			where = "a module that is no Z-Wave device"
		}
		result.Warnings = append(result.Warnings, fmt.Sprintf(
			"%s: class %d on %s is not a %s, listed without a type", obj.ID, obj.Class, where, obj.Class))
		obj.Class = ClassUnknown
		result.Objects[i] = obj
		result.ObjectMap[obj.ID] = obj
	}

	// Class 40 is a PresenceSensor only on a CLU Z-Wave
	for _, obj := range presence {
		if !result.CLU.IsZWave() {
			result.Warnings = append(result.Warnings, fmt.Sprintf(
				"%s: class 40 is a presence sensor only on a CLU Z-Wave (FwType 00000003, HwType 00000013); this CLU has FwType %q, HwType %q, left out",
				obj.ID, result.CLU.FwType, result.CLU.HwType))
			continue
		}
		if _, dup := result.ObjectMap[obj.ID]; dup {
			continue
		}
		result.Objects = append(result.Objects, obj)
		result.ObjectMap[obj.ID] = obj
	}

	if w := leftOutWarning(leftOut, ioNames); w != "" {
		result.Warnings = append(result.Warnings, w)
	}

	// Apply collected IO names to objects
	for i, obj := range result.Objects {
		if name, ok := ioNames[obj.ID]; ok {
			result.Objects[i].Name = name
			// Update map too
			obj.Name = name
			result.ObjectMap[obj.ID] = obj
		}
		if obj.Class == ClassROLLER && fv01[obj.ID] {
			result.Objects[i].Fv01 = true
			obj.Fv01 = true
			result.ObjectMap[obj.ID] = obj
		} else if obj.Class == ClassROLLER && lamelTimeouts[obj.ID] > 0 {
			result.Objects[i].HasTilt = true
			obj.HasTilt = true
			result.ObjectMap[obj.ID] = obj
		}
	}

	return result, nil
}

// parseHexUint32 parses a hex string like "0xC0A80003" to uint32
func parseHexUint32(s string) (uint32, error) {
	s = strings.TrimPrefix(s, "0x")
	s = strings.TrimPrefix(s, "0X")
	val, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, err
	}
	return uint32(val), nil
}

// parseHexInt parses a hex string to int64: a Z-Wave device's type id has 12 digits
func parseHexInt(s string) (int64, error) {
	s = strings.TrimPrefix(s, "0x")
	s = strings.TrimPrefix(s, "0X")
	return strconv.ParseInt(s, 16, 64)
}

// IPToString converts a uint32 IP to dotted string
func IPToString(ip uint32) string {
	return fmt.Sprintf("%d.%d.%d.%d",
		(ip>>24)&0xFF,
		(ip>>16)&0xFF,
		(ip>>8)&0xFF,
		ip&0xFF,
	)
}
