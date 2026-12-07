-- Przepływ energii: pkg/scene/testdata/fixtures/energy.json drawn with Draw.
-- Written by gen.go from the fixture; dashboard_scene_fixtures_test.go compares what it builds with it.
return function(s)
    s:size(400, 312)
    s:i18n{ en = {
        ["Dom"] = "Home",
        ["Fotowoltaika"] = "Solar",
        ["Magazyn %d%%"] = "Battery %d%%",
        ["Magazyn energii, naładowany w %d%%"] = "Battery, %d%% charged",
        ["Sieć"] = "Grid",
    } }
    s:path{ d = "M200 80 V138", stroke = "$border", sw = 4, cap = "round" }
    s:path{ d = "M200 80 V138", stroke = "#f2b544", sw = 4, cap = "round", flow = { dash = { 1, 11 }, speed = Draw.bind("pv", { range = { 0, 10 }, to = { 0, 150 } }) } }
    s:path{ d = "M84 150 H186", stroke = "$border", sw = 4, cap = "round" }
    s:path{ d = "M84 150 H186", stroke = Draw.bind("grid", { range = { -0.05, 0.05 }, colors = { "$ok", "$danger" } }), sw = 4, cap = "round", flow = { dash = { 1, 11 }, speed = Draw.bind("grid", { range = { -10, 10 }, to = { -150, 150 } }) } }
    s:path{ d = "M214 150 H316", stroke = "$border", sw = 4, cap = "round" }
    s:path{ d = "M214 150 H316", stroke = "$accent", sw = 4, cap = "round", flow = { dash = { 1, 11 }, speed = Draw.bind("house", { range = { 0, 10 }, to = { 0, 150 } }) } }
    s:path{ d = "M200 164 V220", stroke = "$border", sw = 4, cap = "round" }
    s:path{ d = "M200 164 V220", stroke = "#8f9bff", sw = 4, cap = "round", flow = { dash = { 1, 11 }, speed = Draw.bind("bat", { range = { -10, 10 }, to = { -150, 150 } }) } }
    s:group{ x = 200, y = 150, behave = { type = "pulse", scale = { 1, 1.35 }, period = 2 } }
        :ellipse{ rx = 6, ry = 6, fill = "$text" }
    do
        local g = s:group{ x = 200, y = 48 }
        g:ellipse{ rx = 30, ry = 30, fill = "$surface2", stroke = "#f2b544", sw = 2 }
        g:group{ behave = { type = "spin", speed = Draw.bind("pv", { range = { 0, 10 }, to = { 0, 0.12 } }) } }
            :icon{ name = "sun", size = 26, fill = "#f2b544" }
        g:text{ y = 44, text = "Fotowoltaika", size = 11, fill = "$text2" }
    end
    s:group{ x = 52, y = 150 }
        :ellipse{ rx = 30, ry = 30, fill = "$surface2", stroke = Draw.bind("grid", { range = { -0.05, 0.05 }, colors = { "$ok", "$danger" } }), sw = 2 }
        :icon{ name = "pylon", size = 24, fill = Draw.bind("grid", { range = { -0.05, 0.05 }, colors = { "$ok", "$danger" } }) }
        :text{ y = 44, text = "Sieć", size = 11, fill = "$text2" }
    s:group{ x = 348, y = 150 }
        :ellipse{ rx = 30, ry = 30, fill = "$surface2", stroke = "$accent", sw = 2 }
        :icon{ name = "home", size = 24, fill = "$accent" }
        :text{ y = 44, text = "Dom", size = 11, fill = "$text2" }
    s:group{ x = 200, y = 252, press = 0.94, tap = { layer = "battery", label = Draw.bind("soc", { format = "Magazyn energii, naładowany w %d%%" }), area = { -34, -34, 68, 90 } } }
        :ellipse{ rx = 30, ry = 30, fill = "$surface2", stroke = "#8f9bff", sw = 2 }
        :rect{ x = -4, y = -16, w = 8, h = 3, r = 1, fill = "#8f9bff" }
        :rect{ x = -9, y = -13, w = 18, h = 26, r = 3, stroke = "#8f9bff", sw = 2 }
        :rect{ x = -6, y = Draw.bind("soc", { range = { 0, 100 }, to = { 10, -10 }, tween = 600 }), w = 12, h = Draw.bind("soc", { range = { 0, 100 }, to = { 0, 20 }, tween = 600 }), r = 1.5, fill = Draw.bind("soc", { range = { 0, 100 }, colors = { "$danger", "#f2b544", "$accent" }, tween = 600 }) }
        :text{ y = 44, text = Draw.bind("soc", { format = "Magazyn %d%%" }), size = 11, fill = "$text2" }
    s:text{ x = 210, y = 108, text = Draw.bind("pv", { format = "%.1f kW", abs = true }), size = 12, weight = 700, align = "left" }
    s:text{ x = 135, y = 136, text = Draw.bind("grid", { format = "%.1f kW", abs = true }), size = 12, weight = 700 }
    s:text{ x = 135, y = 165, text = Draw.bind("grid_dir"), size = 9.5, fill = "$text2" }
    s:text{ x = 265, y = 136, text = Draw.bind("house", { format = "%.1f kW", abs = true }), size = 12, weight = 700 }
    s:text{ x = 210, y = 188, text = Draw.bind("bat", { format = "%.1f kW", abs = true }), size = 12, weight = 700, align = "left" }
    s:text{ x = 210, y = 202, text = Draw.bind("bat_dir"), size = 9.5, align = "left", fill = "$text2" }
end
