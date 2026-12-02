--- Camera — snapshot proxy for IP cameras, and their RTSP streams for the apps on the LAN.
-- Cameras register with the Go backend which handles auth (Digest/Basic)
-- and serves snapshots via /api/camera/:id/snapshot.
-- Dashboard image widgets point to that URL — no credentials in HTML.
-- A double click (double tap) on such a widget opens a quick view of fresh snapshots.
-- Streams are played by the apps from the camera itself, only at home: video never goes
-- through vCLU or the cloud.
-- @module core.Camera
--
-- Usage:
--   Camera.register("cam1", {
--       url = "http://192.168.0.203/ISAPI/Streaming/channels/102/picture",
--       auth = "digest",
--       username = "view",
--       password = "secret",
--       streams = {
--           main = "rtsp://192.168.0.203:554/Streaming/channels/101",
--           sub  = "rtsp://192.168.0.203:554/Streaming/channels/102",
--       },
--   })
--
--   -- On dashboard:
--   :image("cam1", "Kamera", Camera.snapshotUrl("cam1"), {refresh=10, span=3})

local Camera = {}
Camera._registry = {}  -- local registry for sync when Go bridge arrives late

-- Streams the apps know by name come first, in this order; the rest follow by name.
local STREAM_ORDER = { main = 1, sub = 2, third = 3 }

-- The streams of opts.streams as a list of {name, url} in a stable order; errors at the
-- caller of Camera.register.
local function parseStreams(id, streams)
    if streams == nil then return {} end
    local where = 'Camera.register("' .. tostring(id) .. '")'
    if type(streams) ~= 'table' then
        error(where .. ': streams is a table {name = "rtsp://..."}', 3)
    end
    local list = {}
    for name, url in pairs(streams) do
        if type(name) ~= 'string' or #name > 16 or not name:match('^[a-z0-9_]+$') then
            error(where .. ': stream name ' .. tostring(name) .. ' is not [a-z0-9_], up to 16 characters', 3)
        end
        if type(url) ~= 'string' or not url:match('^rtsps?://[^/?#]') then
            error(where .. ': stream ' .. name .. ' is not an rtsp:// URL', 3)
        end
        if url:match('^rtsps?://([^/?#]*)'):find('@', 1, true) then
            error(where .. ': stream ' .. name .. ' has credentials in its URL: give streamUsername and streamPassword', 3)
        end
        list[#list + 1] = { name = name, url = url }
    end
    table.sort(list, function(a, b)
        local oa, ob = STREAM_ORDER[a.name] or 99, STREAM_ORDER[b.name] or 99
        if oa ~= ob then return oa < ob end
        return a.name < b.name
    end)
    return list
end

--- Register a camera: its snapshot for dashboards (Camera.snapshotUrl), and its RTSP streams for the apps at home. Video never goes through vCLU or the cloud: the apps play a stream from the camera itself, on the LAN only.
-- @param id string Unique camera ID (used in URL): [a-z0-9_-], up to 32 characters
-- @param opts table {url = snapshot URL, auth = "digest"|"basic"|nil, username, password, streams = {name = RTSP URL without credentials} (names [a-z0-9_], up to 16 characters; the apps offer main, sub, third first, the rest by name), streamUsername, streamPassword (the streams' credentials, default username and password: they reach the phones that play them, so give the camera a view-only user)}
-- @usage Camera.register("gate", {url = "http://192.168.0.203/ISAPI/Streaming/channels/102/picture", auth = "digest", username = "view", password = "secret", streams = {main = "rtsp://192.168.0.203:554/Streaming/channels/101", sub = "rtsp://192.168.0.203:554/Streaming/channels/102"}})
-- @api public
function Camera.register(id, opts)
    opts = opts or {}
    if not id or not opts.url then
        error("Camera.register: id and opts.url are required", 2)
    end
    if type(id) ~= 'string' or #id > 32 or not id:match('^[a-z0-9_-]+$') then
        error('Camera.register: id ' .. tostring(id) .. ' is not [a-z0-9_-], up to 32 characters', 2)
    end

    local auth = opts.auth or ""
    local username = opts.username or ""
    local password = opts.password or ""
    local streams = parseStreams(id, opts.streams)
    local streamUsername, streamPassword = username, password
    if opts.streamUsername ~= nil or opts.streamPassword ~= nil then
        streamUsername, streamPassword = opts.streamUsername or "", opts.streamPassword or ""
    end

    -- Go first: a stream it refuses leaves the camera unregistered, not listed to the apps
    if __go_camera_register then
        __go_camera_register(id, opts.url, auth, username, password, streams, streamUsername, streamPassword)
    else
        Logger:getShared():warn("[CAMERA] Go bridge not available yet, queued: " .. id)
    end

    -- Store locally so _syncToGo can replay if bridge arrives later
    Camera._registry[id] = {url = opts.url, auth = auth, username = username, password = password,
        streams = streams, streamUsername = streamUsername, streamPassword = streamPassword}
end

--- Re-register all cameras with Go bridge (called after SetCameraManager).
function Camera._syncToGo()
    if not __go_camera_register then return end
    for id, c in pairs(Camera._registry) do
        __go_camera_register(id, c.url, c.auth, c.username, c.password, c.streams, c.streamUsername, c.streamPassword)
    end
end

--- The names of a registered camera's streams in their order ({} without any), nil when the
-- camera is not registered.
function Camera._streamNames(id)
    local c = Camera._registry[id]
    if not c then return nil end
    local names = {}
    for i, s in ipairs(c.streams or {}) do names[i] = s.name end
    return names
end

--- The camera an image widget shows (Dashboard.lua): opts.camera (false: none), else the id in
-- a Camera.snapshotUrl(id) url, also with a query; nil for another picture.
function Camera._ofImage(opts, url)
    local cam = type(opts) == 'table' and opts.camera
    if cam == false then return nil end
    if type(cam) == 'string' and cam ~= '' then return cam end
    if type(url) ~= 'string' then return nil end
    return url:match('^/api/camera/([^/?#]+)/snapshot$') or url:match('^/api/camera/([^/?#]+)/snapshot%?')
end

--- Get the snapshot URL for a registered camera.
-- @param id string Camera ID
-- @return string URL path for image widget
-- @api public
function Camera.snapshotUrl(id)
    return "/api/camera/" .. id .. "/snapshot"
end

return Camera
