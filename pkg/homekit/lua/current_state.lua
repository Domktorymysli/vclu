-- The state the Home app shows: the position for covers, the value otherwise;
-- "unknown" while the value is not reported or its CLU does not answer, "nil" when there
-- is nothing to show (a roller without a position). server.go appends return currentState(path).
local function currentState(path)
	local h = ExposedObjects:get(path)
	if not h then return "nil" end
	local o, v = h.object, h:_cachedValue()
	if v == nil or not h:isAvailable() then return "unknown" end
	if h.type == "cover" and type(o) == "table" and type(o.getPosition) == "function" then
		v = o:getPosition()
	end
	if type(v) == "boolean" then v = v and 1 or 0 end
	if type(v) ~= "number" then return "nil" end
	return tostring(v)
end
