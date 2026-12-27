package controller

import (
	"fmt"
	"strings"
)

// tile is how a function shows on a dashboard: icon, unit, decimals.
type tile struct {
	icon, unit string
	decimals   int
}

var tiles = map[string]tile{
	KindSwitch: {icon: "plug"}, KindLight: {icon: "lightbulb"}, KindDimmer: {icon: "lightbulb"},
	KindContact: {icon: "door-open"}, KindMotion: {icon: "person-walking"},
	KindTemperature: {"thermometer-half", "°C", 1}, KindHumidity: {"droplet", "%", 0},
	KindIlluminance: {"sun", "lx", 0}, KindPower: {"lightning", "W", 1}, KindEnergy: {"lightning-charge", "kWh", 2},
}

// LuaSnippet is a short Lua module for d, from its real objects: the object, a reaction to it,
// a command and a dashboard tile. Its comments and texts are Polish, as the panel's users write.
func LuaSnippet(d DeviceStatus) string {
	var main *Function
	extra := map[string]Function{} // power, energy: the first of each
	for i := range d.Functions {
		f := d.Functions[i]
		if f.Key == "" {
			main = &d.Functions[i]
		} else if _, ok := extra[f.Kind]; !ok && (f.Kind == KindPower || f.Kind == KindEnergy) {
			extra[f.Kind] = f
		}
	}
	if main == nil {
		return ""
	}
	name := luaQuote(d.Name)
	// the name opening a log message: Logger formats it only when arguments follow
	plainName := strings.TrimSuffix(luaQuote(d.Name), `"`)
	fmtName := strings.TrimSuffix(luaQuote(strings.ReplaceAll(d.Name, "%", "%%")), `"`)
	var b strings.Builder
	line := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }

	line("-- %s (matter.%s)", oneLine(d.Name), d.ID)
	line("local dev = Matter.device(%s)", luaQuote(d.ID))
	power, hasPower := extra[KindPower]
	energy, hasEnergy := extra[KindEnergy]
	if hasPower {
		line("local power = Matter.device(%s)", luaQuote(d.ID+"."+power.Key))
	}
	if hasEnergy {
		line("local energy = Matter.device(%s)", luaQuote(d.ID+"."+energy.Key))
	}
	line("")

	switchable := main.Kind == KindSwitch || main.Kind == KindLight || main.Kind == KindDimmer
	switch {
	case hasPower && switchable:
		line("-- moc spadła poniżej 5 W: urządzenie skończyło, wyłącz zasilanie")
		line("power:onChange(function(w, old)")
		line("    if (old or 0) >= 5 and (w or 0) < 5 then")
		line("        Logger:info(%s: koniec pracy\")", plainName)
		line("        dev:switchOff()")
		line("    end")
		line("end)")
	case main.Kind == KindDimmer:
		line("dev:onChange(function(v)")
		line("    Logger:info(%s: %%d %%%%\", math.floor((v or 0) * 100))", fmtName)
		line("end)")
	case switchable:
		line("dev:onChange(function(v)")
		line("    Logger:info(%s: %%s\", v == 1 and \"włączone\" or \"wyłączone\")", fmtName)
		line("end)")
	case main.Kind == KindContact || main.Kind == KindMotion:
		what := map[string]string{KindContact: "otwarte", KindMotion: "ruch"}[main.Kind]
		line("dev:onChange(function(v)")
		line("    if v == 1 then Logger:info(%s: %s\") end", plainName, what)
		line("end)")
	default:
		line("dev:onChange(function(v)")
		line("    Logger:info(%s: %%s %s\", tostring(v))", fmtName, strings.ReplaceAll(tiles[main.Kind].unit, "%", "%%"))
		line("end)")
	}
	line("")

	section := d.Area
	if section == "" {
		section = d.Name
	}
	line("Dashboard.new(%s)", luaQuote("matter_"+d.ID))
	line("    :name(%s)", name)
	line("    :section(%s, %s)", luaQuote(section), luaQuote(tiles[main.Kind].icon))
	icon := luaQuote(tiles[main.Kind].icon)
	switch main.Kind {
	case KindSwitch, KindLight:
		line("    :toggle(\"dev\", %s, %s, function() return dev:getValue() end,", name, icon)
		line("        function(on) if on then dev:switchOn() else dev:switchOff() end end)")
	case KindDimmer:
		line("    :dimmer(\"dev\", %s, %s, {", name, icon)
		line("        get = function() return (dev:getValue() or 0) * 100 end,")
		line("        set = function(v) dev:setBrightness(v) end,")
		line("        switchOn = function() dev:switchOn() end,")
		line("        switchOff = function() dev:switchOff() end })")
	case KindContact:
		line("    :status(\"dev\", %s, %s, function() return dev:getValue() == 1 and \"otwarte\" or \"zamknięte\" end)", name, icon)
	case KindMotion:
		line("    :status(\"dev\", %s, %s, function() return dev:getValue() == 1 and \"ruch\" or \"brak ruchu\" end)", name, icon)
	default:
		statusLine("dev", name, "dev", tiles[main.Kind], line)
	}
	if hasPower {
		statusLine("power", `"Moc"`, "power", tiles[KindPower], line)
	}
	if hasEnergy {
		statusLine("energy", `"Energia"`, "energy", tiles[KindEnergy], line)
	}
	line("    :build()")
	return b.String()
}

func statusLine(id, label, obj string, t tile, line func(string, ...any)) {
	line("    :status(%s, %s, %s, function() return %s:getValue() end, %s, { decimals = %d })",
		luaQuote(id), label, luaQuote(t.icon), obj, luaQuote(t.unit), t.decimals)
}

// luaQuote is s as a Lua string literal.
func luaQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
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
	b.WriteByte('"')
	return b.String()
}

// oneLine keeps a name in a comment on its line.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}
