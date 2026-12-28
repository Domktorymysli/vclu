-- The areas exposed objects name, sorted, as JSON
local seen, out = {}, {}
for _, h in pairs(ExposedObjects:list()) do
    local a = h.options and h.options.area
    if type(a) == "string" and a ~= "" and not seen[a] then
        seen[a] = true
        out[#out + 1] = a
    end
end
table.sort(out)
if #out == 0 then return "[]" end
return JSON.encode(out)
