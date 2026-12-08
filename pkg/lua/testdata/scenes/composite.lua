-- Widżet złożony: pkg/scene/testdata/fixtures/composite.json drawn with Draw.
-- Written by gen.go from the fixture; dashboard_scene_fixtures_test.go compares what it builds with it.
return function(s)
    s:size(400, 300)
    s:i18n{ en = {
        ["Bieg 2"] = "Speed 2",
        ["Dom"] = "Home",
        ["Drzwi"] = "Door",
        ["Drzwi, otwarte"] = "Door, unlocked",
        ["Drzwi, zamknięte"] = "Door, locked",
        ["Fotowoltaika"] = "Solar",
        ["Kuchnia"] = "Kitchen",
        ["Kuchnia, jasność %d%%"] = "Kitchen, brightness %d%%",
        ["Magazyn %d%%"] = "Battery %d%%",
        ["Magazyn energii, naładowany w %d%%"] = "Battery, %d%% charged",
        ["Napowietrzanie, wyłączone"] = "Aeration, off",
        ["Napowietrzanie, włączone"] = "Aeration, on",
        ["Otwarte"] = "Unlocked",
        ["Salon"] = "Living room",
        ["Salon, światło wyłączone"] = "Living room, light off",
        ["Salon, światło włączone"] = "Living room, light on",
        ["Sieć"] = "Grid",
        ["Wentylator"] = "Fan",
        ["Wentylator, wyłączony"] = "Fan, off",
        ["Wentylator, włączony"] = "Fan, on",
        ["Wyłączone"] = "Off",
        ["Wyłączony"] = "Off",
        ["Włączone"] = "On",
        ["Zamknięte"] = "Locked",
        ["Światło w akwarium, wyłączone"] = "Aquarium light, off",
        ["Światło w akwarium, włączone"] = "Aquarium light, on",
    } }
    do
        local g = s:group{ x = 0, y = 0, scale = 0.5, fog = "#1a5a60", clip = { kind = "rect", w = 400, h = 240, r = 10 } }
        g:rect{ w = 400, h = 240, fill = "$surface" }
        g:rect{ w = 400, h = 240, fill = { linear = { 0, 0, 0, 240 }, stops = { { 0, "#3fb5ad" }, { 0.5, "#14505a" }, { 1, "#0b2e38" } } } }
        g:group{ opacity = Draw.bind("aq.light", { map = { [false] = 0, [true] = 1 }, tween = 800 }) }
            :path{ d = "M60 0 L112 0 L172 240 L78 240Z", fill = "#ffffff12" }
            :path{ d = "M190 0 L226 0 L268 240 L200 240Z", fill = "#ffffff0e" }
            :path{ d = "M300 0 L330 0 L364 240 L302 240Z", fill = "#ffffff0b" }
        g:group{ x = 40, y = 212, z = 0.7, behave = { type = "sway", amp = 3.4, period = 4.3 } }
            :path{ d = "M-7.5 0 C-13.4 -28 -9.6 -56.1 -15.5 -80.1 C-7.2 -52.1 1.4 -24 -1.6 0Z", fill = { linear = { 0, 0, 0, -80.08797408454119 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M-4.5 0 C-7.8 -24 -7.2 -48 -10.5 -68.6 C-5.8 -44.6 0.5 -20.6 -1.2 0Z", fill = { linear = { 0, 0, 0, -68.55775229260325 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M-1.5 0 C-7.1 -19 14.1 -38 8.4 -54.3 C16.3 -35.3 7 -16.3 4.1 0Z", fill = { linear = { 0, 0, 0, -54.31322510819882 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M1.5 0 C-3.6 -20.4 14.5 -40.8 9.4 -58.3 C16.6 -37.9 9.1 -17.5 6.6 0Z", fill = { linear = { 0, 0, 0, -58.28221543226391 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M4.5 0 C-0.7 -28.8 -6.7 -57.7 -11.9 -82.4 C-4.6 -53.6 12.3 -24.7 9.7 0Z", fill = { linear = { 0, 0, 0, -82.40838473662734 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
        g:group{ x = 96, y = 212, z = 0.7, behave = { type = "sway", amp = 4.5, period = 3.7 } }
            :path{ d = "M-7.5 0 C-12.7 -20.4 8.2 -40.8 2.9 -58.2 C10.2 -37.8 0.3 -17.5 -2.3 0Z", fill = { linear = { 0, 0, 0, -58.226405419409275 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M-4.5 0 C-9.2 -21.8 0.3 -43.6 -4.3 -62.3 C2.2 -40.5 2.5 -18.7 0.2 0Z", fill = { linear = { 0, 0, 0, -62.26054986659437 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M-1.5 0 C-6.9 -15.8 16.2 -31.6 10.8 -45.2 C18.3 -29.4 6.6 -13.5 3.9 0Z", fill = { linear = { 0, 0, 0, -45.15775269642472 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M1.5 0 C-3.6 -22.6 7.7 -45.2 2.6 -64.6 C9.8 -42 9.2 -19.4 6.6 0Z", fill = { linear = { 0, 0, 0, -64.599912494421 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M4.5 0 C1.1 -17.6 18.9 -35.2 15.5 -50.3 C20.3 -32.7 9.6 -15.1 7.9 0Z", fill = { linear = { 0, 0, 0, -50.34641930181533 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
        g:group{ x = 160, y = 212, z = 0.7, behave = { type = "sway", amp = 4.5, period = 4.3 } }
            :path{ d = "M-4.5 0 C-7.6 -29 -21.2 -57.9 -24.3 -82.7 C-19.9 -53.8 0.2 -24.8 -1.4 0Z", fill = { linear = { 0, 0, 0, -82.72670852579176 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M-1.5 0 C-5 -30.1 -7.3 -60.2 -10.8 -86.1 C-5.9 -55.9 3.8 -25.8 2 0Z", fill = { linear = { 0, 0, 0, -86.05281001701951 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M1.5 0 C-4.2 -26.7 0.9 -53.3 -4.8 -76.2 C3.2 -49.5 10.1 -22.9 7.2 0Z", fill = { linear = { 0, 0, 0, -76.20643527572975 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
        g:group{ x = 252, y = 212, z = 0.7, behave = { type = "sway", amp = 3.2, period = 5.6 } }
            :path{ d = "M-7.5 0 C-13.1 -27.1 13.4 -54.2 7.8 -77.5 C15.6 -50.3 0.9 -23.2 -1.9 0Z", fill = { linear = { 0, 0, 0, -77.45945792878047 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M-4.5 0 C-9.2 -27.9 6.8 -55.8 2.1 -79.8 C8.6 -51.8 2.5 -23.9 0.2 0Z", fill = { linear = { 0, 0, 0, -79.75281483773142 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M-1.5 0 C-5.9 -18.8 -9.6 -37.6 -14.1 -53.7 C-7.9 -34.9 5.2 -16.1 2.9 0Z", fill = { linear = { 0, 0, 0, -53.72360305627808 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M1.5 0 C-3.1 -25.9 -4.2 -51.8 -8.8 -74 C-2.3 -48.1 8.4 -22.2 6.1 0Z", fill = { linear = { 0, 0, 0, -74.0091198021546 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M4.5 0 C-0.2 -20.9 17.3 -41.8 12.6 -59.7 C19.2 -38.8 11.6 -17.9 9.2 0Z", fill = { linear = { 0, 0, 0, -59.67577446717769 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
        g:group{ x = 334, y = 212, z = 0.7, behave = { type = "sway", amp = 5.7, period = 5.7 } }
            :path{ d = "M-7.5 0 C-10.6 -23.7 -16.8 -47.3 -19.9 -67.6 C-15.6 -43.9 -2.9 -20.3 -4.4 0Z", fill = { linear = { 0, 0, 0, -67.60386436246336 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M-4.5 0 C-9.2 -21.3 4.3 -42.6 -0.3 -60.9 C6.2 -39.6 2.5 -18.3 0.2 0Z", fill = { linear = { 0, 0, 0, -60.92491158284247 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M-1.5 0 C-5.9 -27.4 9.7 -54.8 5.3 -78.2 C11.5 -50.8 5.1 -23.5 2.9 0Z", fill = { linear = { 0, 0, 0, -78.21486916393042 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M1.5 0 C-3.5 -31.3 0.3 -62.6 -4.8 -89.4 C2.3 -58.1 9.1 -26.8 6.5 0Z", fill = { linear = { 0, 0, 0, -89.4100781250745 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
            :path{ d = "M4.5 0 C0.1 -22.6 -8.8 -45.2 -13.2 -64.6 C-7.1 -42 11.1 -19.4 8.9 0Z", fill = { linear = { 0, 0, 0, -64.61225437000394 }, stops = { { 0, "#14402c" }, { 1, "#3f9a62" } } } }
        do
            local g2 = g:group{ z = 0.65, behave = { type = "school", bounds = { 40, 40, 320, 110 }, count = 12, speed = Draw.bind("aq.temp", { range = { 18, 30 }, to = { 0.3, 1.2 } }), spread = { 34, 16 } } }
            do
                local g3 = g2:group{ scale = 0.75 }
                g3:group{ x = -7, behave = { type = "sway", amp = 20, period = 0.45 } }
                    :path{ d = "M0 0 L-8 -5 L-8 5Z", fill = "#f2b544" }
                g3:ellipse{ rx = 9, ry = 4.2, fill = "#f2b544" }
                g3:ellipse{ cx = 1, cy = 1.6, rx = 6, ry = 1.8, fill = "#ffffff30" }
                g3:ellipse{ cx = 4.6, cy = -1, rx = 1, ry = 1, fill = "#0b1a20" }
            end
        end
        g:path{ d = "M0 205 C80 195 140 214 220 204 S340 196 400 208 L400 240 L0 240Z", fill = { linear = { 0, 195, 0, 240 }, stops = { { 0, "#c9a66b" }, { 1, "#7d5f37" } } } }
        g:ellipse{ cx = 70, cy = 216, rx = 22, ry = 11, fill = { radial = { 63.4, 210.5, 26.4 }, stops = { { 0, "#a5adb5" }, { 1, "#4b535b" } } } }
        g:ellipse{ cx = 102, cy = 222, rx = 12, ry = 7, fill = { radial = { 98.4, 218.5, 14.399999999999999 }, stops = { { 0, "#a5adb5" }, { 1, "#4b535b" } } } }
        g:ellipse{ cx = 238, cy = 220, rx = 26, ry = 13, fill = { radial = { 230.2, 213.5, 31.2 }, stops = { { 0, "#a5adb5" }, { 1, "#4b535b" } } } }
        g:ellipse{ cx = 292, cy = 226, rx = 14, ry = 8, fill = { radial = { 287.8, 222, 16.8 }, stops = { { 0, "#a5adb5" }, { 1, "#4b535b" } } } }
        g:group{ x = 22, y = 230, z = 0, behave = { type = "sway", amp = 3.5, period = 3.6 } }
            :path{ d = "M-4.5 0 C-8 -35 -21.6 -70 -25.1 -100.1 C-20.2 -65 0.7 -30 -1 0Z", fill = { linear = { 0, 0, 0, -100.05724954605103 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
            :path{ d = "M-1.5 0 C-4.5 -30.8 23.1 -61.6 20.1 -88 C24.3 -57.2 3 -26.4 1.5 0Z", fill = { linear = { 0, 0, 0, -88.04949505627155 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
            :path{ d = "M1.5 0 C-2.2 -39.5 26.6 -79 22.9 -112.9 C28.1 -73.4 7.1 -33.9 5.2 0Z", fill = { linear = { 0, 0, 0, -112.85441365465522 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
        g:group{ x = 128, y = 230, z = 0, behave = { type = "sway", amp = 3.7, period = 6 } }
            :path{ d = "M-6 0 C-10 -22.4 9.9 -44.8 5.9 -64.1 C11.5 -41.6 0 -19.2 -2 0Z", fill = { linear = { 0, 0, 0, -64.05798403453082 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
            :path{ d = "M-3 0 C-6.9 -30.3 11.1 -60.6 7.3 -86.6 C12.7 -56.3 2.8 -26 0.9 0Z", fill = { linear = { 0, 0, 0, -86.6058578514494 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
            :path{ d = "M0 0 C-6 -27.5 13.4 -54.9 7.4 -78.4 C15.8 -51 9 -23.5 6 0Z", fill = { linear = { 0, 0, 0, -78.44672384299338 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
            :path{ d = "M3 0 C-0.6 -29.6 -1.1 -59.3 -4.7 -84.7 C0.3 -55 8.4 -25.4 6.6 0Z", fill = { linear = { 0, 0, 0, -84.668801471591 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
        g:group{ x = 308, y = 230, z = 0, behave = { type = "sway", amp = 3.2, period = 4.3 } }
            :path{ d = "M-7.5 0 C-13.1 -31.2 -20.6 -62.5 -26.2 -89.2 C-18.4 -58 0.9 -26.8 -1.9 0Z", fill = { linear = { 0, 0, 0, -89.23834423068911 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
            :path{ d = "M-4.5 0 C-8.1 -28.2 23.6 -56.5 20 -80.7 C25 -52.5 0.9 -24.2 -0.9 0Z", fill = { linear = { 0, 0, 0, -80.71228575892746 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
            :path{ d = "M-1.5 0 C-4.9 -32.2 12.1 -64.4 8.8 -92 C13.5 -59.8 3.6 -27.6 1.9 0Z", fill = { linear = { 0, 0, 0, -91.95823011081666 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
            :path{ d = "M1.5 0 C-2.8 -31 28.1 -61.9 23.8 -88.5 C29.8 -57.5 8 -26.5 5.8 0Z", fill = { linear = { 0, 0, 0, -88.4823410930112 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
            :path{ d = "M4.5 0 C0.7 -30.2 15.4 -60.4 11.7 -86.3 C17 -56.1 10.2 -25.9 8.3 0Z", fill = { linear = { 0, 0, 0, -86.32772157620639 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
        g:group{ x = 376, y = 230, z = 0, behave = { type = "sway", amp = 4.8, period = 4.1 } }
            :path{ d = "M-7.5 0 C-13.3 -24.4 13.4 -48.7 7.7 -69.6 C15.7 -45.2 1.1 -20.9 -1.7 0Z", fill = { linear = { 0, 0, 0, -69.59117974666879 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
            :path{ d = "M-4.5 0 C-9.8 -28.1 3 -56.2 -2.4 -80.3 C5.1 -52.2 3.5 -24.1 0.8 0Z", fill = { linear = { 0, 0, 0, -80.30882717482746 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
            :path{ d = "M-1.5 0 C-4.6 -29 -3.5 -57.9 -6.6 -82.7 C-2.2 -53.8 3.2 -24.8 1.6 0Z", fill = { linear = { 0, 0, 0, -82.71650280198082 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
            :path{ d = "M1.5 0 C-2.5 -21.6 11.9 -43.3 7.9 -61.8 C13.6 -40.2 7.5 -18.5 5.5 0Z", fill = { linear = { 0, 0, 0, -61.81905591953546 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
            :path{ d = "M4.5 0 C-0.1 -24 21.7 -48 17 -68.5 C23.5 -44.5 11.5 -20.6 9.1 0Z", fill = { linear = { 0, 0, 0, -68.53169146506116 }, stops = { { 0, "#14402c" }, { 1, "#4cc27a" } } } }
        do
            local g2 = g:group{ z = 0.1, behave = { type = "school", bounds = { 40, 50, 300, 130 }, count = 8, speed = Draw.bind("aq.temp", { range = { 18, 30 }, to = { 0.35, 1.5 } }), spread = { 42, 20 } } }
            do
                local g3 = g2:group{ scale = 1 }
                g3:group{ x = -7, behave = { type = "sway", amp = 20, period = 0.45 } }
                    :path{ d = "M0 0 L-8 -5 L-8 5Z", fill = "#3fa9f5" }
                g3:ellipse{ rx = 9, ry = 4.2, fill = "#3fa9f5" }
                g3:ellipse{ cx = 1, cy = 1.6, rx = 6, ry = 1.8, fill = "#ffffff30" }
                g3:ellipse{ cx = 4.6, cy = -1, rx = 1, ry = 1, fill = "#0b1a20" }
            end
        end
        do
            local g2 = g:group{ z = 0.3, behave = { type = "wander", bounds = { 50, 60, 290, 100 }, speed = Draw.bind("aq.temp", { range = { 18, 30 }, to = { 0.3, 1.1 } }) } }
            do
                local g3 = g2:group{ scale = 1.7 }
                g3:group{ x = -7, behave = { type = "sway", amp = 20, period = 0.45 } }
                    :path{ d = "M0 0 L-8 -5 L-8 5Z", fill = "#f2545b" }
                g3:ellipse{ rx = 9, ry = 4.2, fill = "#f2545b" }
                g3:ellipse{ cx = 1, cy = 1.6, rx = 6, ry = 1.8, fill = "#ffffff30" }
                g3:ellipse{ cx = 4.6, cy = -1, rx = 1, ry = 1, fill = "#0b1a20" }
            end
        end
        g:group{ x = 14, y = 38 }
            :rect{ w = 9, h = 112, r = 4.5, fill = "#ffffff1c", stroke = "#ffffff40", sw = 1 }
            :rect{ x = 2.5, y = 8, w = 4, h = 96, r = 2, fill = Draw.bind("aq.heater", { map = { [false] = "#55606b", [true] = "#ff7a45" }, tween = 600 }) }
        g:rect{ x = 350, y = 214, w = 20, h = 6, r = 3, fill = "#2a3441" }
        g:group{ behave = { type = "emit", drift = 5, from = { 352, 212, 16 }, life = 4.6, max = 40, rate = Draw.bind("aq.pump", { map = { [false] = 0, [true] = 6 } }), vel = { 0, -45 } } }
            :ellipse{ rx = 2.4, ry = 2.4, fill = "#ffffff22", stroke = "#ffffffaa", sw = 0.8 }
        g:path{ d = "M0 6 C50 2 100 10 150 6 S250 2 300 6 S380 10 400 6", stroke = "#ffffff55", sw = 1.5, cap = "round", flow = { dash = { 30, 14 }, speed = 12 } }
        -- a node of a kind vclu does not have (caustics): the fixture keeps it for clients to skip
        g:rect{ w = 400, h = 240, fill = "#04121a", opacity = Draw.bind("aq.light", { map = { [false] = 0.6, [true] = 0 }, tween = 800 }) }
        g:rect{ x = 10, y = 10, w = 104, h = 30, r = 15, fill = "$surface/c0" }
        g:icon{ x = 27, y = 25, name = "thermo", size = 16, fill = Draw.bind("aq.heater", { map = { [false] = "$text", [true] = "$warn" } }) }
        g:text{ x = 40, y = 25.5, text = Draw.bind("aq.temp", { format = "%.1f °C" }), size = 14, weight = 600, align = "left" }
        g:group{ x = 336, y = 25, press = 0.86, tap = { action = "aq.toggle_pump", label = Draw.bind("aq.pump", { map = { [false] = "Napowietrzanie, wyłączone", [true] = "Napowietrzanie, włączone" } }), state = Draw.bind("aq.pump"), area = { -18, -18, 36, 36 } } }
            :ellipse{ rx = 16, ry = 16, fill = Draw.bind("aq.pump", { map = { [false] = "$surface/c0", [true] = "#f2b544" }, tween = 250 }) }
            :icon{ name = "drop", size = 18, fill = Draw.bind("aq.pump", { map = { [false] = "$text", [true] = "#141a21" } }) }
        g:group{ x = 374, y = 25, press = 0.86, tap = { action = "aq.toggle_light", label = Draw.bind("aq.light", { map = { [false] = "Światło w akwarium, wyłączone", [true] = "Światło w akwarium, włączone" } }), state = Draw.bind("aq.light"), area = { -18, -18, 36, 36 } } }
            :ellipse{ rx = 16, ry = 16, fill = Draw.bind("aq.light", { map = { [false] = "$surface/c0", [true] = "#f2b544" }, tween = 250 }) }
            :icon{ name = "bulb", size = 18, fill = Draw.bind("aq.light", { map = { [false] = "$text", [true] = "#141a21" } }) }
    end
    do
        local g = s:group{ x = 222, y = 0, scale = 0.4, clip = { kind = "rect", w = 400, h = 312, r = 10 } }
        g:rect{ w = 400, h = 312, fill = "$surface" }
        g:path{ d = "M200 80 V138", stroke = "$border", sw = 4, cap = "round" }
        g:path{ d = "M200 80 V138", stroke = "#f2b544", sw = 4, cap = "round", flow = { dash = { 1, 11 }, speed = Draw.bind("en.pv", { range = { 0, 10 }, to = { 0, 150 } }) } }
        g:path{ d = "M84 150 H186", stroke = "$border", sw = 4, cap = "round" }
        g:path{ d = "M84 150 H186", stroke = Draw.bind("en.grid", { range = { -0.05, 0.05 }, colors = { "$ok", "$danger" } }), sw = 4, cap = "round", flow = { dash = { 1, 11 }, speed = Draw.bind("en.grid", { range = { -10, 10 }, to = { -150, 150 } }) } }
        g:path{ d = "M214 150 H316", stroke = "$border", sw = 4, cap = "round" }
        g:path{ d = "M214 150 H316", stroke = "$accent", sw = 4, cap = "round", flow = { dash = { 1, 11 }, speed = Draw.bind("en.house", { range = { 0, 10 }, to = { 0, 150 } }) } }
        g:path{ d = "M200 164 V220", stroke = "$border", sw = 4, cap = "round" }
        g:path{ d = "M200 164 V220", stroke = "#8f9bff", sw = 4, cap = "round", flow = { dash = { 1, 11 }, speed = Draw.bind("en.bat", { range = { -10, 10 }, to = { -150, 150 } }) } }
        g:group{ x = 200, y = 150, behave = { type = "pulse", scale = { 1, 1.35 }, period = 2 } }
            :ellipse{ rx = 6, ry = 6, fill = "$text" }
        do
            local g2 = g:group{ x = 200, y = 48 }
            g2:ellipse{ rx = 30, ry = 30, fill = "$surface2", stroke = "#f2b544", sw = 2 }
            g2:group{ behave = { type = "spin", speed = Draw.bind("en.pv", { range = { 0, 10 }, to = { 0, 0.12 } }) } }
                :icon{ name = "sun", size = 26, fill = "#f2b544" }
            g2:text{ y = 44, text = "Fotowoltaika", size = 11, fill = "$text2" }
        end
        g:group{ x = 52, y = 150 }
            :ellipse{ rx = 30, ry = 30, fill = "$surface2", stroke = Draw.bind("en.grid", { range = { -0.05, 0.05 }, colors = { "$ok", "$danger" } }), sw = 2 }
            :icon{ name = "pylon", size = 24, fill = Draw.bind("en.grid", { range = { -0.05, 0.05 }, colors = { "$ok", "$danger" } }) }
            :text{ y = 44, text = "Sieć", size = 11, fill = "$text2" }
        g:group{ x = 348, y = 150 }
            :ellipse{ rx = 30, ry = 30, fill = "$surface2", stroke = "$accent", sw = 2 }
            :icon{ name = "home", size = 24, fill = "$accent" }
            :text{ y = 44, text = "Dom", size = 11, fill = "$text2" }
        g:group{ x = 200, y = 252, press = 0.94, tap = { layer = "battery", label = Draw.bind("en.soc", { format = "Magazyn energii, naładowany w %d%%" }), area = { -34, -34, 68, 90 } } }
            :ellipse{ rx = 30, ry = 30, fill = "$surface2", stroke = "#8f9bff", sw = 2 }
            :rect{ x = -4, y = -16, w = 8, h = 3, r = 1, fill = "#8f9bff" }
            :rect{ x = -9, y = -13, w = 18, h = 26, r = 3, stroke = "#8f9bff", sw = 2 }
            :rect{ x = -6, y = Draw.bind("en.soc", { range = { 0, 100 }, to = { 10, -10 }, tween = 600 }), w = 12, h = Draw.bind("en.soc", { range = { 0, 100 }, to = { 0, 20 }, tween = 600 }), r = 1.5, fill = Draw.bind("en.soc", { range = { 0, 100 }, colors = { "$danger", "#f2b544", "$accent" }, tween = 600 }) }
            :text{ y = 44, text = Draw.bind("en.soc", { format = "Magazyn %d%%" }), size = 11, fill = "$text2" }
        g:text{ x = 210, y = 108, text = Draw.bind("en.pv", { format = "%.1f kW", abs = true }), size = 12, weight = 700, align = "left" }
        g:text{ x = 135, y = 136, text = Draw.bind("en.grid", { format = "%.1f kW", abs = true }), size = 12, weight = 700 }
        g:text{ x = 135, y = 165, text = Draw.bind("en.grid_dir"), size = 9.5, fill = "$text2" }
        g:text{ x = 265, y = 136, text = Draw.bind("en.house", { format = "%.1f kW", abs = true }), size = 12, weight = 700 }
        g:text{ x = 210, y = 188, text = Draw.bind("en.bat", { format = "%.1f kW", abs = true }), size = 12, weight = 700, align = "left" }
        g:text{ x = 210, y = 202, text = Draw.bind("en.bat_dir"), size = 9.5, align = "left", fill = "$text2" }
    end
    do
        local g = s:group{ x = 0, y = 128, scale = 1, clip = { kind = "rect", w = 400, h = 170, r = 10 } }
        g:rect{ w = 400, h = 170, fill = "$surface" }
        g:group{ x = 55, y = 64, press = 0.9, tap = { action = "btn.toggle", arg = "light", label = Draw.bind("btn.light", { map = { [false] = "Salon, światło wyłączone", [true] = "Salon, światło włączone" } }), state = Draw.bind("btn.light"), area = { -40, -40, 80, 118 } } }
            :ellipse{ rx = 44, ry = 44, fill = { radial = { 0, 0, 44 }, stops = { { 0, "$accent/55" }, { 1, "$accent/00" } } }, opacity = Draw.bind("btn.light", { map = { [false] = 0, [true] = 1 }, tween = 300 }) }
            :ellipse{ rx = 32, ry = 32, fill = Draw.bind("btn.light", { map = { [false] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$raised" }, { 1, "$surface2" } } }, [true] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$accent" }, { 1, "$accent/c8" } } } } }), stroke = Draw.bind("btn.light", { map = { [false] = "$border", [true] = "$accent" } }), sw = 1 }
            :icon{ name = "bulb", size = 26, fill = Draw.bind("btn.light", { map = { [false] = "$text", [true] = "$onAccent" } }) }
            :text{ y = 54, text = "Salon", size = 12, weight = 600 }
            :text{ y = 70, text = Draw.bind("btn.light", { map = { [false] = "Wyłączone", [true] = "Włączone" } }), size = 10, fill = "$text2" }
        g:group{ x = 152, y = 64, press = 0.9, tap = { action = "btn.dim_step", label = Draw.bind("btn.dim", { format = "Kuchnia, jasność %d%%" }), area = { -40, -40, 80, 118 } } }
            :ellipse{ rx = 44, ry = 44, fill = { radial = { 0, 0, 44 }, stops = { { 0, "$accent/55" }, { 1, "$accent/00" } } }, opacity = Draw.bind("btn.dim_on", { map = { [false] = 0, [true] = 1 }, tween = 300 }) }
            :ellipse{ rx = 32, ry = 32, fill = Draw.bind("btn.dim_on", { map = { [false] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$raised" }, { 1, "$surface2" } } }, [true] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$accent" }, { 1, "$accent/c8" } } } } }), stroke = Draw.bind("btn.dim_on", { map = { [false] = "$border", [true] = "$accent" } }), sw = 1 }
            :ellipse{ rx = 38, ry = 38, arc = { -135, 135 }, stroke = "$border", sw = 3.5, cap = "round" }
            :ellipse{ rx = 38, ry = 38, arc = { -135, Draw.bind("btn.dim", { range = { 0, 100 }, to = { -135, 135 }, tween = 400 }) }, stroke = "#f2b544", sw = 3.5, cap = "round", show = Draw.bind("btn.dim", { range = { 0, 1 }, to = { 0, 1 } }) }
            :icon{ name = "sun", size = 24, fill = Draw.bind("btn.dim_on", { map = { [false] = "$text", [true] = "$onAccent" } }) }
            :text{ y = 54, text = "Kuchnia", size = 12, weight = 600 }
            :text{ y = 70, text = Draw.bind("btn.dim", { format = "%d%%" }), size = 10, fill = "$text2" }
        do
            local g2 = g:group{ x = 249, y = 64, press = 0.9, tap = { action = "btn.toggle", arg = "fan", label = Draw.bind("btn.fan", { map = { [false] = "Wentylator, wyłączony", [true] = "Wentylator, włączony" } }), state = Draw.bind("btn.fan"), area = { -40, -40, 80, 118 } } }
            g2:ellipse{ rx = 44, ry = 44, fill = { radial = { 0, 0, 44 }, stops = { { 0, "$accent/55" }, { 1, "$accent/00" } } }, opacity = Draw.bind("btn.fan", { map = { [false] = 0, [true] = 1 }, tween = 300 }) }
            g2:ellipse{ rx = 32, ry = 32, fill = Draw.bind("btn.fan", { map = { [false] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$raised" }, { 1, "$surface2" } } }, [true] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$accent" }, { 1, "$accent/c8" } } } } }), stroke = Draw.bind("btn.fan", { map = { [false] = "$border", [true] = "$accent" } }), sw = 1 }
            g2:group{ behave = { type = "spin", speed = Draw.bind("btn.fan", { map = { [false] = 0, [true] = 1.1 }, tween = 900 }) } }
                :icon{ name = "fan", size = 28, fill = Draw.bind("btn.fan", { map = { [false] = "$text", [true] = "$onAccent" } }) }
            g2:text{ y = 54, text = "Wentylator", size = 12, weight = 600 }
            g2:text{ y = 70, text = Draw.bind("btn.fan", { map = { [false] = "Wyłączony", [true] = "Bieg 2" } }), size = 10, fill = "$text2" }
        end
        g:group{ x = 346, y = 64, press = 0.9, tap = { action = "btn.toggle", arg = "lock", label = Draw.bind("btn.lock", { map = { [false] = "Drzwi, otwarte", [true] = "Drzwi, zamknięte" } }), state = Draw.bind("btn.lock"), area = { -40, -40, 80, 118 } } }
            :ellipse{ rx = 44, ry = 44, fill = { radial = { 0, 0, 44 }, stops = { { 0, "$accent/55" }, { 1, "$accent/00" } } }, opacity = Draw.bind("btn.lock", { map = { [false] = 0, [true] = 1 }, tween = 300 }) }
            :ellipse{ rx = 32, ry = 32, fill = Draw.bind("btn.lock", { map = { [false] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$raised" }, { 1, "$surface2" } } }, [true] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$accent" }, { 1, "$accent/c8" } } } } }), stroke = Draw.bind("btn.lock", { map = { [false] = "$border", [true] = "$accent" } }), sw = 1 }
            :icon{ name = Draw.bind("btn.lock", { map = { [false] = "unlock", [true] = "lock" } }), size = 24, fill = Draw.bind("btn.lock", { map = { [false] = "$text", [true] = "$onAccent" } }) }
            :text{ y = 54, text = "Drzwi", size = 12, weight = 600 }
            :text{ y = 70, text = Draw.bind("btn.lock", { map = { [false] = "Otwarte", [true] = "Zamknięte" } }), size = 10, fill = "$text2" }
    end
end
