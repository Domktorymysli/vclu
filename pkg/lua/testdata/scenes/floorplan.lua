-- Rzut domu: pkg/scene/testdata/fixtures/floorplan.json drawn with Draw.
-- Written by gen.go from the fixture; dashboard_scene_fixtures_test.go compares what it builds with it.
return function(s)
    s:size(400, 280)
    s:i18n{ en = {
        ["Hol"] = "Hall",
        ["Hol, światło wyłączone"] = "Hall, light off",
        ["Hol, światło włączone"] = "Hall, light on",
        ["Kuchnia"] = "Kitchen",
        ["Kuchnia, światło wyłączone"] = "Kitchen, light off",
        ["Kuchnia, światło włączone"] = "Kitchen, light on",
        ["Salon"] = "Living room",
        ["Salon, światło wyłączone"] = "Living room, light off",
        ["Salon, światło włączone"] = "Living room, light on",
        ["Sypialnia"] = "Bedroom",
        ["Sypialnia, światło wyłączone"] = "Bedroom, light off",
        ["Sypialnia, światło włączone"] = "Bedroom, light on",
        ["ruch"] = "motion",
    } }
    s:rect{ x = 14, y = 14, w = 200, h = 150, fill = "$surface2" }
    s:rect{ x = 14, y = 14, w = 200, h = 150, fill = Draw.bind("t_salon", { range = { 17, 25 }, colors = { "#3fa9f540", "#3fa9f500", "#ff7a4500", "#ff7a4540" } }) }
    s:rect{ x = 214, y = 14, w = 172, h = 110, fill = "$surface2" }
    s:rect{ x = 214, y = 14, w = 172, h = 110, fill = Draw.bind("t_kuchnia", { range = { 17, 25 }, colors = { "#3fa9f540", "#3fa9f500", "#ff7a4500", "#ff7a4540" } }) }
    s:rect{ x = 14, y = 164, w = 200, h = 102, fill = "$surface2" }
    s:rect{ x = 14, y = 164, w = 200, h = 102, fill = Draw.bind("t_sypialnia", { range = { 17, 25 }, colors = { "#3fa9f540", "#3fa9f500", "#ff7a4500", "#ff7a4540" } }) }
    s:rect{ x = 214, y = 124, w = 172, h = 142, fill = "$surface2" }
    s:rect{ x = 214, y = 124, w = 172, h = 142, fill = Draw.bind("t_hol", { range = { 17, 25 }, colors = { "#3fa9f540", "#3fa9f500", "#ff7a4500", "#ff7a4540" } }) }
    s:ellipse{ cx = 114, cy = 70, rx = 70, ry = 70, fill = { radial = { 114, 70, 70 }, stops = { { 0, "#ffd36b70" }, { 1, "#ffd36b00" } } }, opacity = Draw.bind("l_salon", { map = { [false] = 0, [true] = 1 }, tween = 400 }) }
    s:ellipse{ cx = 300, cy = 66, rx = 52, ry = 52, fill = { radial = { 300, 66, 52 }, stops = { { 0, "#ffd36b70" }, { 1, "#ffd36b00" } } }, opacity = Draw.bind("l_kuchnia", { map = { [false] = 0, [true] = 1 }, tween = 400 }) }
    s:ellipse{ cx = 110, cy = 215, rx = 58, ry = 58, fill = { radial = { 110, 215, 58 }, stops = { { 0, "#ffd36b70" }, { 1, "#ffd36b00" } } }, opacity = Draw.bind("l_sypialnia", { map = { [false] = 0, [true] = 1 }, tween = 400 }) }
    s:ellipse{ cx = 300, cy = 192, rx = 55, ry = 55, fill = { radial = { 300, 192, 55 }, stops = { { 0, "#ffd36b70" }, { 1, "#ffd36b00" } } }, opacity = Draw.bind("l_hol", { map = { [false] = 0, [true] = 1 }, tween = 400 }) }
    s:path{ d = "M14 14 H386 V266 H330 M290 266 H14 V14", stroke = "$text2", sw = 6, cap = "round", opacity = 1 }
    s:path{ d = "M214 14 V60 M214 92 V190 M214 222 V266 M14 164 H150 M186 164 H214 M214 124 H300 M340 124 H386", stroke = "$text2", sw = 4, cap = "round", opacity = 1 }
    s:path{ d = "M40 106 h100 v30 h-100 z M40 106 v-6 h100 v6 M230 28 H372 V100 M230 46 H354 V100 M40 186 h80 v62 h-80 z M44 190 h34 v14 h-34 z M82 190 h34 v14 h-34 z M160 186 h40 v70 h-40 z M352 196 h22 v54 h-22 z M110 70 a20 11 0 1 0 -40 0 a20 11 0 1 0 40 0 M301 80 a15 15 0 1 0 -30 0 a15 15 0 1 0 30 0 M290 266 A40 40 0 0 1 330 226 M150 164 A36 36 0 0 0 186 128", stroke = "$text2", sw = 1.5, cap = "round", opacity = 0.7 }
    s:group{ press = 1, tap = { action = "toggle", arg = "l_salon", label = Draw.bind("l_salon", { map = { [false] = "Salon, światło wyłączone", [true] = "Salon, światło włączone" } }), state = Draw.bind("l_salon"), area = { 14, 14, 200, 150 } } }
        :text{ x = 24, y = 28, text = "Salon", size = 10, align = "left", fill = "$text2" }
        :text{ x = 24, y = 43, text = Draw.bind("t_salon", { format = "%.1f °C" }), size = 12, weight = 700, align = "left" }
        :icon{ x = 114, y = 70, name = "bulb", size = 16, fill = Draw.bind("l_salon", { map = { [false] = "$text2", [true] = "#f2b544" } }) }
    s:group{ press = 1, tap = { action = "toggle", arg = "l_kuchnia", label = Draw.bind("l_kuchnia", { map = { [false] = "Kuchnia, światło wyłączone", [true] = "Kuchnia, światło włączone" } }), state = Draw.bind("l_kuchnia"), area = { 214, 14, 172, 110 } } }
        :text{ x = 224, y = 28, text = "Kuchnia", size = 10, align = "left", fill = "$text2" }
        :text{ x = 224, y = 43, text = Draw.bind("t_kuchnia", { format = "%.1f °C" }), size = 12, weight = 700, align = "left" }
        :icon{ x = 300, y = 66, name = "bulb", size = 16, fill = Draw.bind("l_kuchnia", { map = { [false] = "$text2", [true] = "#f2b544" } }) }
    s:group{ press = 1, tap = { action = "toggle", arg = "l_sypialnia", label = Draw.bind("l_sypialnia", { map = { [false] = "Sypialnia, światło wyłączone", [true] = "Sypialnia, światło włączone" } }), state = Draw.bind("l_sypialnia"), area = { 14, 164, 200, 102 } } }
        :text{ x = 24, y = 178, text = "Sypialnia", size = 10, align = "left", fill = "$text2" }
        :text{ x = 24, y = 193, text = Draw.bind("t_sypialnia", { format = "%.1f °C" }), size = 12, weight = 700, align = "left" }
        :icon{ x = 110, y = 215, name = "bulb", size = 16, fill = Draw.bind("l_sypialnia", { map = { [false] = "$text2", [true] = "#f2b544" } }) }
    s:group{ press = 1, tap = { action = "toggle", arg = "l_hol", label = Draw.bind("l_hol", { map = { [false] = "Hol, światło wyłączone", [true] = "Hol, światło włączone" } }), state = Draw.bind("l_hol"), area = { 214, 124, 172, 142 } } }
        :text{ x = 224, y = 138, text = "Hol", size = 10, align = "left", fill = "$text2" }
        :text{ x = 224, y = 153, text = Draw.bind("t_hol", { format = "%.1f °C" }), size = 12, weight = 700, align = "left" }
        :icon{ x = 300, y = 192, name = "bulb", size = 16, fill = Draw.bind("l_hol", { map = { [false] = "$text2", [true] = "#f2b544" } }) }
    s:group{ behave = { type = "pulse", opacity = { 1, 0.35 }, period = 1.2, when = Draw.bind("w_salon") } }
        :rect{ x = 60, y = 10.5, w = 80, h = 7, r = 1.5, fill = Draw.bind("w_salon", { map = { [false] = "$accent", [true] = "$danger" }, tween = 300 }) }
    s:group{ behave = { type = "pulse", opacity = { 1, 0.35 }, period = 1.2, when = Draw.bind("w_kuchnia") } }
        :rect{ x = 260, y = 10.5, w = 80, h = 7, r = 1.5, fill = Draw.bind("w_kuchnia", { map = { [false] = "$accent", [true] = "$danger" }, tween = 300 }) }
    s:group{ behave = { type = "pulse", opacity = { 1, 0.35 }, period = 1.2, when = Draw.bind("w_sypialnia") } }
        :rect{ x = 10.5, y = 190, w = 7, h = 50, r = 1.5, fill = Draw.bind("w_sypialnia", { map = { [false] = "$accent", [true] = "$danger" }, tween = 300 }) }
    s:group{ behave = { type = "pulse", opacity = { 1, 0.35 }, period = 1.2, when = Draw.bind("w_salon2") } }
        :rect{ x = 10.5, y = 60, w = 7, h = 60, r = 1.5, fill = Draw.bind("w_salon2", { map = { [false] = "$accent", [true] = "$danger" }, tween = 300 }) }
    do
        local g = s:group{ x = 252, y = 238 }
        g:group{ behave = { type = "pulse", opacity = { 0.9, 0 }, scale = { 0.6, 1.8 }, mode = "ring", period = 1.6, when = Draw.bind("motion") } }
            :ellipse{ rx = 12, ry = 12, stroke = "$accent", sw = 2 }
        g:icon{ name = "walk", size = 16, fill = Draw.bind("motion", { map = { [false] = "$text2", [true] = "$accent" } }) }
        g:text{ y = 18, text = "ruch", size = 8.5, fill = "$text2" }
    end
end
