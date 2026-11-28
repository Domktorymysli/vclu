--- RemoteFeatures - the user features picked on the Grenton page (#281), kept as objects
-- CLU<serial>.<name> (RemoteFeature) and read from their CLU every POLL_SECONDS, several
-- features of one CLU in one request.
--
-- Reading a feature a CLU does not have may reset it, so a name reaches a request with
-- others only after a read of it alone answered with its value: the page reads it once
-- (check) before it is saved, and after a load each feature is read alone first, reads
-- alone ALONE_SPACING_MS apart. No answer is only a backoff of the CLU (a lost datagram, a
-- CLU offline or restarting), and the request's features are read alone again. A feature is
-- paused for RETRY_SECONDS when it answers nil or an error, or when its read alone gets no
-- answer in SUSPECT_ROUNDS rounds in a row while the CLU answers the others; Sync now or a
-- saved config resumes it at once.
-- @module RemoteFeatures

RemoteFeatures = {}

RemoteFeatures.POLL_SECONDS = 5
--- Features in one request; with MAX_VALUE an answer stays below the CLU's 2047 characters
RemoteFeatures.MAX_PER_REQUEST = 8
RemoteFeatures.MAX_VALUE = 200
--- Bytes of one script; the CLU drops a request over 1472 bytes after encryption
RemoteFeatures.MAX_SCRIPT = 1200
--- A CLU that did not answer is asked again after 10 s, doubling up to BACKOFF_MAX
RemoteFeatures.BACKOFF_MAX = 300
--- Rounds in a row the CLU answers others but not a feature read alone before it is paused
RemoteFeatures.SUSPECT_ROUNDS = 3
--- A paused feature is read alone again after this long (s)
RemoteFeatures.RETRY_SECONDS = 600
--- Spacing (ms) of two requests to one CLU: it drops series of messages
RemoteFeatures.ALONE_SPACING_MS = 300
--- A poll chain running longer than this (s) is treated as lost
RemoteFeatures.STALE_SECONDS = 60

RemoteFeatures.enabled = false
RemoteFeatures.list = {}     -- configured features {clu, name, type}, in order
RemoteFeatures.objects = {}  -- path -> RemoteFeature made here
RemoteFeatures._down = {}    -- CLU_REMOTE -> {untilTime, backoff}
RemoteFeatures._timer = nil
RemoteFeatures._run = nil

--- Time in seconds (a seam for tests)
RemoteFeatures.now = os.time

local function warn(fmt, ...) Logger:getShared():warn("[Features] " .. fmt, ...) end
local function info(fmt, ...) Logger:getShared():info("[Features] " .. fmt, ...) end

--- The script that reads the named features: per feature type:length:value, a value cut at
-- MAX_VALUE (type then ends with +), "error" when getVar failed. No return: the CLU adds it.
-- @param names table Feature names (Lua identifiers)
-- @return string
function RemoteFeatures.readScript(names)
    local quoted = {}
    for i, n in ipairs(names) do quoted[i] = '"' .. n .. '"' end
    return '(function() local r = {} for _, n in ipairs({' .. table.concat(quoted, ",") .. '}) do '
        .. 'local ok, v = pcall(getVar, n) local t, s = "error", "" '
        .. 'if ok then t = type(v) s = tostring(v) end '
        .. 'if string.len(s) > ' .. RemoteFeatures.MAX_VALUE .. ' then local k = ' .. RemoteFeatures.MAX_VALUE .. ' '
        -- cut before a character, not inside one (a UTF-8 continuation byte is 128-191)
        .. 'while k > 0 and string.byte(s, k + 1) >= 128 and string.byte(s, k + 1) < 192 do k = k - 1 end '
        .. 's = string.sub(s, 1, k) t = t .. "+" end '
        .. 'r[#r + 1] = t .. ":" .. string.len(s) .. ":" .. s end return table.concat(r) end)()'
end

--- The answer to readScript as a list of {type, text, cut}, or nil and why it does not fit.
-- @param result string The CLU's answer
-- @param count number Features asked
function RemoteFeatures.parseAnswer(result, count)
    if type(result) ~= "string" or result == "" then return nil, "empty answer" end
    local out, pos = {}, 1
    for i = 1, count do
        local s, e, t, len = result:find("^(%a+%+?):(%d+):", pos)
        if not s then return nil, "unexpected answer: " .. result end
        len = tonumber(len)
        local text = result:sub(e + 1, e + len)
        if #text ~= len then return nil, "answer cut short: " .. result end
        local cut = t:sub(-1) == "+"
        if cut then t = t:sub(1, -2) end
        out[i] = { type = t, text = text, cut = cut }
        pos = e + len + 1
    end
    if not result:sub(pos):match("^%s*$") then return nil, "unexpected answer: " .. result end
    return out
end

-- An entry of parseAnswer as a value of its type, or nil
local function entryValue(entry)
    if entry.type == "string" then return entry.text end
    if entry.type == "boolean" then return entry.text == "true" end
    if entry.type == "number" then return CLU_REMOTE._number(entry.text) end
    return nil
end

local function validEntry(f)
    return type(f) == "table" and type(f.clu) == "string" and f.clu:match("^CLU%d+$")
        and type(f.name) == "string" and f.name:match("^[%a_][%w_]*$") and #f.name <= 64
        and RemoteFeature.TYPES[f.type] ~= nil
end

local function remoteCLU(id)
    local clu = rawget(_G, id)
    if type(clu) == "table" and getmetatable(clu) == CLU_REMOTE then return clu end
    return nil
end

--- Reads one feature alone, blocking, the way the page checks a name before saving it.
-- @param cluId string e.g. "CLU221000290"
-- @param name string Feature name
-- @return string JSON {type, value} or {error}
function RemoteFeatures.check(cluId, name)
    if not validEntry({ clu = cluId, name = name, type = "number" }) then
        return JSON.encode({ error = "the name must be a Lua identifier of at most 64 characters" })
    end
    local clu = remoteCLU(cluId)
    if not clu then return JSON.encode({ error = "no CLU " .. tostring(cluId) .. " in the imported project" }) end
    local result, err = clu:_ask("check(" .. name .. ")", RemoteFeatures.readScript({ name }))
    if err then return JSON.encode({ error = "the CLU did not answer: " .. tostring(err) }) end
    local entries, perr = RemoteFeatures.parseAnswer(result, 1)
    if not entries then return JSON.encode({ error = perr }) end
    local e = entries[1]
    if e.type == "nil" then
        return JSON.encode({ error = "the CLU has no user feature " .. name .. " (or its value is nil)" })
    end
    if e.type == "error" then return JSON.encode({ error = "the CLU could not read " .. name }) end
    local v = entryValue(e)
    if v == nil then return JSON.encode({ error = name .. " is a " .. e.type .. ", not a number, string or boolean" }) end
    return JSON.encode({ type = e.type, value = v })
end

--- Takes the configured features and whether Sync is on; makes and removes their objects.
-- @param features table Array of {clu, name, type}
-- @param enabled boolean Sync on
function RemoteFeatures.configure(features, enabled)
    local list, seen = {}, {}
    for _, f in ipairs(features or {}) do
        local path = validEntry(f) and f.clu .. "." .. f.name
        if path and not seen[path] then
            seen[path] = true
            list[#list + 1] = { clu = f.clu, name = f.name, type = f.type }
        elseif not path then
            warn("skipped a feature that is not CLU<serial> and a Lua name: %s.%s",
                tostring(type(f) == "table" and f.clu), tostring(type(f) == "table" and f.name))
        end
    end
    RemoteFeatures.list = list
    RemoteFeatures.enabled = enabled == true
    RemoteFeatures.attach()
    RemoteFeatures.resume()
    if RemoteFeatures.enabled and #list > 0 then
        RemoteFeatures.startTimer()
    else
        RemoteFeatures.stopTimer()
    end
end

local function drop(path, obj)
    if obj.unexpose then pcall(obj.unexpose, obj) end
    if _registry and _registry[path] == obj then _registry[path] = nil end
    if _nameIndex and _nameIndex[obj._name] == path then _nameIndex[obj._name] = nil end
    RemoteFeatures.objects[path] = nil
end

--- Makes the objects of configured features whose CLU is loaded and removes the others.
-- Runs on configure and after the proxy files load (the CLUs come from them).
function RemoteFeatures.attach()
    if not _registry then return end
    local wanted = {}
    for _, f in ipairs(RemoteFeatures.list) do wanted[f.clu .. "." .. f.name] = f end
    for path, obj in pairs(RemoteFeatures.objects) do
        local f = wanted[path]
        if not f or RemoteFeature.TYPES[f.type] ~= obj._type or remoteCLU(f.clu) ~= obj._clu then
            drop(path, obj)
        end
    end
    local added = false
    for _, f in ipairs(RemoteFeatures.list) do
        local path = f.clu .. "." .. f.name
        local clu = remoteCLU(f.clu)
        if clu and not RemoteFeatures.objects[path] then
            if _registry[path] ~= nil then
                warn("%s is an object of the project already; the feature is left out", path)
            else
                local obj = RemoteFeature:new(clu, f.name, f.type)
                -- the name index stays with an object of the project of the same name
                local prev = _nameIndex[f.name]
                registerObject(path, obj)
                if prev then _nameIndex[f.name] = prev end
                RemoteFeatures.objects[path] = obj
                added = true
            end
        end
    end
    -- after the load exposeRegistry has run: give a feature added now its handle
    if added and ExposedObjects and ExposedObjects._registryOptions then
        ExposedObjects:accessChanged()
    end
end

--- Reads the paused features again (Sync now, a saved config), each alone first.
function RemoteFeatures.resume()
    for _, obj in pairs(RemoteFeatures.objects) do
        obj._pausedUntil = nil
        obj._suspect = 0
        obj._checked = false
    end
    RemoteFeatures._down = {}
end

function RemoteFeatures.startTimer()
    if RemoteFeatures._timer then return end
    RemoteFeatures._timer = EventBus:getShared():setInterval(RemoteFeatures.poll, RemoteFeatures.POLL_SECONDS * 1000)
end

function RemoteFeatures.stopTimer()
    if RemoteFeatures._timer then
        EventBus:getShared():clearInterval(RemoteFeatures._timer)
        RemoteFeatures._timer = nil
    end
end

-- Requests of one CLU: the features read before packed within the limits, then each
-- feature not read yet alone (an answer before it shows the CLU is up)
local function requestsOf(clu, objs, out)
    local packed, alone = nil, {}
    for _, item in ipairs(objs) do
        if not item.obj._checked then
            alone[#alone + 1] = { clu = clu, items = { item }, alone = true }
        else
            local names = {}
            if packed then
                for i, it in ipairs(packed.items) do names[i] = it.obj._objId end
            end
            names[#names + 1] = item.obj._objId
            if packed and #packed.items < RemoteFeatures.MAX_PER_REQUEST
               and #RemoteFeatures.readScript(names) <= RemoteFeatures.MAX_SCRIPT then
                table.insert(packed.items, item)
            else
                packed = { clu = clu, items = { item } }
                out[#out + 1] = packed
            end
        end
    end
    -- one that got no answer alone last time goes last, so the others show whether the CLU is up
    for _, req in ipairs(alone) do
        if not req.items[1].obj._failedAlone then out[#out + 1] = req end
    end
    for _, req in ipairs(alone) do
        if req.items[1].obj._failedAlone then out[#out + 1] = req end
    end
end

local function cluDown(clu, err)
    local d = RemoteFeatures._down[clu]
    local backoff = math.min(RemoteFeatures.BACKOFF_MAX, d and d.backoff * 2 or 10)
    if not d then warn("%s did not answer (%s); asked again in %d s", tostring(clu.id), tostring(err), backoff) end
    RemoteFeatures._down[clu] = { untilTime = RemoteFeatures.now() + backoff, backoff = backoff }
end

-- Applies the answer to one request
local function apply(req, result)
    local entries, perr = RemoteFeatures.parseAnswer(result, #req.items)
    if not entries then
        warn("%s: %s", tostring(req.clu.id), tostring(perr))
        for _, item in ipairs(req.items) do item.obj._checked = false end
        return
    end
    for i, item in ipairs(req.items) do
        local obj, e = item.obj, entries[i]
        if RemoteFeatures.objects[item.path] == obj then
            obj._suspect = 0
            obj._failedAlone = false
            if e.type == "nil" or e.type == "error" then
                obj._checked = false
                obj._pausedUntil = RemoteFeatures.now() + RemoteFeatures.RETRY_SECONDS
                obj._pausedWhy = "missing"
                warn("%s: the CLU has no such user feature (%s); read again in %d s or on Sync now",
                    item.path, e.type, RemoteFeatures.RETRY_SECONDS)
            elseif e.type ~= obj._valueType then
                obj._checked = true
                if not obj._typeWarned then
                    obj._typeWarned = true
                    warn("%s is a %s on the CLU, added as a %s; add it again", item.path, e.type, obj._valueType)
                end
            else
                obj._checked = true
                if e.cut and not obj._cutWarned then
                    obj._cutWarned = true
                    warn("%s: only the first %d characters are read", item.path, RemoteFeatures.MAX_VALUE)
                end
                local value = entryValue(e)
                -- a write after the request was sent is newer than its answer
                if value ~= nil and not (obj._setSeq and obj._setSeq > req.seq) then
                    local ctx = { origin = "grenton", actor = "device:" .. tostring(req.clu.id) }
                    local old = obj._lastState
                    if old ~= nil and old ~= value then ctx = StateChange.reportContext(obj, value, ctx) end
                    local ok, err = pcall(StateChange.applyFrom, obj, ctx, obj.updateState, obj, value)
                    if not ok then warn("%s: %s", item.path, tostring(err)) end
                end
            end
        end
    end
end

--- One round: a request per CLU (more when it has many features), spaced like the
-- subscription's messages; skipped while a subscription chain sends to the CLUs.
function RemoteFeatures.poll()
    if not RemoteFeatures.enabled then return end
    local current = RemoteFeatures._run
    if current and os.time() - current.startedAt < RemoteFeatures.STALE_SECONDS then return end
    local rs = RemoteSubscription
    if rs and (rs._renewRun or rs._pollRun) then return end

    local now = RemoteFeatures.now()
    local paths = {}
    for path, obj in pairs(RemoteFeatures.objects) do
        if obj._pausedUntil and now >= obj._pausedUntil then obj._pausedUntil = nil end
        if not obj._pausedUntil then paths[#paths + 1] = path end
    end
    table.sort(paths)
    local byClu, cluOrder = {}, {}
    for _, path in ipairs(paths) do
        local obj = RemoteFeatures.objects[path]
        local d = RemoteFeatures._down[obj._clu]
        if not d or now >= d.untilTime then
            if not byClu[obj._clu] then
                byClu[obj._clu] = {}
                cluOrder[#cluOrder + 1] = obj._clu
            end
            table.insert(byClu[obj._clu], { path = path, obj = obj })
        end
    end
    local requests = {}
    for _, clu in ipairs(cluOrder) do requestsOf(clu, byClu[clu], requests) end
    if #requests == 0 then return end

    local delay = math.max(30, math.min(100, rs and rs.config.batchDelay or 50))
    local run = { startedAt = os.time(), failed = {}, answered = {} }
    RemoteFeatures._run = run

    local function finish()
        if RemoteFeatures._run ~= run then return end
        RemoteFeatures._run = nil
        -- a renew waited for this chain (RemoteSubscription.refreshAll)
        if rs and rs._renewAfterPoll then
            rs._renewAfterPoll = false
            EventBus:getShared():setTimeout(rs.refreshAll, delay)
        end
    end

    -- run.step, not a local: a caught error can split a closure's shared local (AGENTS.md)
    run.step = function(i)
        if RemoteFeatures._run ~= run then return end
        local req = requests[i]
        if not req then return finish() end
        if run.failed[req.clu] then return run.step(i + 1) end
        local names = {}
        for k, item in ipairs(req.items) do names[k] = item.obj._objId end
        req.seq = RemoteFeature.nextSeq()
        req.clu:executeAsync(RemoteFeatures.readScript(names), function(result, err)
            if err or result == nil then
                run.failed[req.clu] = true
                local obj = req.items[1].obj
                if req.alone then obj._failedAlone = true end
                if req.alone and run.answered[req.clu] then
                    -- the CLU answers the others but not this name, round after round: it may be
                    -- what stops the CLU
                    obj._suspect = (obj._suspect or 0) + 1
                    if obj._suspect >= RemoteFeatures.SUSPECT_ROUNDS then
                        obj._suspect = 0
                        obj._pausedUntil = RemoteFeatures.now() + RemoteFeatures.RETRY_SECONDS
                        obj._pausedWhy = "no_answer_alone"
                        warn("%s: no answer to a read of it alone in %d rounds while the CLU answers others; read again in %d s or on Sync now",
                            req.items[1].path, RemoteFeatures.SUSPECT_ROUNDS, RemoteFeatures.RETRY_SECONDS)
                    end
                else
                    cluDown(req.clu, err or "no answer")
                end
                -- which feature it was is not known: read them alone next time
                for _, item in ipairs(req.items) do item.obj._checked = false end
            else
                run.answered[req.clu] = true
                if RemoteFeatures._down[req.clu] then
                    info("%s answers again", tostring(req.clu.id))
                    RemoteFeatures._down[req.clu] = nil
                end
                local ok, e = pcall(apply, req, result)
                if not ok then warn("%s: %s", tostring(req.clu.id), tostring(e)) end
            end
            local nextReq = requests[i + 1]
            local wait = nextReq and nextReq.clu == req.clu and math.max(delay, RemoteFeatures.ALONE_SPACING_MS) or delay
            local timerId = EventBus:getShared():setTimeout(function() run.step(i + 1) end, wait)
            if not timerId or timerId < 0 then finish() end
        end)
    end
    run.step(1)
end

--- The features with their values, for the Grenton page.
-- @return string JSON array of {path, clu, name, type, value, state}
function RemoteFeatures.status()
    local out = {}
    for _, f in ipairs(RemoteFeatures.list) do
        local path = f.clu .. "." .. f.name
        local obj = RemoteFeatures.objects[path]
        local state = "waiting"
        if not obj then
            state = "no_clu"
        elseif obj._pausedUntil then
            state = obj._pausedWhy or "missing"
        elseif RemoteFeatures._down[obj._clu] then
            state = "no_answer"
        elseif obj._lastState ~= nil then
            state = "ok"
        end
        out[#out + 1] = { path = path, clu = f.clu, name = f.name, type = f.type,
            value = obj and obj._lastState, state = state }
    end
    return JSON.encode(out)
end

return RemoteFeatures
