-- Rekuperator: pkg/scene/testdata/fixtures/recuperator.json drawn with Draw.
-- Written by gen.go from the fixture; dashboard_scene_fixtures_test.go compares what it builds with it.
return function(s)
    s:size(420, 260)
    s:i18n{ en = {
        ["BIEG"] = "SPEED",
        ["Czerpnia"] = "Intake",
        ["Filtr %d%%"] = "Filter %d%%",
        ["Nawiew"] = "Supply",
        ["Rekuperator, bieg %d"] = "Heat recovery unit, speed %d",
        ["Wyrzutnia"] = "Exhaust",
        ["Wywiew"] = "Extract",
        ["odzysk ciepła"] = "heat recovery",
    } }
    s:path{ d = "M8 95 H145", stroke = "$raised", sw = 18, cap = "butt" }
    s:path{ d = "M275 165 H412", stroke = "$raised", sw = 18, cap = "butt" }
    s:path{ d = "M412 95 H275", stroke = "$raised", sw = 18, cap = "butt" }
    s:path{ d = "M145 165 H8", stroke = "$raised", sw = 18, cap = "butt" }
    do
        local g = s:group{ x = 210, y = 130, press = 0.985, tap = { action = "next_gear", label = Draw.bind("bieg", { format = "Rekuperator, bieg %d" }), area = { -65, -75, 130, 150 } } }
        g:rect{ x = -65, y = -75, w = 130, h = 150, r = 12, fill = { linear = { 0, -75, 0, 75 }, stops = { { 0, "$raised" }, { 1, "$surface2" } } }, stroke = "$border", sw = 1 }
        g:text{ y = -56, text = Draw.bind("eff", { format = "%d%%" }), size = 13, weight = 700 }
        g:text{ y = -43, text = "odzysk ciepła", size = 8.5, fill = "$text2" }
        g:text{ y = 48, text = "BIEG", size = 7.5, weight = 600, fill = "$text2" }
        g:rect{ x = -22, y = 56, w = 12, h = 6, r = 2, fill = Draw.bind("bieg", { range = { 0.5, 1 }, colors = { "$dim", "$accent" } }) }
        g:rect{ x = -6, y = 56, w = 12, h = 6, r = 2, fill = Draw.bind("bieg", { range = { 1.5, 2 }, colors = { "$dim", "$accent" } }) }
        g:rect{ x = 10, y = 56, w = 12, h = 6, r = 2, fill = Draw.bind("bieg", { range = { 2.5, 3 }, colors = { "$dim", "$accent" } }) }
        g:group{ x = 52, y = -62, show = Draw.bind("filter", { range = { 19, 20 }, to = { 1, 0 } }), behave = { type = "pulse", scale = { 1, 1.15 }, period = 1.2 } }
            :icon{ name = "filter", size = 13, fill = "$warn" }
    end
    s:path{ d = "M8 95 H150 L210 130", stroke = "$bg", sw = 9, cap = "round" }
    s:path{ d = "M210 130 L270 165 H412", stroke = "$bg", sw = 9, cap = "round" }
    s:path{ d = "M412 95 H270 L210 130", stroke = "$bg", sw = 9, cap = "round" }
    s:path{ d = "M210 130 L150 165 H8", stroke = "$bg", sw = 9, cap = "round" }
    s:group{ x = 210, y = 130, rotate = 45 }
        :rect{ x = -22, y = -22, w = 44, h = 44, r = 4, fill = "$border", stroke = "$text2/66", sw = 1 }
        :path{ d = "M-22 -11 H22 M-22 0 H22 M-22 11 H22", stroke = "$text2/66", sw = 1 }
    s:path{ d = "M8 95 H150 L210 130", stroke = Draw.bind("t_out", { range = { -10, 30 }, colors = { "#3fa9f5", "#27c2a8", "#f2b544", "#f2545b" }, tween = 600 }), sw = 4.5, cap = "round", flow = { dash = { 1, 12 }, speed = Draw.bind("bieg", { range = { 0, 3 }, to = { 0, 70 }, tween = 1200 }) } }
    s:path{ d = "M210 130 L270 165 H412", stroke = Draw.bind("t_sup", { range = { -10, 30 }, colors = { "#3fa9f5", "#27c2a8", "#f2b544", "#f2545b" }, tween = 600 }), sw = 4.5, cap = "round", flow = { dash = { 1, 12 }, speed = Draw.bind("bieg", { range = { 0, 3 }, to = { 0, 70 }, tween = 1200 }) } }
    s:path{ d = "M412 95 H270 L210 130", stroke = Draw.bind("t_ext", { range = { -10, 30 }, colors = { "#3fa9f5", "#27c2a8", "#f2b544", "#f2545b" }, tween = 600 }), sw = 4.5, cap = "round", flow = { dash = { 1, 12 }, speed = Draw.bind("bieg", { range = { 0, 3 }, to = { 0, 70 }, tween = 1200 }) } }
    s:path{ d = "M210 130 L150 165 H8", stroke = Draw.bind("t_exh", { range = { -10, 30 }, colors = { "#3fa9f5", "#27c2a8", "#f2b544", "#f2545b" }, tween = 600 }), sw = 4.5, cap = "round", flow = { dash = { 1, 12 }, speed = Draw.bind("bieg", { range = { 0, 3 }, to = { 0, 70 }, tween = 1200 }) } }
    do
        local g = s:group{ x = 252, y = 154.5 }
        g:ellipse{ rx = 13, ry = 13, fill = "$bg", stroke = "$border", sw = 1.5 }
        do
            local g2 = g:group{ behave = { type = "spin", speed = Draw.bind("bieg", { range = { 0, 3 }, to = { 0, 2.4 }, tween = 1500 }) } }
            g2:group{ rotate = 0 }
                :path{ d = "M0 0 C4 -4 4 -9 0 -11 C-3 -8 -2.5 -3 0 0Z", fill = "$text2" }
            g2:group{ rotate = 120 }
                :path{ d = "M0 0 C4 -4 4 -9 0 -11 C-3 -8 -2.5 -3 0 0Z", fill = "$text2" }
            g2:group{ rotate = 240 }
                :path{ d = "M0 0 C4 -4 4 -9 0 -11 C-3 -8 -2.5 -3 0 0Z", fill = "$text2" }
        end
        g:ellipse{ rx = 2.4, ry = 2.4, fill = "$text" }
    end
    do
        local g = s:group{ x = 168, y = 154.5 }
        g:ellipse{ rx = 13, ry = 13, fill = "$bg", stroke = "$border", sw = 1.5 }
        do
            local g2 = g:group{ behave = { type = "spin", speed = Draw.bind("bieg", { range = { 0, 3 }, to = { 0, 2.4 }, tween = 1500 }) } }
            g2:group{ rotate = 0 }
                :path{ d = "M0 0 C4 -4 4 -9 0 -11 C-3 -8 -2.5 -3 0 0Z", fill = "$text2" }
            g2:group{ rotate = 120 }
                :path{ d = "M0 0 C4 -4 4 -9 0 -11 C-3 -8 -2.5 -3 0 0Z", fill = "$text2" }
            g2:group{ rotate = 240 }
                :path{ d = "M0 0 C4 -4 4 -9 0 -11 C-3 -8 -2.5 -3 0 0Z", fill = "$text2" }
        end
        g:ellipse{ rx = 2.4, ry = 2.4, fill = "$text" }
    end
    s:text{ x = 12, y = 78, text = "Czerpnia", size = 10, align = "left", fill = "$text2" }
    s:text{ x = 12, y = 111, text = Draw.bind("t_out", { format = "%.1f °C" }), size = 13, weight = 700, align = "left", fill = Draw.bind("t_out", { range = { -10, 30 }, colors = { "#3fa9f5", "#27c2a8", "#f2b544", "#f2545b" }, tween = 600 }) }
    s:text{ x = 12, y = 148, text = "Wyrzutnia", size = 10, align = "left", fill = "$text2" }
    s:text{ x = 12, y = 181, text = Draw.bind("t_exh", { format = "%.1f °C" }), size = 13, weight = 700, align = "left", fill = Draw.bind("t_exh", { range = { -10, 30 }, colors = { "#3fa9f5", "#27c2a8", "#f2b544", "#f2545b" }, tween = 600 }) }
    s:text{ x = 408, y = 78, text = "Wywiew", size = 10, align = "right", fill = "$text2" }
    s:text{ x = 408, y = 111, text = Draw.bind("t_ext", { format = "%.1f °C" }), size = 13, weight = 700, align = "right", fill = Draw.bind("t_ext", { range = { -10, 30 }, colors = { "#3fa9f5", "#27c2a8", "#f2b544", "#f2545b" }, tween = 600 }) }
    s:text{ x = 408, y = 148, text = "Nawiew", size = 10, align = "right", fill = "$text2" }
    s:text{ x = 408, y = 181, text = Draw.bind("t_sup", { format = "%.1f °C" }), size = 13, weight = 700, align = "right", fill = Draw.bind("t_sup", { range = { -10, 30 }, colors = { "#3fa9f5", "#27c2a8", "#f2b544", "#f2545b" }, tween = 600 }) }
    s:text{ x = 210, y = 232, text = Draw.bind("filter", { format = "Filtr %d%%" }), size = 10, fill = Draw.bind("filter", { range = { 19, 20 }, colors = { "$warn", "$text2" } }) }
end
