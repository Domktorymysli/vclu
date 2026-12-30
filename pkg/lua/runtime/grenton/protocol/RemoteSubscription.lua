--- RemoteSubscription - Subscribe to state updates from real CLUs.
-- This module provides functionality to subscribe to object state changes on real
-- CLUs using the SYSTEM:clientRegister/clientDestroy mechanism.
-- It handles batching subscriptions, parsing incoming reports, and updating the
-- object registry with new values.
--
-- The subscription mechanism uses UDP communication to register with remote CLUs
-- and receive push notifications when object states change. Subscriptions have a
-- configurable TTL and are periodically re-registered to maintain the connection.
--
-- @module RemoteSubscription

RemoteSubscription = {}

--- Configuration for remote subscriptions
-- @table config
-- @field ttl number Default TTL (time-to-live) in seconds for subscriptions (default: 60)
-- @field batchSize number Entries per subscription (default: 4, MIN_BATCH_SIZE..MAX_BATCH_SIZE)
-- @field objectTypes table List of object types to subscribe to (default: {"DOUT", "DIN", "DIMM"})
-- @field enabled boolean Whether auto-subscription is enabled (default: true)
RemoteSubscription.config = {
    ttl = 60,                        -- Default TTL in seconds
    batchSize = 8,                   -- Entries per subscription (fewer sessions held per CLU)
    batchDelay = 50,                 -- ms delay between batches (30-100)
    objectTypes = {"DOUT", "DIN", "DIMM"},  -- Types to subscribe (legacy)
    enabled = false,                 -- Disabled by default; user must configure via UI
    whitelist = nil,                 -- Hash map of whitelisted paths (nil = nothing syncs)
    pollInterval = 30,               -- s between reads of objects followed by get
}

--- Minimum spacing (ms) between renew packets; below this the CLU drops them
RemoteSubscription.RENEW_MIN_SPACING_MS = 50

--- Range of config.batchSize; Object Manager itself registers 28 entries in one clientRegister
RemoteSubscription.MIN_BATCH_SIZE = 2
RemoteSubscription.MAX_BATCH_SIZE = 28

--- config.batchSize brought into MIN_BATCH_SIZE..MAX_BATCH_SIZE
function RemoteSubscription.batchSize()
    local n = tonumber(RemoteSubscription.config.batchSize) or 4
    return math.max(RemoteSubscription.MIN_BATCH_SIZE, math.min(RemoteSubscription.MAX_BATCH_SIZE, math.floor(n)))
end

--- autoSubscribe time budget per batch (s); a LAN round-trip plus batchDelay is ~0.1s
RemoteSubscription.SECONDS_PER_BATCH = 0.25

--- Active subscriptions table
-- Key format: "cluIP:sessionID", value contains subscription metadata
-- @table activeSubscriptions
RemoteSubscription.activeSubscriptions = {}

--- Timestamp of last completed autoSubscribe run
RemoteSubscription._lastSync = nil

--- Renew timer handle
RemoteSubscription._renewTimer = nil

--- Running renew chain {startedAt = os.time()} (nil = none); see refreshAll
RemoteSubscription._renewRun = nil

--- A renew chain running longer than this (s) is treated as lost
RemoteSubscription.RENEW_STALE_SECONDS = 60

--- Objects followed by get instead of a subscription (their class says "poll" for the CLU)
-- Key: path, value: {obj, clu, cluSerial, features}
RemoteSubscription.polled = {}

--- Poll timer handle and running poll chain {startedAt = os.time()}
RemoteSubscription._pollTimer = nil
RemoteSubscription._pollRun = nil

--- A poll chain running longer than this (s) is treated as lost
RemoteSubscription.POLL_STALE_SECONDS = 120

--- A renew waits for a running poll chain at most this long (s); the sessions' TTL is 60
RemoteSubscription.RENEW_WAIT_SECONDS = 20

--- Delay (ms) of the first poll after autoSubscribe, past its clientDestroy series
RemoteSubscription.POLL_FIRST_DELAY_MS = 1000

--- Paths subscribed whatever the Sync list says, also with Sync off (an output under
-- expose():maxOn: safety goes before the switch), path -> true
RemoteSubscription.followed = {}

--- Whether anything is subscribed: Sync on, or a followed path
function RemoteSubscription.on()
    return RemoteSubscription.config.enabled == true or next(RemoteSubscription.followed) ~= nil
end

--- autoSubscribe a second after the last call, so a series of changes costs one
function RemoteSubscription.resubscribeSoon()
    local bus = EventBus:getShared()
    if RemoteSubscription._followTimer then bus:clearInterval(RemoteSubscription._followTimer) end
    RemoteSubscription._followTimer = bus:setTimeout(function()
        RemoteSubscription._followTimer = nil
        RemoteSubscription.autoSubscribe()
    end, 1000)
end

--- Subscribes path next to the Sync list, also with Sync off; once the CLUs were subscribed,
-- again soon. With Sync off it keeps the renewals going.
-- @param path string Registry path, e.g. "CLU212345678.DOU0001"
function RemoteSubscription.follow(path)
    if RemoteSubscription.followed[path] then return end
    RemoteSubscription.followed[path] = true
    local cfg = RemoteSubscription.config
    if not cfg.enabled and not RemoteSubscription._renewTimer then RemoteSubscription.startRenewTimer() end
    if RemoteSubscription._lastSync and not (cfg.enabled and (cfg.whitelist or {})[path]) then
        RemoteSubscription.resubscribeSoon()
    end
end

--- Takes a path off the followed ones; the next autoSubscribe leaves it out.
-- @param path string Registry path
function RemoteSubscription.unfollow(path)
    RemoteSubscription.followed[path] = nil
end

--- A poll or renew postponed until the other chain ends (the two never interleave)
RemoteSubscription._pollAfterRenew = false
RemoteSubscription._renewAfterPoll = false

--- Entries autoSubscribe last meant to subscribe (nil before the first run); 0 means
-- every Sync object is polled, so no session is not a lost subscription
RemoteSubscription._subscribable = nil

--- Time (s) one autoSubscribe may spend on blocking get(17) questions
RemoteSubscription.FIRMWARE_CHECK_SECONDS = 30

--- Last plan logged per CLU and class, so each is logged once
RemoteSubscription._planLogged = {}

--- Session ID counter for generating unique session identifiers
-- @field nextSessionID number
RemoteSubscription.nextSessionID = 1

--- Generate a new unique session ID
-- Increments the internal session counter and returns the new ID
-- @return number The newly generated session ID
function RemoteSubscription.generateSessionID()
    local id = RemoteSubscription.nextSessionID
    RemoteSubscription.nextSessionID = id + 1
    return id
end

--- Convert numeric IP (uint32) to dotted string format
-- If input is already a string, returns it unchanged
-- @param numIP number|string IP address as uint32 or dotted string
-- @return string IP address in dotted decimal notation (e.g., "192.168.1.1")
local function numericIPToString(numIP)
    if type(numIP) == "string" then
        return numIP
    end
    local b1 = math.floor(numIP / 16777216) % 256
    local b2 = math.floor(numIP / 65536) % 256
    local b3 = math.floor(numIP / 256) % 256
    local b4 = numIP % 256
    return string.format("%d.%d.%d.%d", b1, b2, b3, b4)
end

--- Serialize a table of subscriptions for Lua command
-- Converts subscription table to format: {{objectId, featureIndex}, {objectId, featureIndex}, ...}
-- @param subs table Array of subscription objects with objId and featureIndex fields
-- @return string Serialized subscription string suitable for SYSTEM:clientRegister
local function serializeSubscriptions(subs)
    local parts = {}
    for _, sub in ipairs(subs) do
        if sub.userFeature then
            -- a user feature by its name, as Object Manager sends it (a Lua identifier, checked)
            table.insert(parts, '"' .. sub.objId .. '"')
        else
            table.insert(parts, string.format("{%s, %d}", sub.objId, sub.featureIndex))
        end
    end
    return "{" .. table.concat(parts, ", ") .. "}"
end

--- The CLU_REMOTE of a session (from its objects), or nil
local function cluOf(sub)
    if sub.clu == nil then
        sub.clu = false
        for _, o in ipairs(sub.objects or {}) do
            local obj = _registry and _registry[tostring(sub.cluSerial) .. "." .. tostring(o.objId)]
            local clu = type(obj) == "table" and rawget(obj, "_clu")
            if type(clu) == "table" and clu._answered then
                sub.clu = clu
                break
            end
        end
    end
    return sub.clu or nil
end

--- Parse values string from clientReport
-- Handles simple values like {1,0,0.5,23.4}, nested structures like {0,0,{0,0,0,0},5} and
-- quoted texts ("off", "a,b}"), which stay quoted; nil stays the word nil, so every entry
-- keeps its place. Mirrors parseClientReportValues in pkg/server.
-- @param valuesStr string Raw values string from clientReport with outer braces
-- @return table Array of parsed values (numbers, or strings as reported)
local function parseValues(valuesStr)
    local values = {}
    -- Remove outer braces if present; the CLU's answer can end with a newline (\n\r)
    local clean = valuesStr:match("^%s*(.-)%s*$"):gsub("^{", ""):gsub("}$", "")

    Logger:getShared():debug("[parseValues] input: '%s' -> clean: '%s'", valuesStr, clean)

    local function add(token)
        local trimmed = token:match("^%s*(.-)%s*$")
        if trimmed ~= "" then
            values[#values + 1] = tonumber(trimmed) or trimmed
        end
    end

    -- index of each top-level comma, outside braces and quotes
    local depth, quoted, start = 0, false, 1
    local i, n = 1, #clean
    while i <= n do
        local char = clean:sub(i, i)
        if quoted then
            if char == "\\" then
                i = i + 1
            elseif char == '"' then
                quoted = false
            end
        elseif char == '"' then
            quoted = true
        elseif char == "{" then
            depth = depth + 1
        elseif char == "}" then
            depth = depth - 1
        elseif char == "," and depth == 0 then
            add(clean:sub(start, i - 1))
            start = i + 1
        end
        i = i + 1
    end
    add(clean:sub(start))

    return values
end

--- Subscribe to objects on remote CLU
-- Sends a clientRegister command to the target CLU and stores subscription metadata.
-- Returns initial values for all subscribed objects.
-- @param cluIP string|number IP address of the CLU (dotted string or uint32)
-- @param objects table Array of subscription objects with objId and featureIndex fields (max 4)
-- @param cluSerial string CLU serial number for registry lookup (e.g., "CLU212345678")
-- @return number|nil sessionID Session ID for this subscription, or nil on error
-- @return table|string initialValues Array of initial values, or error message on failure
function RemoteSubscription.subscribe(cluIP, objects, cluSerial)
    -- Validate batch size
    if #objects > RemoteSubscription.batchSize() then
        return nil, "max " .. RemoteSubscription.batchSize() .. " entries per subscription"
    end

    -- Convert IP if numeric
    local targetIP = numericIPToString(cluIP)

    -- Generate session ID
    local sessionID = RemoteSubscription.generateSessionID()

    -- Get vCLU IP (from global or fallback)
    local vcluIP = __vclu_ip or "0.0.0.0"

    -- Build subscriptions table for Lua command
    local subsStr = serializeSubscriptions(objects)

    -- Build the clientRegister script
    local script = string.format(
        "SYSTEM:clientRegister('%s', %d, %d, %s)",
        vcluIP, 4344, sessionID, subsStr
    )

    -- debug, not info: a reload fires one of these per batch (dozens in a row).
    -- NOTE: Logger:debug is an unconditional print() — there is no level gating,
    -- so this does NOT reduce how many lines reach the log ring. What it does is
    -- tag them [DEBUG] so vclu_logs(level:"info") can filter them out. The ring
    -- still evicts at the same rate; fixing that needs a real level gate.
    -- The per-reload summary is still logged at info by the caller.
    Logger:getShared():debug("[RemoteSub] Subscribing to %s: session=%d, objects=%d",
        targetIP, sessionID, #objects)
    Logger:getShared():debug("[RemoteSub] Script: %s", script)

    -- Send to real CLU via encrypted UDP
    if not __go_send_command then
        return nil, "__go_send_command not available"
    end

    local delay = math.max(30, math.min(100, RemoteSubscription.config.batchDelay or 50))
    local result, err = __go_send_command(targetIP, script, delay)
    if err then
        Logger:getShared():error("[RemoteSub] Subscribe failed: %s", tostring(err))
        -- the register may have arrived and only its answer got lost
        RemoteSubscription.destroyLater({ { cluIP = targetIP, sessionID = sessionID } })
        return nil, err
    end

    Logger:getShared():debug("[RemoteSub] Response: %s", tostring(result))

    -- Parse response: clientReport:sessionID:{values}
    local reportSid, valuesStr = result:match("clientReport:(%d+):(.+)")
    if not reportSid then
        Logger:getShared():error("[RemoteSub] Invalid response format: %s", tostring(result))
        RemoteSubscription.destroyLater({ { cluIP = targetIP, sessionID = sessionID } })
        return nil, "invalid response format"
    end

    -- Store subscription metadata
    local key = targetIP .. ":" .. sessionID
    RemoteSubscription.activeSubscriptions[key] = {
        cluIP = targetIP,
        cluSerial = cluSerial,
        sessionID = sessionID,
        objects = objects,
        registeredAt = os.time(),
        expiresAt = os.time() + RemoteSubscription.config.ttl,
    }

    -- Parse and return initial values
    local initialValues = parseValues(valuesStr)

    -- debug for the same reason as the "Subscribing" line above: one per batch.
    -- Diagnostic note: this was the only place reporting how many values a CLU
    -- actually returned. The info-level summary counts REQUESTED objects, so a CLU
    -- that accepts a subscription and answers with 0 values is now only visible
    -- at debug level.
    Logger:getShared():debug("[RemoteSub] Subscribed to %s: session=%d, got %d values",
        targetIP, sessionID, #initialValues)

    -- Update registry with initial values
    RemoteSubscription.updateRegistry(targetIP, sessionID, initialValues)

    return sessionID, initialValues
end

--- Re-register subscription before TTL expires
-- Sends clientRegister (not clientRefresh) so the CLU keeps the session alive. A live
-- session gets no push; an expired one is recreated and pushes current states.
-- Fire-and-forget via noreply: the CLU answers with the session's current values and Go hands
-- them to applyRenewAnswer, which corrects a state whose report was lost.
-- @param cluIP string|number IP address of the CLU (dotted string or uint32)
-- @param sessionID number Session ID to re-register
-- @return true|nil success True on send, nil on error
-- @return string|nil error Error message if send failed
function RemoteSubscription.refresh(cluIP, sessionID)
    local targetIP = numericIPToString(cluIP)
    local vcluIP = __vclu_ip or "0.0.0.0"

    -- Look up subscription to get objects list
    local key = targetIP .. ":" .. sessionID
    local sub = RemoteSubscription.activeSubscriptions[key]
    if not sub then
        return nil, "subscription not found: " .. key
    end

    local subsStr = serializeSubscriptions(sub.objects)
    local script = string.format(
        "SYSTEM:clientRegister('%s', %d, %d, %s)",
        vcluIP, 4344, sessionID, subsStr
    )

    Logger:getShared():debug("[RemoteSub] Re-registering %s: session=%d, objects=%d",
        targetIP, sessionID, #sub.objects)

    if not __go_send_command_noreply then
        return nil, "no command sender available"
    end

    -- The last renewal got no answer and the CLU said nothing else since: it is unreachable
    local clu = cluOf(sub)
    if clu and sub.renewMarks and sub.renewAnswers == clu._answers then clu:_unreachable() end
    sub.renewAnswers = clu and clu._answers

    -- What was published before sending; applyRenewAnswer keeps anything newer
    local marks = {}
    for i, objInfo in ipairs(sub.objects) do
        local obj = _registry and _registry[tostring(sub.cluSerial) .. "." .. objInfo.objId]
        marks[i] = obj and StateChange.mark(obj) or 0
    end
    sub.renewMarks = marks

    local ok, err = __go_send_command_noreply(targetIP, script)
    if not ok then
        sub.renewMarks = nil
        Logger:getShared():error("[RemoteSub] Re-register failed: %s", tostring(err))
        return nil, err
    end

    -- Update expiry time
    sub.expiresAt = os.time() + RemoteSubscription.config.ttl

    return true
end

--- Sends clientDestroy without waiting: some CLUs never answer it, so no answer is not an error
local function sendDestroy(targetIP, sessionID)
    if not __go_send_command_noreply then return end
    local script = string.format(
        "SYSTEM:clientDestroy('%s', %d, %d)",
        __vclu_ip or "0.0.0.0", 4344, sessionID
    )
    local ok, err = __go_send_command_noreply(targetIP, script)
    if not ok then
        Logger:getShared():debug("[RemoteSub] clientDestroy to %s (session=%d) not sent: %s",
            targetIP, sessionID, tostring(err))
    end
end

--- Destroy subscription (fire-and-forget, best-effort)
-- @param cluIP string|number IP address of the CLU (dotted string or uint32)
-- @param sessionID number Session ID to destroy
-- @return true
function RemoteSubscription.destroy(cluIP, sessionID)
    local targetIP = numericIPToString(cluIP)
    Logger:getShared():info("[RemoteSub] Destroying subscription %s: session=%d", targetIP, sessionID)
    RemoteSubscription.activeSubscriptions[targetIP .. ":" .. sessionID] = nil
    RemoteSubscription.destroyLater({ { cluIP = targetIP, sessionID = sessionID } })
    return true
end

--- Sessions waiting for their clientDestroy {cluIP, sessionID}; see destroyLater
RemoteSubscription._destroyQueue = {}
RemoteSubscription._destroyRunning = false
RemoteSubscription._destroyAt = 0
RemoteSubscription._destroyGen = 0

--- A renew or poll waiting for the destroy chain to end (they send to the same CLUs)
RemoteSubscription._renewAfterDestroy = false
RemoteSubscription._pollAfterDestroy = false

--- A destroy chain whose timer never fired (cleared timers) counts as ended after this (s)
RemoteSubscription.DESTROY_STALE_SECONDS = 10

local function destroyBusy()
    return RemoteSubscription._destroyRunning
        and os.time() - RemoteSubscription._destroyAt < RemoteSubscription.DESTROY_STALE_SECONDS
end

--- Queues clientDestroy for sessions already dropped locally; sent one per spacing (a CLU
-- drops packets sent back-to-back). An idle queue sends the first one right away.
-- @param sessions table Array of {cluIP, sessionID}
function RemoteSubscription.destroyLater(sessions)
    local queue = RemoteSubscription._destroyQueue
    for _, s in ipairs(sessions) do
        queue[#queue + 1] = { cluIP = numericIPToString(s.cluIP), sessionID = s.sessionID }
    end
    if #queue == 0 or destroyBusy() then return end

    local delay = math.max(RemoteSubscription.RENEW_MIN_SPACING_MS,
        math.min(100, RemoteSubscription.config.batchDelay or 50))
    local function schedule(fn)
        local timerId = EventBus:getShared():setTimeout(fn, delay)
        if not timerId or timerId < 0 then
            Logger:getShared():warn("[RemoteSub] Destroy timer rejected, %d sessions left to their TTL",
                #RemoteSubscription._destroyQueue)
            RemoteSubscription._destroyQueue = {}
            RemoteSubscription._destroyRunning = false
            RemoteSubscription._afterDestroy()
        end
    end
    -- the chain ends one spacing after its last send, so the next series starts spaced too
    -- a chain taken over as stale ends at its next timer, so two never run side by side
    RemoteSubscription._destroyGen = RemoteSubscription._destroyGen + 1
    local gen = RemoteSubscription._destroyGen
    local function step()
        if RemoteSubscription._destroyGen ~= gen then return end
        local s = table.remove(RemoteSubscription._destroyQueue, 1)
        if not s then
            RemoteSubscription._destroyRunning = false
            return RemoteSubscription._afterDestroy()
        end
        RemoteSubscription._destroyAt = os.time()
        sendDestroy(s.cluIP, s.sessionID)
        schedule(step)
    end
    RemoteSubscription._destroyRunning = true
    RemoteSubscription._destroyAt = os.time()
    step()
end

--- Runs the renew and poll that waited for the destroy chain (a renew first; a poll waits for it)
function RemoteSubscription._afterDestroy()
    local renew, poll = RemoteSubscription._renewAfterDestroy, RemoteSubscription._pollAfterDestroy
    RemoteSubscription._renewAfterDestroy = false
    RemoteSubscription._pollAfterDestroy = false
    if renew then RemoteSubscription.refreshAll() end
    if poll then RemoteSubscription.pollAll() end
end

--- Handle incoming clientReport from Go
-- Called when port 4344 receives a push notification from the remote CLU.
-- Parses the values and updates the object registry.
-- @param cluIP string IP address of the CLU sending the report
-- @param sessionID number Session ID associated with this report
-- @param valuesStr string Raw values string from the clientReport
function RemoteSubscription.handleReport(cluIP, sessionID, valuesStr)
    Logger:getShared():debug("[RemoteSub] ClientReport from %s: session=%d, values=%s",
        cluIP, sessionID, valuesStr)

    -- Parse values
    local values = parseValues(valuesStr)

    -- Update registry
    RemoteSubscription.updateRegistry(cluIP, sessionID, values)
end

local storeValue

--- Applies one reported feature value to the object at registryKey (a report or a poll).
-- @param registryKey string Object path, e.g. "CLU220000592.DOU0001"
-- @param objInfo table {objId, featureIndex}
-- @param newValue any The value as the CLU reported it
-- @param ctx table StateChange context
local function applyValue(registryKey, objInfo, newValue, ctx)
    local obj = _registry and _registry[registryKey]
    if not obj then return end

    -- A roller reports its position and its movement; only one is the value
    if obj.fromFeature then
        newValue = obj:fromFeature(objInfo.featureIndex or 0, newValue)
    end
    if newValue ~= nil then storeValue(registryKey, objInfo, obj, newValue, ctx) end
end

-- Makes newValue the object's value and publishes it when it changed
function storeValue(registryKey, objInfo, obj, newValue, ctx)
    obj._lastSeen = os.time()
    -- every report counts, the same value too: a CLU repeats it only in renewal answers
    obj._reports = (obj._reports or 0) + 1

    local oldValue = obj._lastState

    -- Dead-band for analog sensors: skip noise < 0.1
    if type(newValue) == "number" and type(oldValue) == "number" and not objInfo.userFeature
       and objInfo.objId:sub(1, 3) == "ANA"
       and math.abs(newValue - oldValue) < 0.1 then
        return
    end

    -- Use updateState() to handle validation and events
    local mark = StateChange.mark(obj)
    local objCtx = ctx
    if oldValue ~= nil and oldValue ~= newValue then objCtx = StateChange.reportContext(obj, newValue, ctx) end
    if obj.updateState then
        StateChange.applyFrom(obj, objCtx, obj.updateState, obj, newValue)
    else
        obj._lastState = newValue
    end

    -- An exposed object's onChange callback may have published already
    if obj._lastState ~= oldValue then
        obj._lastEvent = os.time()
        if not StateChange.publishedSince(obj, mark) then
            StateChange.publish(registryKey, obj, oldValue, obj._lastState, objCtx)
        end
    end
end

--- Update registry with received values
-- Looks up the subscription metadata and updates each subscribed object in the registry.
-- Publishes state changes to StateBus/MQTT if the value changed.
-- @param cluIP string IP address of the CLU
-- @param sessionID number Session ID for the subscription
-- @param values table Array of new values corresponding to subscribed objects
-- @param skip table|nil skip[i] = true leaves the i-th object as it is
function RemoteSubscription.updateRegistry(cluIP, sessionID, values, skip)
    local key = cluIP .. ":" .. sessionID
    local sub = RemoteSubscription.activeSubscriptions[key]

    if not sub then
        Logger:getShared():warn("[RemoteSub] Unknown subscription: %s:%d", cluIP, sessionID)
        return
    end

    local clu = cluOf(sub)
    if clu then clu:_answered() end

    -- A clientReport is the CLU telling us its state
    local ctx = { origin = "grenton", actor = "device:" .. tostring(sub.cluSerial) }

    -- Update each object in registry; a skipped entry is left as it is, its movement included.
    -- A value made of several features (reportedValue) is taken once all of them are in.
    local made = {}
    for i, objInfo in ipairs(sub.objects) do
        if values[i] == nil then
            break
        end
        if not (skip and skip[i]) then
            local path = sub.cluSerial .. "." .. objInfo.objId
            applyValue(path, objInfo, values[i], ctx)
            local obj = _registry and _registry[path]
            if obj and obj.reportedValue and not made[path] then
                made[path] = true
                made[#made + 1] = { path = path, info = objInfo, obj = obj }
            end
        end
    end
    for _, m in ipairs(made) do
        local value = m.obj:reportedValue()
        if value ~= nil then storeValue(m.path, m.info, m.obj, value, ctx) end
    end
end

--- Apply the CLU's answer to a renewal sent by refresh(): the session's current values.
-- Corrects a state whose report was lost. An object published after the renewal was sent
-- (a local write or a push) keeps its state: the answer is older.
-- @param cluIP string IP address the renewal was sent to
-- @param sessionID number Session ID from the answer
-- @param values table Array of values, as in a report
function RemoteSubscription.applyRenewAnswer(cluIP, sessionID, values)
    local sub = RemoteSubscription.activeSubscriptions[cluIP .. ":" .. sessionID]
    local clu = sub and cluOf(sub)
    if clu then clu:_answered() end
    local marks = sub and sub.renewMarks
    if not marks or #values ~= #sub.objects then return end
    sub.renewMarks = nil

    local skip = {}
    for i, objInfo in ipairs(sub.objects) do
        local obj = _registry and _registry[tostring(sub.cluSerial) .. "." .. objInfo.objId]
        skip[i] = obj ~= nil and StateChange.publishedSince(obj, marks[i])
    end
    RemoteSubscription.updateRegistry(cluIP, sessionID, values, skip)
end

--- Logs, once per CLU and class (and again when it changes), the CLU's firmware and how
-- an object with a firmware plan (obj:_plan()) is followed.
local function logPlan(cluSerial, obj)
    local clu = obj._clu
    local version, follow = obj:_plan()
    local fw = clu.firmware and clu:firmware()
    if not fw then
        fw = clu._firmwareAnswered and "unknown, answer to get(17) is not a version" or "unknown, no answer to get(17)"
    end
    local om = clu._omFirmwareKey and clu:_omFirmwareKey()
    local line = string.format("CLU %s firmware %s (om.lua %s): %s v%s, %s", tostring(cluSerial),
        fw, om or "-", tostring(obj._type), tostring(version), tostring(follow))
    local key = tostring(cluSerial) .. "/" .. tostring(obj._type)
    if RemoteSubscription._planLogged[key] ~= line then
        RemoteSubscription._planLogged[key] = line
        Logger:getShared():info("[RemoteSub] %s", line)
    end
end

--- Longest clientRegister script (bytes): the CLU drops a request over 1472 bytes after
-- encryption, and 28 user feature names of 64 characters pass it
RemoteSubscription.MAX_SCRIPT = 1100

--- Entries in sessions of at most config.batchSize, each script within MAX_SCRIPT.
-- @param objects table Entries {objId, featureIndex} or {objId, userFeature}
-- @return table Array of batches
function RemoteSubscription.batches(objects)
    local batchSize = RemoteSubscription.batchSize()
    local prefix = #string.format("SYSTEM:clientRegister('%s', %d, %d, )", __vclu_ip or "255.255.255.255", 4344, 999999)
    local out, batch = {}, {}
    for _, entry in ipairs(objects) do
        batch[#batch + 1] = entry
        if #batch > 1 and (#batch > batchSize or prefix + #serializeSubscriptions(batch) > RemoteSubscription.MAX_SCRIPT) then
            batch[#batch] = nil
            out[#out + 1] = batch
            batch = { entry }
        end
    end
    if #batch > 0 then out[#out + 1] = batch end
    return out
end

--- Subscribes objects of one CLU in batches of config.batchSize; stops at the first failure
-- and forgets the CLU's firmware (it may come back with another).
-- @return number sessions, number entries subscribed, boolean all subscribed
local function subscribeBatches(cluIP, cluSerial, clu, objects)
    local sessions, entries = 0, 0
    for _, batch in ipairs(RemoteSubscription.batches(objects)) do

        local sessionID, err = RemoteSubscription.subscribe(cluIP, batch, cluSerial)
        if sessionID then
            sessions = sessions + 1
            entries = entries + #batch
        else
            Logger:getShared():error("[RemoteSub] Failed to subscribe to %s: %s — skipping remaining batches",
                cluIP, tostring(err))
            if clu and clu._forgetFirmware then clu:_forgetFirmware() end
            if clu and clu._unreachable then clu:_unreachable() end
            return sessions, entries, false
        end
    end
    return sessions, entries, true
end

--- Auto-subscribe to whitelisted remote objects
-- Uses whitelist from config to determine which objects to subscribe to.
-- If no whitelist is configured, nothing syncs.
local autoSubscribe

--- Runs without the callback limit (#114): it blocks on CLU answers within budgets of its
-- own, and cut half-way it would leave the CLUs after the cut unsubscribed.
function RemoteSubscription.autoSubscribe()
    if __vclu_without_limit then return __vclu_without_limit(autoSubscribe) end
    return autoSubscribe()
end

autoSubscribe = function()
    if not RemoteSubscription.on() then
        Logger:getShared():debug("[RemoteSub] Sync disabled, skipping")
        return
    end

    -- the Sync list, the user features picked on the Grenton page and outputs under maxOn
    local wl = {}
    if RemoteSubscription.config.enabled then
        for path in pairs(RemoteSubscription.config.whitelist or {}) do wl[path] = true end
        for path in pairs(RemoteFeatures and RemoteFeatures.objects or {}) do wl[path] = true end
    end
    for path in pairs(RemoteSubscription.followed) do wl[path] = true end
    if not next(wl) then
        Logger:getShared():info("[RemoteSub] No objects in whitelist, skipping")
        return
    end

    if not _registry then
        Logger:getShared():warn("[RemoteSub] Registry not available")
        return
    end

    Logger:getShared():info("[RemoteSub] Starting auto-subscribe (whitelist mode)...")

    -- Save old subscriptions, clear table AFTER new ones are registered
    -- This prevents "Unknown subscription" warnings during the transition window
    local oldSubs = RemoteSubscription.activeSubscriptions
    local oldCount = 0
    for _ in pairs(oldSubs) do oldCount = oldCount + 1 end
    RemoteSubscription.activeSubscriptions = {}

    -- Sorted so batches (and session contents) are the same on every run
    local paths = {}
    for path, _ in pairs(wl) do paths[#paths + 1] = path end
    table.sort(paths)

    -- Group whitelisted objects by CLU
    local cluObjects = {}  -- key = cluIP, value = {cluSerial, clu, objects}
    local cluOrder = {}
    local polled = {}
    local spacing = math.max(30, math.min(100, RemoteSubscription.config.batchDelay or 50))
    local checkStart = os.time()

    for _, path in ipairs(paths) do
        local cluId = path:match("^(.-)%.(.+)$")
        local obj = _registry and _registry[path]

        if obj and obj._clu and obj._clu.address then
            local cluIP = numericIPToString(obj._clu.address)

            if not cluObjects[cluIP] then
                cluObjects[cluIP] = {
                    cluSerial = cluId,
                    clu = obj._clu,
                    objects = {}
                }
                cluOrder[#cluOrder + 1] = cluIP
            end

            -- A class whose features depend on the CLU's firmware needs it asked first
            local follow = "subscribe"
            if obj._plan then
                -- Blocking once per CLU in a Lua state, within the budget; later the poll asks
                local clu = obj._clu
                if clu._checkFirmware and not clu._firmwareAsked and not clu:firmware()
                   and os.time() - checkStart <= RemoteSubscription.FIRMWARE_CHECK_SECONDS then
                    clu._firmwareAsked = true
                    clu:_checkFirmware(spacing)
                end
                follow = select(2, obj:_plan())
                logPlan(cluId, obj)
            end

            local features = obj.subscribeFeatures and obj:subscribeFeatures() or {0}
            if obj._isFeature then
                -- a user feature is one entry, its name
                if RemoteFeatures and RemoteFeatures.objects[path] == obj then
                    table.insert(cluObjects[cluIP].objects, { objId = obj._objId, userFeature = true })
                end
            elseif follow == "poll" then
                polled[path] = { obj = obj, clu = obj._clu, cluSerial = cluId, features = features }
            else
                for _, featureIndex in ipairs(features) do
                    table.insert(cluObjects[cluIP].objects, {
                        objId = obj._objId,
                        featureIndex = featureIndex
                    })
                end
            end
        end
    end

    -- Subscribe to each CLU in batches
    local totalSubscriptions = 0
    local totalObjects = 0
    local skippedCLUs = 0
    local startTime = os.time()
    local subscribable = 0
    local batchSize = RemoteSubscription.batchSize()

    -- Each batch is a blocking round-trip plus batchDelay, so the budget grows with the work
    local totalBatches = 0
    for _, cluData in pairs(cluObjects) do
        totalBatches = totalBatches + #RemoteSubscription.batches(cluData.objects)
    end
    local maxTotalSeconds = math.max(30, math.ceil(totalBatches * RemoteSubscription.SECONDS_PER_BATCH))

    for idx, cluIP in ipairs(cluOrder) do
        local cluData = cluObjects[cluIP]
        if os.time() - startTime > maxTotalSeconds then
            local remaining = #cluOrder - idx + 1
            skippedCLUs = skippedCLUs + remaining
            Logger:getShared():warn("[RemoteSub] Total timeout (%ds) exceeded, skipping %d remaining CLUs",
                maxTotalSeconds, remaining)
            break
        end

        local objects = cluData.objects
        local cluSerial = cluData.cluSerial or "UNKNOWN"

        if #objects > 0 then
            Logger:getShared():info("[RemoteSub] CLU %s (%s): %d objects to subscribe", cluSerial, cluIP, #objects)
        end
        subscribable = subscribable + #objects

        local sessions, entries, ok = subscribeBatches(cluIP, cluSerial, cluData.clu, objects)
        totalSubscriptions = totalSubscriptions + sessions
        totalObjects = totalObjects + entries
        if not ok then skippedCLUs = skippedCLUs + 1 end
    end
    RemoteSubscription._subscribable = subscribable

    -- Now destroy old subscriptions (fire-and-forget after new ones are active), spaced
    if oldCount > 0 then
        local old = {}
        for _, sub in pairs(oldSubs) do old[#old + 1] = { cluIP = sub.cluIP, sessionID = sub.sessionID } end
        table.sort(old, function(a, b) return a.sessionID < b.sessionID end)
        RemoteSubscription.destroyLater(old)
        Logger:getShared():info("[RemoteSub] Cleaned up %d old subscriptions", #old)
    end

    RemoteSubscription.polled = polled
    if next(polled) then
        RemoteSubscription.startPollTimer()
    else
        RemoteSubscription.stopPollTimer()
    end

    RemoteSubscription._lastSync = os.time()

    Logger:getShared():info("[RemoteSub] Auto-subscribe complete: %d subscriptions, %d objects, %d CLUs skipped (%.0fs)",
        totalSubscriptions, totalObjects, skippedCLUs, os.difftime(os.time(), startTime))
end

--- Get sync status for API
-- Returns JSON string with subscription count, object count, last sync time, and last events.
-- @return string JSON-encoded status object
function RemoteSubscription.getStatus()
    local count, objects = 0, 0
    for _, sub in pairs(RemoteSubscription.activeSubscriptions) do
        count = count + 1
        objects = objects + #sub.objects
    end
    -- Collect states and last event timestamps for whitelisted objects
    local lastEvents = {}
    local states = {}
    local wl = RemoteSubscription.config.whitelist
    if _registry and wl then
        for path, _ in pairs(wl) do
            local obj = _registry[path]
            if obj then
                if obj._lastEvent then
                    lastEvents[path] = obj._lastEvent
                end
                if obj._lastState ~= nil then
                    states[path] = obj._lastState
                end
            end
        end
    end
    local polledCount = 0
    for _ in pairs(RemoteSubscription.polled) do polledCount = polledCount + 1 end
    return JSON.encode({
        subscriptions = count,
        objects = objects,
        polled = polledCount,
        lastSync = RemoteSubscription._lastSync,
        lastEvents = lastEvents,
        states = states,
    })
end

--- Re-register all active subscriptions (periodic renew).
-- Sends clientRegister for each active subscription so the CLU keeps it alive.
-- Falls back to autoSubscribe only on failure.
-- Sends are chained with a delay (gap survives RunLoop stalls): the CLU drops
-- back-to-back packets, and a session whose renew is lost expires silently.
function RemoteSubscription.refreshAll()
    if not RemoteSubscription.on() then return end

    -- One chain at a time: two interleaved chains send back-to-back again
    local current = RemoteSubscription._renewRun
    if current then
        if os.time() - current.startedAt < RemoteSubscription.RENEW_STALE_SECONDS then
            Logger:getShared():warn("[RemoteSub] Previous renew still running, skipping this one")
            return
        end
        Logger:getShared():warn("[RemoteSub] Previous renew never finished, starting a new one")
    end

    -- So does a destroy chain
    if destroyBusy() then
        RemoteSubscription._renewAfterDestroy = true
        return
    end

    -- A running poll chain sends to the same CLUs: renew when it ends
    local polling = RemoteSubscription._pollRun
    local waited = polling and os.time() - polling.startedAt
    if waited and waited < RemoteSubscription.RENEW_WAIT_SECONDS then
        -- or when the wait runs out: a long or lost poll chain must not hold it to the next tick
        if not RemoteSubscription._renewAfterPoll then
            RemoteSubscription._renewAfterPoll = true
            EventBus:getShared():setTimeout(function()
                if not RemoteSubscription._renewAfterPoll then return end
                RemoteSubscription._renewAfterPoll = false
                RemoteSubscription.refreshAll()
            end, (RemoteSubscription.RENEW_WAIT_SECONDS - waited + 1) * 1000)
        end
        return
    end

    local subs = {}
    for key, sub in pairs(RemoteSubscription.activeSubscriptions) do
        subs[#subs + 1] = { key = key, sub = sub }
    end
    if #subs == 0 then return end

    local delay = math.max(RemoteSubscription.RENEW_MIN_SPACING_MS,
        math.min(100, RemoteSubscription.config.batchDelay or 50))
    local count, failed = 0, 0
    local run = { startedAt = os.time(), orphans = {} }
    RemoteSubscription._renewRun = run

    local function finish()
        RemoteSubscription._renewRun = nil
        if RemoteSubscription._pollAfterRenew then
            RemoteSubscription._pollAfterRenew = false
            EventBus:getShared():setTimeout(RemoteSubscription.pollAll, delay)
        end
        if failed > 0 then
            Logger:getShared():info("[RemoteSub] %d re-registered, %d failed — running full re-subscribe", count, failed)
            -- orphans after the register series (it waits batchDelay after each), not right
            -- after a renew; pcall so an error there does not lose them
            local ok, err = pcall(RemoteSubscription.autoSubscribe)
            RemoteSubscription.destroyLater(run.orphans)
            if not ok then Logger:getShared():error("[RemoteSub] Re-subscribe failed: %s", tostring(err)) end
        elseif count > 0 then
            RemoteSubscription._lastSync = os.time()
            Logger:getShared():debug("[RemoteSub] Re-registered %d subscriptions", count)
        end
    end

    local function step(i)
        if RemoteSubscription._renewRun ~= run then return end -- abandoned as stale
        local entry = subs[i]
        -- Skip sessions replaced/destroyed meanwhile (not a failure)
        if RemoteSubscription.on()
           and RemoteSubscription.activeSubscriptions[entry.key] == entry.sub then
            -- pcall: an error here would silently end the chain for all later sessions
            local ok, result, err = pcall(RemoteSubscription.refresh, entry.sub.cluIP, entry.sub.sessionID)
            if ok and result then
                count = count + 1
            else
                failed = failed + 1
                local clu = cluOf(entry.sub)
                if clu then clu:_unreachable(true) end -- not sent at all
                Logger:getShared():warn("[RemoteSub] Refresh failed for %s: %s — destroying to avoid an orphan", entry.key, tostring(ok and err or result))
                -- Freed on the CLU in finish(), spaced; dropped silently it would linger until TTL
                RemoteSubscription.activeSubscriptions[entry.key] = nil
                run.orphans[#run.orphans + 1] = { cluIP = entry.sub.cluIP, sessionID = entry.sub.sessionID }
            end
        end

        if i == #subs then return finish() end
        local timerId = EventBus:getShared():setTimeout(function() step(i + 1) end, delay)
        if not timerId or timerId < 0 then
            -- No timer slot: the rest would expire unrenewed, so re-subscribe instead
            Logger:getShared():warn("[RemoteSub] Renew timer rejected, %d sessions not renewed", #subs - i)
            failed = failed + (#subs - i)
            finish()
        end
    end

    step(1)
end

--- Start the renew timer that periodically re-registers subscriptions.
-- Timer interval is TTL/2 (minimum 10 seconds).
-- Uses refreshAll() for periodic re-registration; autoSubscribe() only on first run or failure.
function RemoteSubscription.startRenewTimer()
    RemoteSubscription.stopRenewTimer()
    local interval = math.max((RemoteSubscription.config.ttl or 60) / 2, 10) * 1000  -- ms, min 10s
    RemoteSubscription._renewTimer = EventBus:getShared():setInterval(function()
        Logger:getShared():debug("[RemoteSub] Renew timer fired")
        if next(RemoteSubscription.activeSubscriptions) then
            RemoteSubscription.refreshAll()
        elseif RemoteSubscription._subscribable ~= 0 then
            -- no session although something should be subscribed (a CLU was offline)
            RemoteSubscription.autoSubscribe()
        end
    end, interval)
    Logger:getShared():info("[RemoteSub] Renew timer started, interval=%dms", interval)
end

--- Stop the renew timer
function RemoteSubscription.stopRenewTimer()
    if RemoteSubscription._renewTimer then
        EventBus:getShared():clearInterval(RemoteSubscription._renewTimer)
        RemoteSubscription._renewTimer = nil
    end
end

--- Subscribes the polled objects of one CLU whose plan now says "subscribe" (the CLU just
-- reported its firmware), next to the sessions it has; nothing else is re-registered.
-- On a failure they stay polled.
-- @param clu CLU_REMOTE
function RemoteSubscription.subscribeUpgraded(clu)
    local paths = {}
    for path, entry in pairs(RemoteSubscription.polled) do
        if entry.clu == clu and select(2, entry.obj:_plan()) ~= "poll" then paths[#paths + 1] = path end
    end
    if #paths == 0 then return end
    table.sort(paths)

    local cluIP = numericIPToString(clu.address)
    local objects, cluSerial, moved = {}, nil, {}
    for _, path in ipairs(paths) do
        local entry = RemoteSubscription.polled[path]
        for _, f in ipairs(entry.obj:subscribeFeatures()) do
            objects[#objects + 1] = { objId = entry.obj._objId, featureIndex = f }
        end
        cluSerial = entry.cluSerial
        moved[path] = entry
    end
    if #objects == 0 then return end

    Logger:getShared():info("[RemoteSub] CLU %s (%s): %d polled entries to subscribe", tostring(cluSerial), cluIP, #objects)
    local _, _, ok = subscribeBatches(cluIP, cluSerial, clu, objects)
    if not ok then return end
    for path in pairs(moved) do RemoteSubscription.polled[path] = nil end
    RemoteSubscription._subscribable = (RemoteSubscription._subscribable or 0) + #objects
    if not next(RemoteSubscription.polled) then RemoteSubscription.stopPollTimer() end
end

--- A value read with get: a number, a string without quotes, or nil for none
local function parsePolled(result)
    if type(result) ~= "string" then return nil end
    local v = result:match("^%s*(.-)%s*$")
    if v == "" or v == "nil" then return nil end
    return tonumber(v) or v:match('^"(.*)"$') or v
end

--- Reads every feature of the polled objects with get, one message at a time spaced by
-- batchDelay, and applies the values as a report would. A CLU whose firmware is not known
-- is asked first; when the answer makes its objects subscribable, they are subscribed at
-- the end of the run (subscribeUpgraded), not read; an answer that is not a version keeps
-- them polled. A CLU that does not answer is skipped for the rest of the run and its
-- firmware forgotten.
function RemoteSubscription.pollAll()
    if not RemoteSubscription.on() or not next(RemoteSubscription.polled) then return end

    local current = RemoteSubscription._pollRun
    if current and os.time() - current.startedAt < RemoteSubscription.POLL_STALE_SECONDS then
        Logger:getShared():debug("[RemoteSub] Previous poll still running, skipping this one")
        return
    end
    -- A running renew chain sends to the same CLUs: poll when it ends
    local renewing = RemoteSubscription._renewRun
    if renewing and os.time() - renewing.startedAt < RemoteSubscription.RENEW_STALE_SECONDS then
        RemoteSubscription._pollAfterRenew = true
        return
    end
    if destroyBusy() then
        RemoteSubscription._pollAfterDestroy = true
        return
    end

    -- Steps grouped by CLU, in path order
    local paths = {}
    for path in pairs(RemoteSubscription.polled) do paths[#paths + 1] = path end
    table.sort(paths)
    local byClu, cluOrder = {}, {}
    for _, path in ipairs(paths) do
        local entry = RemoteSubscription.polled[path]
        if not byClu[entry.clu] then
            byClu[entry.clu] = {}
            cluOrder[#cluOrder + 1] = entry.clu
        end
        table.insert(byClu[entry.clu], { path = path, entry = entry })
    end
    local steps = {}
    for _, clu in ipairs(cluOrder) do
        if clu._checkFirmwareAsync and not clu:firmware() then
            steps[#steps + 1] = { clu = clu, firmware = true, entries = byClu[clu] }
        end
        for _, item in ipairs(byClu[clu]) do
            for _, feature in ipairs(item.entry.features) do
                steps[#steps + 1] = { clu = clu, path = item.path, entry = item.entry, feature = feature }
            end
        end
    end
    if #steps == 0 then return end

    local delay = math.max(RemoteSubscription.RENEW_MIN_SPACING_MS,
        math.min(100, RemoteSubscription.config.batchDelay or 50))
    local run = { startedAt = os.time(), down = {}, upgrade = {}, upgradeOrder = {} }
    RemoteSubscription._pollRun = run

    local function finish()
        if RemoteSubscription._pollRun ~= run then return end
        RemoteSubscription._pollRun = nil
        for _, clu in ipairs(run.upgradeOrder) do RemoteSubscription.subscribeUpgraded(clu) end
        if RemoteSubscription._renewAfterPoll then
            RemoteSubscription._renewAfterPoll = false
            EventBus:getShared():setTimeout(RemoteSubscription.refreshAll, delay)
        end
    end

    -- run.step, not a local: a caught error can split a closure's shared local (AGENTS.md)
    local function nextStep(i)
        local timerId = EventBus:getShared():setTimeout(function() run.step(i + 1) end, delay)
        if not timerId or timerId < 0 then
            Logger:getShared():warn("[RemoteSub] Poll timer rejected, %d reads skipped", #steps - i)
            finish()
        end
    end

    run.step = function(i)
        if RemoteSubscription._pollRun ~= run then return end
        local st = steps[i]
        if not st then return finish() end
        -- Skip a CLU that did not answer or will be subscribed, and objects no longer polled
        if run.down[st.clu] or run.upgrade[st.clu] or (st.entry and RemoteSubscription.polled[st.path] ~= st.entry) then
            return run.step(i + 1)
        end

        if st.firmware then
            st.clu:_checkFirmwareAsync(function(fw, answered)
                if not answered then
                    run.down[st.clu] = true
                else
                    -- an error here must not stop the chain: a waiting renew depends on it
                    local ok, perr = pcall(function()
                        for _, item in ipairs(st.entries) do
                            logPlan(item.entry.cluSerial, item.entry.obj)
                            if select(2, item.entry.obj:_plan()) ~= "poll" and not run.upgrade[st.clu] then
                                run.upgrade[st.clu] = true
                                table.insert(run.upgradeOrder, st.clu)
                            end
                        end
                    end)
                    if not ok then
                        Logger:getShared():warn("[RemoteSub] Firmware plan failed: %s", tostring(perr))
                    end
                end
                nextStep(i)
            end)
            return
        end

        local objId = st.entry.obj._objId
        st.clu:executeAsync(objId .. ":get(" .. st.feature .. ")", function(result, err)
            if err then
                run.down[st.clu] = true
                if st.clu._forgetFirmware then st.clu:_forgetFirmware() end
                if st.clu._unreachable then st.clu:_unreachable() end
                Logger:getShared():warn("[RemoteSub] Poll of %s failed: %s", st.path, tostring(err))
            else
                local value = parsePolled(result)
                if value ~= nil then
                    local ctx = { origin = "grenton", actor = "device:" .. tostring(st.entry.cluSerial) }
                    -- pcall: an error here would end the chain for all later reads
                    local ok, e = pcall(applyValue, st.path, { objId = objId, featureIndex = st.feature }, value, ctx)
                    if not ok then Logger:getShared():warn("[RemoteSub] Poll of %s: %s", st.path, tostring(e)) end
                end
            end
            nextStep(i)
        end)
    end

    run.step(1)
end

--- Start the poll timer (config.pollInterval) and a first poll after POLL_FIRST_DELAY_MS.
function RemoteSubscription.startPollTimer()
    if not RemoteSubscription._pollTimer then
        local interval = math.max(RemoteSubscription.config.pollInterval or 30, 5) * 1000
        RemoteSubscription._pollTimer = EventBus:getShared():setInterval(RemoteSubscription.pollAll, interval)
        Logger:getShared():info("[RemoteSub] Poll timer started, interval=%dms", interval)
    end
    EventBus:getShared():setTimeout(RemoteSubscription.pollAll, RemoteSubscription.POLL_FIRST_DELAY_MS)
end

--- Stop the poll timer
function RemoteSubscription.stopPollTimer()
    if RemoteSubscription._pollTimer then
        EventBus:getShared():clearInterval(RemoteSubscription._pollTimer)
        RemoteSubscription._pollTimer = nil
    end
end

--- After a config sync: no polling with Sync off, none of objects taken off the Sync list.
function RemoteSubscription.syncPolled()
    local wl = RemoteSubscription.config.whitelist or {}
    for path in pairs(RemoteSubscription.polled) do
        if not ((RemoteSubscription.config.enabled and wl[path]) or RemoteSubscription.followed[path]) then
            RemoteSubscription.polled[path] = nil
        end
    end
    if not next(RemoteSubscription.polled) then RemoteSubscription.stopPollTimer() end
end

--- Destroy all active subscriptions (cleanup)
-- Iterates through all active subscriptions and destroys them. Used during shutdown.
function RemoteSubscription.destroyAll()
    RemoteSubscription.stopRenewTimer()
    RemoteSubscription.stopPollTimer()
    RemoteSubscription.polled = {}
    Logger:getShared():info("[RemoteSub] Destroying all subscriptions...")

    -- Snapshot sessions (sorted for a deterministic send order), then clear local state.
    local subs = {}
    for _, sub in pairs(RemoteSubscription.activeSubscriptions) do
        subs[#subs + 1] = { cluIP = sub.cluIP, sessionID = sub.sessionID }
    end
    table.sort(subs, function(a, b) return a.sessionID < b.sessionID end)
    RemoteSubscription.activeSubscriptions = {}

    -- Spaced: a CLU drops a burst sent back-to-back, and the sessions would linger to TTL
    RemoteSubscription.destroyLater(subs)
end

return RemoteSubscription
