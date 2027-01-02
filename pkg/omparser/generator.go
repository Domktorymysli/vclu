package omparser

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Domktorymysli/vclu/pkg/lua"
)

// GeneratorConfig holds configuration for code generation
type GeneratorConfig struct {
	// Namespace for the generated objects (e.g., "salon", "kuchnia")
	// If empty, uses CLU name from om.lua
	Namespace string

	// IncludeBaseClasses - if true, includes RemoteObject base classes
	// Set to false if base classes are already defined elsewhere
	IncludeBaseClasses bool

	// IncludeRegistry - if true, includes registry table definitions
	// Set to false if registry is already defined elsewhere
	IncludeRegistry bool

	// RegisterObjects - if true, registers objects in _registry for lookup
	RegisterObjects bool

	// IncludeHelpers - if true, includes helper functions (scenes, timers, math)
	IncludeHelpers bool
}

// DefaultConfig returns default generator configuration
// Base classes and registry are loaded from runtime, so not included by default
// Objects are registered in _registry for lookup
func DefaultConfig() GeneratorConfig {
	return GeneratorConfig{
		IncludeBaseClasses: false,
		IncludeRegistry:    false,
		RegisterObjects:    true,
		IncludeHelpers:     false,
	}
}

// GenerateProxy generates Lua proxy code from parsed om.lua
func GenerateProxy(parsed *ParsedOM, config GeneratorConfig) string {
	var sb strings.Builder

	// Header
	sb.WriteString("-- ============================================\n")
	sb.WriteString(fmt.Sprintf("-- Proxy generated from %s (%s)\n", parsed.CLU.ID, parsed.CLU.Name))
	sb.WriteString(fmt.Sprintf("-- IP: %s\n", IPToString(parsed.CLU.IP)))
	sb.WriteString("-- ============================================\n\n")

	// Base classes
	if config.IncludeBaseClasses {
		sb.WriteString(generateBaseClasses())
		sb.WriteString("\n")
	}

	// Registry
	if config.IncludeRegistry {
		sb.WriteString(generateRegistry())
		sb.WriteString("\n")
	}

	// Helpers (scenes, timers, math)
	if config.IncludeHelpers {
		sb.WriteString(generateHelpers())
		sb.WriteString("\n")
	}

	// Namespace
	namespace := config.Namespace
	if namespace == "" {
		namespace = namespaceOf(parsed.CLU)
	}
	names := luaNames(parsed)

	// Extract serial from CLU ID (e.g., "CLU212345678" -> 212345678)
	serial := strings.TrimPrefix(parsed.CLU.ID, "CLU")

	// Create CLU_REMOTE reference
	sb.WriteString("-- Create remote CLU reference\n")
	sb.WriteString(fmt.Sprintf("%s = CLU_REMOTE:new(%s, 0x%08X, system:getEventBus())\n",
		parsed.CLU.ID, serial, parsed.CLU.IP))
	if parsed.CLU.FwType != "" && parsed.CLU.FwVersion != "" {
		// FwType/FwVersion from om.lua; the CLU's own answer to get(17) is checked at runtime
		fmt.Fprintf(&sb, "%s._omFirmware = { type = %q, version = %q }\n", parsed.CLU.ID, parsed.CLU.FwType, parsed.CLU.FwVersion)
	}
	sb.WriteString(fmt.Sprintf("local _clu = %s\n\n", parsed.CLU.ID))

	// Create namespace table
	sb.WriteString(fmt.Sprintf("-- Namespace: %s\n", namespace))
	sb.WriteString(fmt.Sprintf("%s = {}\n\n", namespace))

	// Generate objects by type
	generateObjectsForClass(&sb, parsed, namespace, names, ClassDOUT, "RemoteSwitch")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassDIN, "RemoteSensor")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassDIMMER, "RemoteLight")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassLEDRGB, "RemoteRGBLight")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassLEDChannel, "RemoteLedChannel")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassROLLER_SH, "RemoteCover")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassROLLER, "RemoteCover")
	// AnalogIN (ANA inputs, a module's PowerSupplyVoltage): a value in V at feature 0
	generateTypedSensorsForClass(&sb, parsed, namespace, names, ClassAnalogIN, ClassAnalogIN.String())
	generateObjectsForClass(&sb, parsed, namespace, names, ClassAnalogOUT, "RemoteNumber")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassONE_WIRE, "RemoteThermometer")
	generateTypedSensorsForClass(&sb, parsed, namespace, names, ClassPanelTemp, "PANELSENSTEMP")
	generateTypedSensorsForClass(&sb, parsed, namespace, names, ClassPanelLight, "PANELSENSLIGHT")
	generateTypedSensorsForClass(&sb, parsed, namespace, names, ClassHumidity, "HUMIDITY_SENSOR")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassPanelBtn, "RemotePanelButton")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassPanel, "RemotePanel")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassThermostat, "RemoteThermostat")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassEventScheduler, "RemoteEventScheduler")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassScheduler, "RemoteScheduler")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassPresenceSensor, "RemotePresenceSensor")
	generatePanelButtons(&sb, parsed, namespace, names)
	// Z-Wave devices behind a CLU Z-Wave (Parse keeps their classes only on a Z-Wave device)
	generateObjectsForClass(&sb, parsed, namespace, names, ClassZWaveDOUT, "RemoteSwitch")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassZWaveDIN, "RemoteSensor")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassZWaveBinary, "RemoteSensor")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassZWaveDimmer, "RemoteZWaveDimmer")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassZWaveLED, "RemoteLedChannel")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassZWaveRGBW, "RemoteZWaveRGBW")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassZWaveRGB, "RemoteZWaveRGB")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassZWaveRoller, "RemoteZWaveRoller")
	generateObjectsForClass(&sb, parsed, namespace, names, ClassZWaveRollerV2, "RemoteZWaveCover")
	// A GATE Alarm's objects (Parse keeps them only on a GATE Alarm)
	for _, g := range gateAlarmProxies {
		generateObjectsForClass(&sb, parsed, namespace, names, g.class, g.proxy)
	}
	// A GATE MODBUS's objects (Parse keeps them only on a GATE MODBUS), by their kind
	generateModbusObjects(&sb, parsed, namespace, names)

	// Register objects in _registry for lookup (use registerObject for name indexing)
	if config.RegisterObjects {
		sb.WriteString("-- Register objects for event forwarding\n")
		// Thermostats and (event) schedulers too: not auto-exposed, but the Sync list, the
		// subscriptions and dashboards find objects in the registry. So are a GATE Alarm's
		// zones, sections and connections.
		objects := append(parsed.GetExposableObjects(), parsed.GetObjectsByClass(ClassThermostat)...)
		objects = append(objects, parsed.GetObjectsByClass(ClassEventScheduler)...)
		objects = append(objects, parsed.GetObjectsByClass(ClassScheduler)...)
		for _, g := range gateAlarmProxies {
			if !g.class.IsExposable() {
				objects = append(objects, parsed.GetObjectsByClass(g.class)...)
			}
		}
		for _, obj := range parsed.Objects {
			if obj.ModbusKind != "" {
				objects = append(objects, obj)
			}
		}
		for _, obj := range objects {
			objName := names[obj.ID]
			path := fmt.Sprintf("%s.%s", parsed.CLU.ID, obj.ID)
			sb.WriteString(fmt.Sprintf("registerObject(\"%s\", %s.%s)\n", path, namespace, objName))
		}
		sb.WriteString("\n")
	}

	return sb.String()
}

// gateAlarmProxies are the Lua classes of a GATE Alarm's objects
// (pkg/lua/runtime/objects/RemoteGateAlarm.lua), in the order they are written.
var gateAlarmProxies = []struct {
	class ObjectClass
	proxy string
}{
	{ClassGateSatel, "RemoteGateSatel"},
	{ClassGateSatelZone, "RemoteGateSatelZone"},
	{ClassGateSatelInput, "RemoteGateSatelInput"},
	{ClassGateSatelOutput, "RemoteGateSatelOutput"},
	{ClassGateJablotron, "RemoteGateJablotron"},
	{ClassGateJablotronSection, "RemoteGateJablotronSection"},
	{ClassGateJablotronOutput, "RemoteGateJablotronOutput"},
	{ClassGateJablotronDevice, "RemoteGateJablotronDevice"},
}

// modbusProxies are the Lua classes of a GATE MODBUS's objects by kind
// (pkg/lua/runtime/objects/RemoteGateModbus.lua).
var modbusProxies = map[string]string{
	ModbusSensor:       "RemoteGateModbusSensor",
	ModbusBinarySensor: "RemoteGateModbusBinarySensor",
	ModbusSwitch:       "RemoteGateModbusSwitch",
	ModbusNumber:       "RemoteGateModbusNumber",
}

// generateModbusObjects writes a GATE MODBUS's objects: the class by the object's kind, its
// Modbus class as the last argument (the features differ between them).
func generateModbusObjects(sb *strings.Builder, parsed *ParsedOM, namespace string, names map[string]string) {
	first := true
	for _, obj := range parsed.Objects {
		proxy := modbusProxies[obj.ModbusKind]
		if proxy == "" {
			continue
		}
		if first {
			sb.WriteString("-- GATE MODBUS objects\n")
			first = false
		}
		nameArg := "nil"
		if obj.Name != "" {
			nameArg = `"` + luaEscape(obj.Name) + `"`
		}
		fmt.Fprintf(sb, "%s.%s = %s:new(_clu, \"%s\", %s, %d)\n", namespace, names[obj.ID], proxy, obj.ID, nameArg, obj.Class)
	}
	if !first {
		sb.WriteString("\n")
	}
}

func generateObjectsForClass(sb *strings.Builder, parsed *ParsedOM, namespace string, names map[string]string, class ObjectClass, proxyClass string) {
	objects := parsed.GetObjectsByClass(class)
	if len(objects) == 0 {
		return
	}

	sb.WriteString(fmt.Sprintf("-- %s (%d objects)\n", class.String(), len(objects)))
	for _, obj := range objects {
		objName := names[obj.ID]
		// Pass name as 3rd argument to new()
		nameArg := ""
		if obj.Name != "" {
			escapedName := luaEscape(obj.Name)
			nameArg = fmt.Sprintf(`, "%s"`, escapedName)
		}
		sb.WriteString(fmt.Sprintf("%s.%s = %s:new(_clu, \"%s\"%s)\n",
			namespace, objName, proxyClass, obj.ID, nameArg))
		if class == ClassROLLER && !obj.Fv01 {
			// Feature 7 Position; fv01 firmware has none and moves by MoveUp/MoveDown
			fmt.Fprintf(sb, "%s.%s._hasPosition = true\n", namespace, objName)
		}
		if class == ClassROLLER && obj.HasTilt {
			// Feature 8 LamelPosition, execute 9 SetLamelPosition
			fmt.Fprintf(sb, "%s.%s._hasTilt = true\n", namespace, objName)
		}
		if class == ClassZWaveRoller {
			// State feature 2 and no position unless the device's definition says otherwise
			state, position := parsed.ZWaveRoller(obj)
			if state != 2 {
				fmt.Fprintf(sb, "%s.%s.FEATURE_STATE = %d\n", namespace, objName, state)
			}
			if position {
				fmt.Fprintf(sb, "%s.%s._hasPosition = true\n", namespace, objName)
			}
		}
		if class == ClassZWaveDimmer && !parsed.ZWaveDimmerRamp(obj) {
			fmt.Fprintf(sb, "%s.%s._noRamp = true\n", namespace, objName)
		}
		if class == ClassLEDRGB && parsed.HasWhite(obj) {
			// an LED RGBW module: feature 15 WhiteValue, SetWhiteValue
			fmt.Fprintf(sb, "%s.%s._hasWhite = true\n", namespace, objName)
		}
	}
	sb.WriteString("\n")
}

// generatePanelButtons attaches each panel's buttons (same module) by their index.
func generatePanelButtons(sb *strings.Builder, parsed *ParsedOM, namespace string, names map[string]string) {
	buttons := parsed.GetObjectsByClass(ClassPanelBtn)
	for _, panel := range parsed.GetObjectsByClass(ClassPanel) {
		for _, btn := range buttons {
			if btn.ModuleID != "" && btn.ModuleID == panel.ModuleID {
				fmt.Fprintf(sb, "%s.%s:addButton(%d, %s.%s)\n",
					namespace, names[panel.ID], btn.Index, namespace, names[btn.ID])
			}
		}
	}
}

// generateTypedSensorsForClass emits read-only RemoteValueSensor proxies whose Grenton
// type is passed explicitly (so it maps to the right expose type: temperature/humidity/illuminance).
func generateTypedSensorsForClass(sb *strings.Builder, parsed *ParsedOM, namespace string, names map[string]string, class ObjectClass, grentonType string) {
	objects := parsed.GetObjectsByClass(class)
	if len(objects) == 0 {
		return
	}

	sb.WriteString(fmt.Sprintf("-- %s (%d objects)\n", class.String(), len(objects)))
	for _, obj := range objects {
		objName := names[obj.ID]
		nameArg := ""
		if obj.Name != "" {
			escapedName := luaEscape(obj.Name)
			nameArg = fmt.Sprintf(`, "%s"`, escapedName)
		}
		sb.WriteString(fmt.Sprintf("%s.%s = RemoteValueSensor:new(_clu, \"%s\"%s, \"%s\")\n",
			namespace, objName, obj.ID, nameArg, grentonType))
	}
	sb.WriteString("\n")
}

// GenerateLocalProxy generates Lua code that registers existing local CLU objects
// in _registry with human-readable names from om.lua NAME_IO comments.
// Unlike GenerateProxy, it does NOT create new objects (RemoteSwitch, CLU_REMOTE etc.)
// — the objects already exist in Lua, created by LoadCLUData → om.lua → ObjectFactory.
func GenerateLocalProxy(parsed *ParsedOM) string {
	objects := parsed.GetExposableObjects()
	if len(objects) == 0 {
		return ""
	}

	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("-- Local CLU object registration (%s)\n", parsed.CLU.ID))
	sb.WriteString("-- Register existing objects in _registry with human-readable names\n\n")

	for _, obj := range objects {
		// Set _name if NAME_IO comment provided a friendly name
		if obj.Name != "" {
			escapedName := luaEscape(obj.Name)
			sb.WriteString(fmt.Sprintf("%s._name = \"%s\"\n", obj.ID, escapedName))
		}

		// Set _type for ExposedObjects type mapping
		sb.WriteString(fmt.Sprintf("%s._type = \"%s\"\n", obj.ID, obj.Class.String()))

		// Set _registryPath so StateBus events use the correct path format
		path := fmt.Sprintf("%s.%s", parsed.CLU.ID, obj.ID)
		sb.WriteString(fmt.Sprintf("%s._registryPath = \"%s\"\n", obj.ID, path))

		// Register in _registry under CLU.ObjectID path
		sb.WriteString(fmt.Sprintf("registerObject(\"%s\", %s)\n\n", path, obj.ID))
	}

	return sb.String()
}

// GenerateLocalProxyFile parses a/om.lua and saves the local proxy as
// proxy_local.lua in importsDir. LoadProxyFiles will pick it up like any other proxy.
func GenerateLocalProxyFile(cluDataPath string, importsDir string) {
	omPath := filepath.Join(cluDataPath, "om.lua")
	content, err := os.ReadFile(omPath)
	if err != nil {
		return // no om.lua — nothing to register
	}

	parsed, err := Parse(string(content))
	if err != nil {
		log.Printf("[OMPARSER] failed to parse om.lua for local registration: %v", err)
		return
	}

	code := GenerateLocalProxy(parsed)
	if code == "" {
		return // no exposable objects
	}

	// Ensure imports directory exists
	if err := os.MkdirAll(importsDir, 0755); err != nil {
		log.Printf("[OMPARSER] failed to create imports dir: %v", err)
		return
	}

	proxyPath := filepath.Join(importsDir, "proxy_local.lua")
	if err := os.WriteFile(proxyPath, []byte(code), 0644); err != nil {
		log.Printf("[OMPARSER] failed to write proxy_local.lua: %v", err)
		return
	}

	count := len(parsed.GetExposableObjects())
	log.Printf("[OMPARSER] generated proxy_local.lua (%d objects)", count)
}

// reLuaName is a Lua identifier.
var reLuaName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// luaKeywords are Lua 5.1's reserved words, which are no identifiers.
var luaKeywords = map[string]bool{
	"and": true, "break": true, "do": true, "else": true, "elseif": true, "end": true,
	"false": true, "for": true, "function": true, "if": true, "in": true, "local": true,
	"nil": true, "not": true, "or": true, "repeat": true, "return": true, "then": true,
	"true": true, "until": true, "while": true,
}

// runtimeGlobals are the lower-case globals of Lua and of vCLU's runtime: a
// CLU's namespace with one of these names would replace it for every module.
// TestNamespaceIsNoRuntimeGlobal checks the list against the runtime.
var runtimeGlobals = map[string]bool{}

func init() {
	for _, g := range strings.Fields(`after assert bind bit cancel cascade channel clamp click collectgarbage color
		coroutine datetime debug dump emit error every expose getfenv getmetatable gpio inspect io
		ipairs json lerp load loadstring log map math metric module newproxy next o on optional os
		package pairs pcall persist print rawequal rawget rawset require round scene scenes select
		sequence setfenv setmetatable shared string system table tonumber tostring type unpack xml
		xpcall`) {
		runtimeGlobals[g] = true
	}
}

// isLuaName is whether s can stand as a name in Lua code.
func isLuaName(s string) bool {
	return reLuaName.MatchString(s) && !luaKeywords[s]
}

// namespaceOf is the global table of a CLU's objects: its name in lower case,
// or its ID when the name is no Lua name, is the runtime's or starts with _.
func namespaceOf(clu CLUInfo) string {
	ns := strings.ToLower(clu.Name)
	if isLuaName(ns) && !runtimeGlobals[ns] && !strings.HasPrefix(ns, "_") {
		return ns
	}
	return strings.ToLower(clu.ID)
}

// Namespace is the global table the proxy puts the CLU's objects in.
func Namespace(parsed *ParsedOM) string { return namespaceOf(parsed.CLU) }

// Paths are the names Lua code can reach the CLU's objects by: "CLU….<ID>" and
// "CLU….<name>" (the registry), and "<namespace>.<name>" (the proxy's table).
func Paths(parsed *ParsedOM) []string {
	ns := namespaceOf(parsed.CLU)
	names := luaNames(parsed)
	paths := make([]string, 0, 3*len(parsed.Objects))
	for _, obj := range parsed.Objects {
		paths = append(paths, parsed.CLU.ID+"."+obj.ID, ns+"."+names[obj.ID])
		if obj.Name != "" {
			paths = append(paths, parsed.CLU.ID+"."+obj.Name)
		}
	}
	return paths
}

// luaNames are the objects' names in their namespace, by ID: the name from
// om.lua when it is a Lua name no other object of the CLU has, else the ID.
func luaNames(parsed *ParsedOM) map[string]string {
	names := make(map[string]string, len(parsed.Objects))
	taken := make(map[string]bool, len(parsed.Objects))
	for _, obj := range parsed.Objects {
		taken[obj.ID] = true
	}
	for _, obj := range parsed.Objects {
		name := obj.ID
		if obj.Name != "" && !strings.HasPrefix(obj.Name, "x") {
			n := strings.NewReplacer("-", "_", " ", "_").Replace(obj.Name)
			// om.lua comes from an upload: a name that is no identifier would be code
			if isLuaName(n) && !taken[n] {
				name = n
			}
		}
		taken[name] = true
		names[obj.ID] = name
	}
	return names
}

// luaEscape makes s the contents of a double-quoted Lua string.
func luaEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(&b, "\\%03d", c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func generateBaseClasses() string {
	return lua.BaseClasses()
}

func generateRegistry() string {
	return lua.Registry()
}

func generateHelpers() string {
	return lua.Helpers
}
