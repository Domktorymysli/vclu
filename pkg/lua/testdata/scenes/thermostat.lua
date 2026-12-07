-- Termostat i roleta: pkg/scene/testdata/fixtures/thermostat.json drawn with Draw.
-- Written by gen.go from the fixture; dashboard_scene_fixtures_test.go compares what it builds with it.
return function(s)
    s:size(400, 230)
    s:i18n{ en = {
        ["Roleta %d%%"] = "Blind %d%%",
        ["Roleta sypialnia, zasłonięcie"] = "Bedroom blind, closed",
        ["Termostat salon, nastawa"] = "Living room thermostat, set point",
        ["W pokoju %.1f °C"] = "Room %.1f °C",
        ["grzeje"] = "heating",
        ["nastawa"] = "set point",
    } }
    do
        local g = s:group{ x = 110, y = 112, drag = { bind = "setpoint", action = "set_temp", label = "Termostat salon, nastawa", axis = "angle", center = { 0, 0 }, angles = { -135, 135 }, range = { 16, 26 }, step = 0.5, area = { -92, -92, 184, 184 }, value = "%.1f °C" } }
        g:ellipse{ rx = 92, ry = 92, fill = { radial = { 0, 0, 92 }, stops = { { 0, "$surface2" }, { 1, "$surface" } } }, stroke = "$border", sw = 1 }
        g:ellipse{ rx = 74, ry = 74, arc = { -135, 135 }, stroke = "$border", sw = 9, cap = "round" }
        g:ellipse{ rx = 74, ry = 74, arc = { -135, Draw.bind("setpoint", { range = { 16, 26 }, to = { -135, 135 }, tween = 120 }) }, stroke = Draw.bind("setpoint", { range = { 16, 26 }, colors = { "#3fa9f5", "$accent", "#ff7a45" } }), sw = 9, cap = "round" }
        g:ellipse{ rx = 74, ry = 74, arc = { Draw.bind("room_t", { range = { 16, 26 }, to = { -136.5, 133.5 } }), Draw.bind("room_t", { range = { 16, 26 }, to = { -133.5, 136.5 } }) }, stroke = "$text", sw = 2, cap = "round" }
        g:group{ rotate = Draw.bind("setpoint", { range = { 16, 26 }, to = { -135, 135 }, tween = 120 }) }
            :ellipse{ cy = -74, rx = 10, ry = 10, fill = "$text", stroke = "$surface", sw = 2.5 }
        g:text{ y = -30, text = "nastawa", size = 10, fill = "$text2" }
        g:text{ y = -2, text = Draw.bind("setpoint", { format = "%.1f°" }), size = 34, weight = 700 }
        g:text{ y = 30, text = Draw.bind("room_t", { format = "W pokoju %.1f °C" }), size = 11, fill = "$text2" }
        g:group{ y = 52, show = Draw.bind("heating"), behave = { type = "pulse", opacity = { 1, 0.4 }, period = 1.4 } }
            :icon{ x = -22, name = "flame", size = 13, fill = "$warn" }
            :text{ x = 4, text = "grzeje", size = 10.5, weight = 600, fill = "$warn" }
    end
    do
        local g = s:group{ x = 300, y = 108, drag = { bind = "blind", action = "set_blind", label = "Roleta sypialnia, zasłonięcie", axis = "y", track = { -68, 68 }, range = { 0, 100 }, step = 1, area = { -56, -76, 112, 152 }, value = "%d%%" } }
        g:rect{ x = -55, y = -75, w = 110, h = 150, r = 4, fill = "$raised", stroke = "$border", sw = 1 }
        do
            local g2 = g:group{ clip = { kind = "rect", x = -48, y = -68, w = 96, h = 136 } }
            g2:rect{ x = -48, y = -68, w = 96, h = 136, fill = { linear = { 0, -68, 0, 68 }, stops = { { 0, "#6fb8ec" }, { 1, "#cfe9fb" } } } }
            g2:ellipse{ cx = 24, cy = -34, rx = 13, ry = 13, fill = "#ffd36b" }
            g2:path{ d = "M-48 40 C-30 26 -10 30 4 40 S36 30 48 36 V68 H-48Z", fill = "#5fae6e" }
            g2:group{ clip = { kind = "rect", x = -48, y = -68, w = 96, h = Draw.bind("blind", { range = { 0, 100 }, to = { 0, 136 }, tween = 250 }) } }
                :rect{ x = -48, y = -68, w = 96, h = 136, fill = { linear = { -48, 0, 48, 0 }, stops = { { 0, "#c9d0d6" }, { 0.5, "#e3e7ea" }, { 1, "#b8c0c7" } } } }
                :path{ d = "M-48 -60 H48 M-48 -52 H48 M-48 -44 H48 M-48 -36 H48 M-48 -28 H48 M-48 -20 H48 M-48 -12 H48 M-48 -4 H48 M-48 4 H48 M-48 12 H48 M-48 20 H48 M-48 28 H48 M-48 36 H48 M-48 44 H48 M-48 52 H48 M-48 60 H48 M-48 68 H48", stroke = "#8d969e", sw = 1 }
            g2:rect{ x = -48, y = Draw.bind("blind", { range = { 0, 100 }, to = { -72, 64 }, tween = 250 }), w = 96, h = 5, fill = "#7b848c" }
        end
        g:path{ d = "M-48 0 H48 M0 -68 V68", stroke = "$raised", sw = 4 }
        g:text{ y = 90, text = Draw.bind("blind", { format = "Roleta %d%%" }), size = 11, fill = "$text2" }
    end
end
