-- Przyciski z animacją: pkg/scene/testdata/fixtures/animated.json drawn with Draw.
-- Written by gen.go from the fixture; dashboard_scene_fixtures_test.go compares what it builds with it.
return function(s)
    s:size(400, 170)
    s:i18n{ en = {
        ["Alarm"] = "Alarm",
        ["Alarm, rozbrojony"] = "Alarm, disarmed",
        ["Alarm, uzbrojony"] = "Alarm, armed",
        ["Brama garażowa: otwarta"] = "Garage door: open",
        ["Brama garażowa: otwiera się"] = "Garage door: opening",
        ["Brama garażowa: zamknięta"] = "Garage door: closed",
        ["Brama garażowa: zamyka się"] = "Garage door: closing",
        ["Garaż"] = "Garage",
        ["Ogrzewanie"] = "Heating",
        ["Ogrzewanie, wyłączone"] = "Heating, off",
        ["Ogrzewanie, włączone"] = "Heating, on",
        ["Otwarta"] = "Open",
        ["Otwiera się…"] = "Opening…",
        ["Podlewanie"] = "Watering",
        ["Podlewanie, wyłączone"] = "Watering, off",
        ["Podlewanie, włączone"] = "Watering, on",
        ["Rozbrojony"] = "Disarmed",
        ["Strefa 2 · 12 min"] = "Zone 2 · 12 min",
        ["Uzbrojony"] = "Armed",
        ["Wyłączone"] = "Off",
        ["Zamknięta"] = "Closed",
        ["Zamyka się…"] = "Closing…",
    } }
    do
        local g = s:group{ x = 55, y = 85, press = 0.95, tap = { action = "arm", label = Draw.bind("armed", { map = { [false] = "Alarm, rozbrojony", [true] = "Alarm, uzbrojony" } }), state = Draw.bind("armed"), area = { -43, -75, 86, 150 } } }
        g:rect{ x = -43, y = -75, w = 86, h = 150, r = 14, fill = Draw.bind("armed", { map = { [false] = "$surface2", [true] = "$danger/2e" }, tween = 400 }), stroke = "$border", sw = 1 }
        g:group{ y = -22, behave = { type = "pulse", opacity = { 0.9, 0 }, scale = { 1, 1.9 }, mode = "ring", period = 1.8, phase = 0, when = Draw.bind("armed") } }
            :ellipse{ rx = 22, ry = 22, stroke = "$danger", sw = 2 }
        g:group{ y = -22, behave = { type = "pulse", opacity = { 0.9, 0 }, scale = { 1, 1.9 }, mode = "ring", period = 1.8, phase = 0.5, when = Draw.bind("armed") } }
            :ellipse{ rx = 22, ry = 22, stroke = "$danger", sw = 2 }
        g:ellipse{ cy = -22, rx = 22, ry = 22, fill = Draw.bind("armed", { map = { [false] = "$raised", [true] = "$danger" }, tween = 300 }) }
        g:icon{ y = -22, name = "shield", size = 22, fill = Draw.bind("armed", { map = { [false] = "$text2", [true] = "#ffffff" } }) }
        g:text{ y = 42, text = "Alarm", size = 12, weight = 600 }
        g:text{ y = 59, text = Draw.bind("armed", { map = { [false] = "Rozbrojony", [true] = "Uzbrojony" } }), size = 10, fill = "$text2" }
    end
    do
        local g = s:group{ x = 152, y = 85, press = 0.95, tap = { action = "gate", label = Draw.bind("gate_state", { map = { closed = "Brama garażowa: zamknięta", closing = "Brama garażowa: zamyka się", open = "Brama garażowa: otwarta", opening = "Brama garażowa: otwiera się" } }), area = { -43, -75, 86, 150 } } }
        g:rect{ x = -43, y = -75, w = 86, h = 150, r = 14, fill = "$surface2", stroke = "$border", sw = 1 }
        g:rect{ x = -27, y = -56, w = 54, h = 8, r = 2, fill = "$border" }
        g:rect{ x = -25, y = -48, w = 50, h = 46, fill = "$bg" }
        g:rect{ x = -25, y = -48, w = 50, h = Draw.bind("gate_pos", { range = { 0, 100 }, to = { 46, 3 }, tween = 1000 }), fill = { linear = { 0, -48, 0, 0 }, stops = { { 0, "#a9b3bd" }, { 1, "#6b7785" } } } }
        g:group{ y = -25, behave = { type = "emit", from = { 0, 10, 0 }, life = 1.4, rate = Draw.bind("gate_opening", { map = { [false] = 0, [true] = 2.2 } }), vel = { 0, -16 } } }
            :path{ d = "M-6 3 L0 -3 L6 3", stroke = "$accent", sw = 2.2, cap = "round" }
        g:group{ y = -25, behave = { type = "emit", from = { 0, -12, 0 }, life = 1.4, rate = Draw.bind("gate_closing", { map = { [false] = 0, [true] = 2.2 } }), vel = { 0, 16 } } }
            :path{ d = "M-6 -3 L0 3 L6 -3", stroke = "#f2b544", sw = 2.2, cap = "round" }
        g:text{ y = 42, text = "Garaż", size = 12, weight = 600 }
        g:text{ y = 59, text = Draw.bind("gate_state", { map = { closed = "Zamknięta", closing = "Zamyka się…", open = "Otwarta", opening = "Otwiera się…" } }), size = 10, fill = "$text2" }
    end
    do
        local g = s:group{ x = 249, y = 85, press = 0.95, tap = { action = "water", label = Draw.bind("water", { map = { [false] = "Podlewanie, wyłączone", [true] = "Podlewanie, włączone" } }), state = Draw.bind("water"), area = { -43, -75, 86, 150 } } }
        g:rect{ x = -43, y = -75, w = 86, h = 150, r = 14, fill = Draw.bind("water", { map = { [false] = "$surface2", [true] = "#3fa9f526" }, tween = 400 }), stroke = "$border", sw = 1 }
        g:ellipse{ cy = -50, rx = 9, ry = 3, fill = "$text2" }
        g:rect{ x = -3, y = -50, w = 6, h = 9, r = 1.5, fill = "$text2" }
        g:group{ behave = { type = "emit", from = { -24, -46, 48 }, life = 0.9, max = 30, rate = Draw.bind("water", { map = { [false] = 0, [true] = 16 } }), vel = { 0, 52 } } }
            :path{ d = "M0 -4 C2 -1 3 1 0 3 C-3 1 -2 -1 0 -4Z", fill = "#3fa9f5" }
        g:group{ y = 12, behave = { type = "sway", amp = 3, period = 2.4 } }
            :path{ d = "M-32 0 L-28 -16 L-24 0 L-20 -20 L-16 0 L-12 -14 L-8 0 L-4 -22 L0 0 L4 -15 L8 0 L12 -19 L16 0 L20 -13 L24 0 L28 -18 L32 0Z", fill = Draw.bind("water", { map = { [false] = "#2f8a55", [true] = "#3fcf7a" }, tween = 2000 }) }
        g:text{ y = 42, text = "Podlewanie", size = 12, weight = 600 }
        g:text{ y = 59, text = Draw.bind("water", { map = { [false] = "Wyłączone", [true] = "Strefa 2 · 12 min" } }), size = 10, fill = "$text2" }
    end
    do
        local g = s:group{ x = 346, y = 85, press = 0.95, tap = { action = "heat", label = Draw.bind("heat", { map = { [false] = "Ogrzewanie, wyłączone", [true] = "Ogrzewanie, włączone" } }), state = Draw.bind("heat"), area = { -43, -75, 86, 150 } } }
        g:rect{ x = -43, y = -75, w = 86, h = 150, r = 14, fill = Draw.bind("heat", { map = { [false] = "$surface2", [true] = "$warn/26" }, tween = 400 }), stroke = "$border", sw = 1 }
        g:group{ y = 2, behave = { { type = "sway", amp = Draw.bind("heat", { map = { [false] = 0, [true] = 4 } }), period = 0.7 }, { type = "pulse", scale = { 1, 1.07 }, period = 0.9, when = Draw.bind("heat") } } }
            :path{ d = "M0 -52 C6 -40 18 -34 16 -20 C15 -8 6 0 0 0 C-6 0 -15 -6 -16 -18 C-17 -28 -8 -32 -6 -42 C-2 -36 -1 -32 0 -28 C2 -36 2 -44 0 -52Z", fill = Draw.bind("heat", { map = { [false] = "$border", [true] = { linear = { 0, -52, 0, 0 }, stops = { { 0, "#ffd36b" }, { 1, "#ff7a45" } } } } }) }
            :path{ d = "M0 -24 C4 -18 7 -14 6 -8 C5 -3 2 0 0 0 C-2 0 -5 -3 -6 -8 C-6 -13 -2 -16 0 -24Z", fill = Draw.bind("heat", { map = { [false] = "$dim", [true] = "#fff1c2" } }) }
        g:text{ y = 42, text = "Ogrzewanie", size = 12, weight = 600 }
        g:text{ y = 59, text = Draw.bind("room_t", { format = "%.1f °C" }), size = 10, fill = "$text2" }
    end
end
