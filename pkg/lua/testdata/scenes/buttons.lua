-- Okrągłe przyciski: pkg/scene/testdata/fixtures/buttons.json drawn with Draw.
-- Written by gen.go from the fixture; dashboard_scene_fixtures_test.go compares what it builds with it.
return function(s)
    s:size(400, 170)
    s:i18n{ en = {
        ["Bieg 2"] = "Speed 2",
        ["Drzwi"] = "Door",
        ["Drzwi, otwarte"] = "Door, unlocked",
        ["Drzwi, zamknięte"] = "Door, locked",
        ["Kuchnia"] = "Kitchen",
        ["Kuchnia, jasność %d%%"] = "Kitchen, brightness %d%%",
        ["Otwarte"] = "Unlocked",
        ["Salon"] = "Living room",
        ["Salon, światło wyłączone"] = "Living room, light off",
        ["Salon, światło włączone"] = "Living room, light on",
        ["Wentylator"] = "Fan",
        ["Wentylator, wyłączony"] = "Fan, off",
        ["Wentylator, włączony"] = "Fan, on",
        ["Wyłączone"] = "Off",
        ["Wyłączony"] = "Off",
        ["Włączone"] = "On",
        ["Zamknięte"] = "Locked",
    } }
    s:group{ x = 55, y = 64, press = 0.9, tap = { action = "toggle", arg = "light", label = Draw.bind("light", { map = { [false] = "Salon, światło wyłączone", [true] = "Salon, światło włączone" } }), state = Draw.bind("light"), area = { -40, -40, 80, 118 } } }
        :ellipse{ rx = 44, ry = 44, fill = { radial = { 0, 0, 44 }, stops = { { 0, "$accent/55" }, { 1, "$accent/00" } } }, opacity = Draw.bind("light", { map = { [false] = 0, [true] = 1 }, tween = 300 }) }
        :ellipse{ rx = 32, ry = 32, fill = Draw.bind("light", { map = { [false] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$raised" }, { 1, "$surface2" } } }, [true] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$accent" }, { 1, "$accent/c8" } } } } }), stroke = Draw.bind("light", { map = { [false] = "$border", [true] = "$accent" } }), sw = 1 }
        :icon{ name = "bulb", size = 26, fill = Draw.bind("light", { map = { [false] = "$text", [true] = "$onAccent" } }) }
        :text{ y = 54, text = "Salon", size = 12, weight = 600 }
        :text{ y = 70, text = Draw.bind("light", { map = { [false] = "Wyłączone", [true] = "Włączone" } }), size = 10, fill = "$text2" }
    s:group{ x = 152, y = 64, press = 0.9, tap = { action = "dim_step", label = Draw.bind("dim", { format = "Kuchnia, jasność %d%%" }), area = { -40, -40, 80, 118 } } }
        :ellipse{ rx = 44, ry = 44, fill = { radial = { 0, 0, 44 }, stops = { { 0, "$accent/55" }, { 1, "$accent/00" } } }, opacity = Draw.bind("dim_on", { map = { [false] = 0, [true] = 1 }, tween = 300 }) }
        :ellipse{ rx = 32, ry = 32, fill = Draw.bind("dim_on", { map = { [false] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$raised" }, { 1, "$surface2" } } }, [true] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$accent" }, { 1, "$accent/c8" } } } } }), stroke = Draw.bind("dim_on", { map = { [false] = "$border", [true] = "$accent" } }), sw = 1 }
        :ellipse{ rx = 38, ry = 38, arc = { -135, 135 }, stroke = "$border", sw = 3.5, cap = "round" }
        :ellipse{ rx = 38, ry = 38, arc = { -135, Draw.bind("dim", { range = { 0, 100 }, to = { -135, 135 }, tween = 400 }) }, stroke = "#f2b544", sw = 3.5, cap = "round", show = Draw.bind("dim", { range = { 0, 1 }, to = { 0, 1 } }) }
        :icon{ name = "sun", size = 24, fill = Draw.bind("dim_on", { map = { [false] = "$text", [true] = "$onAccent" } }) }
        :text{ y = 54, text = "Kuchnia", size = 12, weight = 600 }
        :text{ y = 70, text = Draw.bind("dim", { format = "%d%%" }), size = 10, fill = "$text2" }
    do
        local g = s:group{ x = 249, y = 64, press = 0.9, tap = { action = "toggle", arg = "fan", label = Draw.bind("fan", { map = { [false] = "Wentylator, wyłączony", [true] = "Wentylator, włączony" } }), state = Draw.bind("fan"), area = { -40, -40, 80, 118 } } }
        g:ellipse{ rx = 44, ry = 44, fill = { radial = { 0, 0, 44 }, stops = { { 0, "$accent/55" }, { 1, "$accent/00" } } }, opacity = Draw.bind("fan", { map = { [false] = 0, [true] = 1 }, tween = 300 }) }
        g:ellipse{ rx = 32, ry = 32, fill = Draw.bind("fan", { map = { [false] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$raised" }, { 1, "$surface2" } } }, [true] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$accent" }, { 1, "$accent/c8" } } } } }), stroke = Draw.bind("fan", { map = { [false] = "$border", [true] = "$accent" } }), sw = 1 }
        g:group{ behave = { type = "spin", speed = Draw.bind("fan", { map = { [false] = 0, [true] = 1.1 }, tween = 900 }) } }
            :icon{ name = "fan", size = 28, fill = Draw.bind("fan", { map = { [false] = "$text", [true] = "$onAccent" } }) }
        g:text{ y = 54, text = "Wentylator", size = 12, weight = 600 }
        g:text{ y = 70, text = Draw.bind("fan", { map = { [false] = "Wyłączony", [true] = "Bieg 2" } }), size = 10, fill = "$text2" }
    end
    s:group{ x = 346, y = 64, press = 0.9, tap = { action = "toggle", arg = "lock", label = Draw.bind("lock", { map = { [false] = "Drzwi, otwarte", [true] = "Drzwi, zamknięte" } }), state = Draw.bind("lock"), area = { -40, -40, 80, 118 } } }
        :ellipse{ rx = 44, ry = 44, fill = { radial = { 0, 0, 44 }, stops = { { 0, "$accent/55" }, { 1, "$accent/00" } } }, opacity = Draw.bind("lock", { map = { [false] = 0, [true] = 1 }, tween = 300 }) }
        :ellipse{ rx = 32, ry = 32, fill = Draw.bind("lock", { map = { [false] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$raised" }, { 1, "$surface2" } } }, [true] = { linear = { 0, -32, 0, 32 }, stops = { { 0, "$accent" }, { 1, "$accent/c8" } } } } }), stroke = Draw.bind("lock", { map = { [false] = "$border", [true] = "$accent" } }), sw = 1 }
        :icon{ name = Draw.bind("lock", { map = { [false] = "unlock", [true] = "lock" } }), size = 24, fill = Draw.bind("lock", { map = { [false] = "$text", [true] = "$onAccent" } }) }
        :text{ y = 54, text = "Drzwi", size = 12, weight = 600 }
        :text{ y = 70, text = Draw.bind("lock", { map = { [false] = "Otwarte", [true] = "Zamknięte" } }), size = 10, fill = "$text2" }
end
