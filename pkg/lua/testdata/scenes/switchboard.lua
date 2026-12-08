-- Rozdzielnica: pkg/scene/testdata/fixtures/switchboard.json drawn with Draw.
-- Written by gen.go from the fixture; dashboard_scene_fixtures_test.go compares what it builds with it.
return function(s)
    s:size(420, 380)
    s:bg("#bfc6cc")
    s:i18n{ en = {
        ["30 mA · typ A"] = "30 mA · type A",
        ["Kontrolki faz"] = "Phase indicators",
        ["Licznik energii"] = "Energy meter",
        ["Obwód 1, Oświetlenie parter"] = "Circuit 1, Ground floor lights",
        ["Obwód 10, Rolety"] = "Circuit 10, Blinds",
        ["Obwód 11, Brama"] = "Circuit 11, Gate",
        ["Obwód 12, Pompa ciepła"] = "Circuit 12, Heat pump",
        ["Obwód 13, Rekuperator"] = "Circuit 13, Heat recovery unit",
        ["Obwód 14, Garaż"] = "Circuit 14, Garage",
        ["Obwód 2, Oświetlenie piętro"] = "Circuit 2, First floor lights",
        ["Obwód 3, Gniazda salon"] = "Circuit 3, Living room sockets",
        ["Obwód 4, Gniazda kuchnia"] = "Circuit 4, Kitchen sockets",
        ["Obwód 5, Płyta indukcyjna"] = "Circuit 5, Induction hob",
        ["Obwód 6, Piekarnik"] = "Circuit 6, Oven",
        ["Obwód 7, Zmywarka"] = "Circuit 7, Dishwasher",
        ["Obwód 8, Pralka"] = "Circuit 8, Washing machine",
        ["Obwód 9, Łazienka"] = "Circuit 9, Bathroom",
        ["Ochronnik przepięć"] = "Surge protector",
        ["Rozłącznik główny"] = "Main switch",
        ["Stycznik KM1"] = "Contactor KM1",
        ["Wyjście Q1"] = "Output Q1",
        ["Wyjście Q10"] = "Output Q10",
        ["Wyjście Q11"] = "Output Q11",
        ["Wyjście Q12"] = "Output Q12",
        ["Wyjście Q2"] = "Output Q2",
        ["Wyjście Q3"] = "Output Q3",
        ["Wyjście Q4"] = "Output Q4",
        ["Wyjście Q5"] = "Output Q5",
        ["Wyjście Q6"] = "Output Q6",
        ["Wyjście Q7"] = "Output Q7",
        ["Wyjście Q8"] = "Output Q8",
        ["Wyjście Q9"] = "Output Q9",
        ["Wyłącznik różnicowoprądowy RCD 1"] = "Residual current device RCD 1",
        ["Wyłącznik różnicowoprądowy RCD 2"] = "Residual current device RCD 2",
    } }
    do
        local sym = s:symbol("blank")
        sym:rect{ x = 0.5, y = -42, w = 21, h = 84, r = 2.5, fill = "#e3e7ea", stroke = "#8d969e", sw = 0.6 }
        sym:path{ d = "M6 -22 H16 M6 -16 H16 M6 -10 H16 M6 10 H16 M6 16 H16 M6 22 H16", stroke = "#c3cad1", sw = 1.2, cap = "round" }
    end
    do
        local sym = s:symbol("contactor")
        sym:rect{ x = 0.5, y = -42, w = 43, h = 84, r = 2.5, fill = { linear = { 0, -42, 0, 42 }, stops = { { 0, "#f3f5f7" }, { 1, "#cdd3d9" } } }, stroke = "#8d969e", sw = 0.6, tap = { action = "output", arg = { p = "v" }, label = "Stycznik KM1", state = Draw.bind("$v") } }
        sym:ellipse{ cx = 11, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 -35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 11, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 33, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M31.4 -35 H34.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 33, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M31.4 35 H34.6", stroke = "#6b747d", sw = 0.7 }
        sym:text{ x = 22, y = -25, text = { p = "label" }, size = 7, weight = 700, fill = "#3a4654" }
        sym:rect{ x = 12, y = -14, w = 20, h = 12, r = 1.5, fill = Draw.bind("$v", { map = { [false] = "#5b646d", [true] = "#27c2a8" }, tween = 150 }), stroke = "#6b747d", sw = 0.5 }
        sym:text{ x = 22, y = -8, text = Draw.bind("$v", { map = { [false] = "0", [true] = "I" } }), size = 7, weight = 700, fill = "#ffffff" }
        sym:text{ x = 22, y = 9, text = "A1  A2", size = 5.5, fill = "#3a4654" }
    end
    do
        local sym = s:symbol("fr")
        sym:rect{ x = 0.5, y = -42, w = 65, h = 84, r = 2.5, fill = { linear = { 0, -42, 0, 42 }, stops = { { 0, "#f3f5f7" }, { 1, "#cdd3d9" } } }, stroke = "#8d969e", sw = 0.6, tap = { action = "info", arg = "Rozłącznik główny FR 63 A: tylko podgląd, zdalnie się nie przełącza", label = "Rozłącznik główny" } }
        sym:ellipse{ cx = 11, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 -35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 11, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 33, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M31.4 -35 H34.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 33, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M31.4 35 H34.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 55, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M53.4 -35 H56.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 55, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M53.4 35 H56.6", stroke = "#6b747d", sw = 0.7 }
        sym:text{ x = 33, y = -25, text = "FR 63 A", size = 7, weight = 700, fill = "#3a4654" }
        sym:rect{ x = 14, y = -10, w = 38, h = 26, r = 2, fill = "#3a4654" }
        sym:rect{ x = 15, y = Draw.bind("main", { map = { [false] = 4, [true] = -9 }, tween = 250 }), w = 36, h = 11, r = 1.5, fill = "#d9343c" }
        sym:text{ x = 8, y = 9, text = "0", size = 6, fill = "#3a4654" }
        sym:text{ x = 58, y = -5, text = "I", size = 6, fill = "#3a4654" }
    end
    do
        local sym = s:symbol("mcb")
        sym:rect{ x = 0.5, y = -42, w = 21, h = 84, r = 2.5, fill = { linear = { 0, -42, 0, 42 }, stops = { { 0, "#f3f5f7" }, { 1, "#cdd3d9" } } }, stroke = "#8d969e", sw = 0.6, tap = { action = "circuit", arg = { p = "num" }, label = { p = "name" } } }
        sym:ellipse{ cx = 11, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 -35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 11, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:text{ x = 11, y = -24, text = { p = "rating" }, size = 6.5, weight = 700, fill = "#3a4654" }
        sym:rect{ x = 6, y = -18.5, w = 10, h = 5, r = 1, fill = Draw.bind("$state", { map = { [false] = "#2fae5f", [true] = "#d9343c" } }) }
        sym:rect{ x = 6.5, y = -10, w = 9, h = 26, r = 2, fill = "#3a4654" }
        sym:rect{ x = 7.5, y = Draw.bind("$state", { map = { [false] = 4, [true] = -9 }, tween = 250 }), w = 7, h = 11, r = 1.5, fill = "#3f73b0" }
        sym:text{ x = 11, y = 24, text = { p = "num" }, size = 7, weight = 700, fill = "#3a4654" }
    end
    do
        local sym = s:symbol("meter")
        sym:rect{ x = 0.5, y = -42, w = 87, h = 84, r = 2.5, fill = { linear = { 0, -42, 0, 42 }, stops = { { 0, "#e9ecef" }, { 1, "#c3cad1" } } }, stroke = "#8d969e", sw = 0.6, tap = { action = "info", arg = "Licznik energii: odczyt z vclu", label = "Licznik energii" } }
        sym:ellipse{ cx = 11, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 -35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 11, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 33, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M31.4 -35 H34.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 33, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M31.4 35 H34.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 55, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M53.4 -35 H56.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 55, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M53.4 35 H56.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 77, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M75.4 -35 H78.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 77, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M75.4 35 H78.6", stroke = "#6b747d", sw = 0.7 }
        sym:rect{ x = 8, y = -27, w = 72, h = 22, r = 2, fill = "#1d3b30", stroke = "#0f241c", sw = 0.8 }
        sym:text{ x = 12, y = -22, text = "kWh", size = 5, align = "left", fill = "#7cf2b4" }
        sym:text{ x = 77, y = -14, text = Draw.bind("kwh", { format = "%.3f" }), size = 10, align = "right", mono = true, fill = "#7cf2b4" }
        sym:text{ x = 44, y = 5, text = Draw.bind("kw", { format = "%.2f kW" }), size = 7, weight = 600, fill = "#3a4654" }
        sym:text{ x = 70, y = 16, text = "imp", size = 5, align = "right", fill = "#3a4654" }
        sym:group{ x = 76, y = 16, behave = { type = "pulse", opacity = { 1, 0.1 }, period = Draw.bind("kw", { range = { 0, 8 }, to = { 2, 0.3 } }), when = Draw.bind("kw", { range = { 0, 0.05 }, to = { 0, 1 } }) } }
            :ellipse{ rx = 2.2, ry = 2.2, fill = "#ff4d4d" }
    end
    do
        local sym = s:symbol("phases")
        sym:rect{ x = 0.5, y = -42, w = 43, h = 84, r = 2.5, fill = { linear = { 0, -42, 0, 42 }, stops = { { 0, "#f3f5f7" }, { 1, "#cdd3d9" } } }, stroke = "#8d969e", sw = 0.6, tap = { action = "info", arg = "Kontrolki faz L1, L2, L3", label = "Kontrolki faz" } }
        sym:ellipse{ cx = 11, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 -35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 11, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 33, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M31.4 -35 H34.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 33, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M31.4 35 H34.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 9, cy = -6, rx = 7, ry = 7, fill = { radial = { 9, -6, 7 }, stops = { { 0, "#ff4d4d77" }, { 1, "#ff4d4d00" } } }, show = Draw.bind("L1") }
        sym:ellipse{ cx = 9, cy = -6, rx = 4, ry = 4, fill = Draw.bind("L1", { map = { [false] = "#5b2a2f", [true] = "#ff4d4d" }, tween = 200 }), stroke = "#6b747d", sw = 0.5 }
        sym:text{ x = 9, y = 7, text = "L1", size = 5.5, fill = "#3a4654" }
        sym:ellipse{ cx = 22, cy = -6, rx = 7, ry = 7, fill = { radial = { 22, -6, 7 }, stops = { { 0, "#ff4d4d77" }, { 1, "#ff4d4d00" } } }, show = Draw.bind("L2") }
        sym:ellipse{ cx = 22, cy = -6, rx = 4, ry = 4, fill = Draw.bind("L2", { map = { [false] = "#5b2a2f", [true] = "#ff4d4d" }, tween = 200 }), stroke = "#6b747d", sw = 0.5 }
        sym:text{ x = 22, y = 7, text = "L2", size = 5.5, fill = "#3a4654" }
        sym:ellipse{ cx = 35, cy = -6, rx = 7, ry = 7, fill = { radial = { 35, -6, 7 }, stops = { { 0, "#ff4d4d77" }, { 1, "#ff4d4d00" } } }, show = Draw.bind("L3") }
        sym:ellipse{ cx = 35, cy = -6, rx = 4, ry = 4, fill = Draw.bind("L3", { map = { [false] = "#5b2a2f", [true] = "#ff4d4d" }, tween = 200 }), stroke = "#6b747d", sw = 0.5 }
        sym:text{ x = 35, y = 7, text = "L3", size = 5.5, fill = "#3a4654" }
    end
    do
        local sym = s:symbol("rcd")
        sym:rect{ x = 0.5, y = -42, w = 87, h = 84, r = 2.5, fill = { linear = { 0, -42, 0, 42 }, stops = { { 0, "#f3f5f7" }, { 1, "#cdd3d9" } } }, stroke = "#8d969e", sw = 0.6, tap = { action = "info", arg = { p = "info" }, label = { p = "name" } } }
        sym:ellipse{ cx = 11, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 -35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 11, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 33, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M31.4 -35 H34.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 33, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M31.4 35 H34.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 55, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M53.4 -35 H56.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 55, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M53.4 35 H56.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 77, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M75.4 -35 H78.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 77, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M75.4 35 H78.6", stroke = "#6b747d", sw = 0.7 }
        sym:text{ x = 31, y = -25, text = "RCD 40 A", size = 7, weight = 700, fill = "#3a4654" }
        sym:rect{ x = 24, y = -18.5, w = 14, h = 5, r = 1, fill = Draw.bind("$state", { map = { [false] = "#2fae5f", [true] = "#d9343c" } }) }
        sym:rect{ x = 20, y = -10, w = 22, h = 26, r = 2, fill = "#3a4654" }
        sym:rect{ x = 21, y = Draw.bind("$state", { map = { [false] = 4, [true] = -9 }, tween = 250 }), w = 20, h = 11, r = 1.5, fill = "#3f73b0" }
        sym:text{ x = 31, y = 23, text = "30 mA · typ A", size = 5.5, fill = "#3a4654" }
        sym:rect{ x = 60, y = -12, w = 14, h = 12, r = 2, fill = "#f2c94c", stroke = "#b8902a", sw = 0.5 }
        sym:text{ x = 67, y = -5.5, text = "T", size = 7, weight = 700, fill = "#5a4410" }
        sym:text{ x = 67, y = 12, text = { p = "label" }, size = 6, weight = 700, fill = "#3a4654" }
    end
    do
        local sym = s:symbol("relay")
        sym:rect{ x = 0.5, y = -42, w = 65, h = 84, r = 2.5, fill = { linear = { 0, -42, 0, 42 }, stops = { { 0, "#3a4249" }, { 1, "#262c31" } } }, stroke = "#15191c", sw = 0.6 }
        sym:ellipse{ cx = 11, cy = -35, rx = 2.6, ry = 2.6, fill = "#8d969e", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 -35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 11, cy = 35, rx = 2.6, ry = 2.6, fill = "#8d969e", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 33, cy = -35, rx = 2.6, ry = 2.6, fill = "#8d969e", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M31.4 -35 H34.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 33, cy = 35, rx = 2.6, ry = 2.6, fill = "#8d969e", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M31.4 35 H34.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 55, cy = -35, rx = 2.6, ry = 2.6, fill = "#8d969e", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M53.4 -35 H56.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 55, cy = 35, rx = 2.6, ry = 2.6, fill = "#8d969e", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M53.4 35 H56.6", stroke = "#6b747d", sw = 0.7 }
        sym:text{ x = 33, y = -25, text = "OUT 4×", size = 7, weight = 700, fill = "#e6edf3" }
        sym:ellipse{ cx = 12, cy = -8, rx = 7, ry = 7, fill = { radial = { 12, -8, 7 }, stops = { { 0, "#27c2a877" }, { 1, "#27c2a800" } } }, show = Draw.bind("$o1") }
        sym:ellipse{ cx = 12, cy = -8, rx = 3.5, ry = 3.5, fill = Draw.bind("$o1", { map = { [false] = "#14181b", [true] = "#27c2a8" }, tween = 150 }), stroke = "#0c0f11", sw = 0.5 }
        sym:text{ x = 12, y = 3, text = "1", size = 5.5, fill = "#9da7b3" }
        sym:rect{ x = 5, y = -17, w = 14, h = 26, fill = "#00000000", tap = { action = "output", arg = { p = "o1" }, label = { p = "n1" }, state = Draw.bind("$o1") } }
        sym:ellipse{ cx = 26, cy = -8, rx = 7, ry = 7, fill = { radial = { 26, -8, 7 }, stops = { { 0, "#27c2a877" }, { 1, "#27c2a800" } } }, show = Draw.bind("$o2") }
        sym:ellipse{ cx = 26, cy = -8, rx = 3.5, ry = 3.5, fill = Draw.bind("$o2", { map = { [false] = "#14181b", [true] = "#27c2a8" }, tween = 150 }), stroke = "#0c0f11", sw = 0.5 }
        sym:text{ x = 26, y = 3, text = "2", size = 5.5, fill = "#9da7b3" }
        sym:rect{ x = 19, y = -17, w = 14, h = 26, fill = "#00000000", tap = { action = "output", arg = { p = "o2" }, label = { p = "n2" }, state = Draw.bind("$o2") } }
        sym:ellipse{ cx = 40, cy = -8, rx = 7, ry = 7, fill = { radial = { 40, -8, 7 }, stops = { { 0, "#27c2a877" }, { 1, "#27c2a800" } } }, show = Draw.bind("$o3") }
        sym:ellipse{ cx = 40, cy = -8, rx = 3.5, ry = 3.5, fill = Draw.bind("$o3", { map = { [false] = "#14181b", [true] = "#27c2a8" }, tween = 150 }), stroke = "#0c0f11", sw = 0.5 }
        sym:text{ x = 40, y = 3, text = "3", size = 5.5, fill = "#9da7b3" }
        sym:rect{ x = 33, y = -17, w = 14, h = 26, fill = "#00000000", tap = { action = "output", arg = { p = "o3" }, label = { p = "n3" }, state = Draw.bind("$o3") } }
        sym:ellipse{ cx = 54, cy = -8, rx = 7, ry = 7, fill = { radial = { 54, -8, 7 }, stops = { { 0, "#27c2a877" }, { 1, "#27c2a800" } } }, show = Draw.bind("$o4") }
        sym:ellipse{ cx = 54, cy = -8, rx = 3.5, ry = 3.5, fill = Draw.bind("$o4", { map = { [false] = "#14181b", [true] = "#27c2a8" }, tween = 150 }), stroke = "#0c0f11", sw = 0.5 }
        sym:text{ x = 54, y = 3, text = "4", size = 5.5, fill = "#9da7b3" }
        sym:rect{ x = 47, y = -17, w = 14, h = 26, fill = "#00000000", tap = { action = "output", arg = { p = "o4" }, label = { p = "n4" }, state = Draw.bind("$o4") } }
        sym:text{ x = 33, y = 21, text = { p = "name" }, size = 5.5, fill = "#9da7b3" }
    end
    do
        local sym = s:symbol("spd")
        sym:rect{ x = 0.5, y = -42, w = 87, h = 84, r = 2.5, fill = { linear = { 0, -42, 0, 42 }, stops = { { 0, "#f3f5f7" }, { 1, "#cdd3d9" } } }, stroke = "#8d969e", sw = 0.6, tap = { action = "info", arg = "Ochronnik przepięć T1+T2: okienka zielone, wkładki sprawne", label = "Ochronnik przepięć" } }
        sym:ellipse{ cx = 11, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 -35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 11, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M9.4 35 H12.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 33, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M31.4 -35 H34.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 33, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M31.4 35 H34.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 55, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M53.4 -35 H56.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 55, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M53.4 35 H56.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 77, cy = -35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M75.4 -35 H78.6", stroke = "#6b747d", sw = 0.7 }
        sym:ellipse{ cx = 77, cy = 35, rx = 2.6, ry = 2.6, fill = "#c3cad1", stroke = "#6b747d", sw = 0.5 }
        sym:path{ d = "M75.4 35 H78.6", stroke = "#6b747d", sw = 0.7 }
        sym:text{ x = 44, y = -25, text = "SPD T1+T2", size = 7, weight = 700, fill = "#3a4654" }
        sym:rect{ x = 9, y = -12, w = 12, h = 12, r = 1.5, fill = Draw.bind("spd_ok", { map = { [false] = "#d9343c", [true] = "#2fae5f" }, tween = 300 }) }
        sym:text{ x = 15, y = 8, text = "L1", size = 5.5, fill = "#3a4654" }
        sym:rect{ x = 29, y = -12, w = 12, h = 12, r = 1.5, fill = Draw.bind("spd_ok", { map = { [false] = "#d9343c", [true] = "#2fae5f" }, tween = 300 }) }
        sym:text{ x = 35, y = 8, text = "L2", size = 5.5, fill = "#3a4654" }
        sym:rect{ x = 49, y = -12, w = 12, h = 12, r = 1.5, fill = Draw.bind("spd_ok", { map = { [false] = "#d9343c", [true] = "#2fae5f" }, tween = 300 }) }
        sym:text{ x = 55, y = 8, text = "L3", size = 5.5, fill = "#3a4654" }
        sym:rect{ x = 69, y = -12, w = 12, h = 12, r = 1.5, fill = Draw.bind("spd_ok", { map = { [false] = "#d9343c", [true] = "#2fae5f" }, tween = 300 }) }
        sym:text{ x = 75, y = 8, text = "N", size = 5.5, fill = "#3a4654" }
    end
    s:rect{ w = 420, h = 380, r = 14, fill = { linear = { 0, 0, 0, 380 }, stops = { { 0, "#d5dbe0" }, { 1, "#bfc6cc" } } } }
    s:rect{ x = 12, y = 12, w = 396, h = 356, r = 8, fill = "#aeb6bd" }
    s:rect{ x = 16, y = 61, w = 388, h = 18, r = 1, fill = { linear = { 0, 61, 0, 79 }, stops = { { 0, "#e3e7ea" }, { 1, "#8f98a0" } } } }
    s:path{ d = "M20 70 H400", stroke = "#7b848c", sw = 2, dash = { 6, 6 } }
    s:rect{ x = 16, y = 181, w = 388, h = 18, r = 1, fill = { linear = { 0, 181, 0, 199 }, stops = { { 0, "#e3e7ea" }, { 1, "#8f98a0" } } } }
    s:path{ d = "M20 190 H400", stroke = "#7b848c", sw = 2, dash = { 6, 6 } }
    s:rect{ x = 16, y = 301, w = 388, h = 18, r = 1, fill = { linear = { 0, 301, 0, 319 }, stops = { { 0, "#e3e7ea" }, { 1, "#8f98a0" } } } }
    s:path{ d = "M20 310 H400", stroke = "#7b848c", sw = 2, dash = { 6, 6 } }
    s:rect{ x = 16, y = 117, w = 388, h = 26, r = 2, fill = "#959ea6" }
    s:path{ d = "M20 130 H400", stroke = "#7b848c", sw = 8, dash = { 3, 7 } }
    s:rect{ x = 16, y = 237, w = 388, h = 26, r = 2, fill = "#959ea6" }
    s:path{ d = "M20 250 H400", stroke = "#7b848c", sw = 8, dash = { 3, 7 } }
    s:use{ symbol = "fr", x = 23, y = 70 }
    s:use{ symbol = "spd", x = 89, y = 70 }
    s:use{ symbol = "phases", x = 177, y = 70 }
    s:use{ symbol = "meter", x = 221, y = 70 }
    s:use{ symbol = "rcd", x = 309, y = 70, params = { name = "Wyłącznik różnicowoprądowy RCD 1", label = "RCD 1", state = "rcd1", info = "Różnicówka 1: oświetlenie i gniazda pokoi" } }
    s:use{ symbol = "rcd", x = 23, y = 190, params = { name = "Wyłącznik różnicowoprądowy RCD 2", label = "RCD 2", state = "rcd2", info = "Różnicówka 2: kuchnia i łazienka" } }
    s:use{ symbol = "mcb", x = 111, y = 190, params = { name = "Obwód 1, Oświetlenie parter", state = "mcb1", num = 1, rating = "B10" } }
    s:use{ symbol = "mcb", x = 133, y = 190, params = { name = "Obwód 2, Oświetlenie piętro", state = "mcb2", num = 2, rating = "B10" } }
    s:use{ symbol = "mcb", x = 155, y = 190, params = { name = "Obwód 3, Gniazda salon", state = "mcb3", num = 3, rating = "B16" } }
    s:use{ symbol = "mcb", x = 177, y = 190, params = { name = "Obwód 4, Gniazda kuchnia", state = "mcb4", num = 4, rating = "B16" } }
    s:use{ symbol = "mcb", x = 199, y = 190, params = { name = "Obwód 5, Płyta indukcyjna", state = "mcb5", num = 5, rating = "B20" } }
    s:use{ symbol = "mcb", x = 221, y = 190, params = { name = "Obwód 6, Piekarnik", state = "mcb6", num = 6, rating = "B16" } }
    s:use{ symbol = "mcb", x = 243, y = 190, params = { name = "Obwód 7, Zmywarka", state = "mcb7", num = 7, rating = "B16" } }
    s:use{ symbol = "mcb", x = 265, y = 190, params = { name = "Obwód 8, Pralka", state = "mcb8", num = 8, rating = "B16" } }
    s:use{ symbol = "contactor", x = 287, y = 190, params = { label = "KM1", v = "km1" } }
    s:use{ symbol = "blank", x = 331, y = 190 }
    s:use{ symbol = "blank", x = 353, y = 190 }
    s:use{ symbol = "blank", x = 375, y = 190 }
    s:use{ symbol = "relay", x = 23, y = 310, params = { name = "Q1–Q4", n1 = "Wyjście Q1", n2 = "Wyjście Q2", n3 = "Wyjście Q3", n4 = "Wyjście Q4", o1 = "q1", o2 = "q2", o3 = "q3", o4 = "q4" } }
    s:use{ symbol = "relay", x = 89, y = 310, params = { name = "Q5–Q8", n1 = "Wyjście Q5", n2 = "Wyjście Q6", n3 = "Wyjście Q7", n4 = "Wyjście Q8", o1 = "q5", o2 = "q6", o3 = "q7", o4 = "q8" } }
    s:use{ symbol = "relay", x = 155, y = 310, params = { name = "Q9–Q12", n1 = "Wyjście Q9", n2 = "Wyjście Q10", n3 = "Wyjście Q11", n4 = "Wyjście Q12", o1 = "q9", o2 = "q10", o3 = "q11", o4 = "q12" } }
    s:use{ symbol = "mcb", x = 221, y = 310, params = { name = "Obwód 9, Łazienka", state = "mcb9", num = 9, rating = "B16" } }
    s:use{ symbol = "mcb", x = 243, y = 310, params = { name = "Obwód 10, Rolety", state = "mcb10", num = 10, rating = "B16" } }
    s:use{ symbol = "mcb", x = 265, y = 310, params = { name = "Obwód 11, Brama", state = "mcb11", num = 11, rating = "B16" } }
    s:use{ symbol = "mcb", x = 287, y = 310, params = { name = "Obwód 12, Pompa ciepła", state = "mcb12", num = 12, rating = "B16" } }
    s:use{ symbol = "mcb", x = 309, y = 310, params = { name = "Obwód 13, Rekuperator", state = "mcb13", num = 13, rating = "B16" } }
    s:use{ symbol = "mcb", x = 331, y = 310, params = { name = "Obwód 14, Garaż", state = "mcb14", num = 14, rating = "B16" } }
    s:use{ symbol = "blank", x = 353, y = 310 }
    s:use{ symbol = "blank", x = 375, y = 310 }
end
