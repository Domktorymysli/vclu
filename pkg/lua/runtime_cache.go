package lua

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	lua "github.com/yuin/gopher-lua"
)

// Every engine requires the same ~1.6 MB of runtime Lua, and parsing it is nearly
// all of NewLuaEngine's time (0.4 s under -race, about 30 MB live). Engines that
// share the cache reuse the compiled chunks of runtime files: gopher-lua's
// FunctionProto is read-only and may be shared between LStates. A file that
// changed on disk (size or mtime) is compiled again; files outside the runtime
// directory are never cached.
//
// The MCP sandbox shares it (InstallRuntimeLoader, WarmRuntimeChunks); production
// engines do not, except in pkg/lua's tests (shareRuntimeChunks), where an engine
// is created in almost every one of ~850 tests.
var shareRuntimeChunks = false

type runtimeChunk struct {
	size  int64
	mtime time.Time
	proto *lua.FunctionProto
}

var runtimeChunks sync.Map // clean path -> *runtimeChunk

// InstallRuntimeLoader makes require of a file under runtimePath reuse its compiled chunk.
func InstallRuntimeLoader(L *lua.LState, runtimePath string) {
	installRuntimeLoader(L, runtimePath)
}

// installRuntimeLoader replaces require's file loader (package.loaders[2])
// with one that behaves the same but reuses compiled runtime files.
func installRuntimeLoader(L *lua.LState, runtimePath string) {
	loaders, ok := L.GetField(L.GetGlobal("package"), "loaders").(*lua.LTable)
	if !ok || runtimePath == "" {
		return
	}
	dir := filepath.Clean(runtimePath) + string(os.PathSeparator)
	L.RawSetInt(loaders, 2, L.NewFunction(func(L *lua.LState) int {
		name := L.CheckString(1)
		path, msg := findLuaFile(L, name)
		if path == "" {
			L.Push(lua.LString(msg))
			return 1
		}
		fn, err := loadRuntimeFile(L, path, strings.HasPrefix(filepath.Clean(path), dir))
		if err != nil {
			L.RaiseError("%s", err.Error())
		}
		L.Push(fn)
		return 1
	}))
}

// DoRuntimeFile is L.DoFile of a runtime file (bootstrap_go.lua) through the cache.
func DoRuntimeFile(L *lua.LState, path string) error {
	fn, err := loadRuntimeFile(L, path, true)
	if err != nil {
		return err
	}
	L.Push(fn)
	return L.PCall(0, lua.MultRet, nil)
}

// WarmRuntimeChunks compiles every .lua file under runtimePath that is not cached or
// changed, so a caller can measure memory after it; files that do not compile are left out.
func WarmRuntimeChunks(runtimePath string) {
	if runtimePath == "" {
		return
	}
	var L *lua.LState
	_ = filepath.WalkDir(runtimePath, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".lua") {
			return nil
		}
		if _, ok := cachedChunk(path); ok {
			return nil
		}
		if L == nil {
			L = lua.NewState(lua.Options{SkipOpenLibs: true})
		}
		_, _ = loadRuntimeFile(L, path, true)
		return nil
	})
	if L != nil {
		L.Close()
	}
}

// DropRuntimeChunks forgets every compiled runtime file; states already running keep theirs.
func DropRuntimeChunks() {
	runtimeChunks.Clear()
}

// findLuaFile searches package.path like gopher-lua's loader.
func findLuaFile(L *lua.LState, name string) (string, string) {
	name = strings.ReplaceAll(name, ".", string(os.PathSeparator))
	path, ok := L.GetField(L.GetField(L.Get(lua.EnvironIndex), "package"), "path").(lua.LString)
	if !ok {
		L.RaiseError("package.path must be a string")
	}
	var messages []string
	for _, pattern := range strings.Split(string(path), ";") {
		luapath := strings.ReplaceAll(pattern, "?", name)
		if _, err := os.Stat(luapath); err == nil {
			return luapath, ""
		} else {
			messages = append(messages, err.Error())
		}
	}
	return "", strings.Join(messages, "\n\t")
}

// cachedChunk is the compiled chunk of path if the file on disk is the one compiled.
func cachedChunk(path string) (*lua.FunctionProto, bool) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, false
	}
	v, ok := runtimeChunks.Load(filepath.Clean(path))
	if !ok {
		return nil, false
	}
	c := v.(*runtimeChunk)
	if c.size != st.Size() || !c.mtime.Equal(st.ModTime()) {
		return nil, false
	}
	return c.proto, true
}

func loadRuntimeFile(L *lua.LState, path string, cache bool) (*lua.LFunction, error) {
	if !cache {
		return L.LoadFile(path)
	}
	if proto, ok := cachedChunk(path); ok {
		return L.NewFunctionFromProto(proto), nil
	}
	st, err := os.Stat(path)
	if err != nil {
		return L.LoadFile(path)
	}
	fn, err := L.LoadFile(path)
	if err != nil {
		return nil, err
	}
	// a file changed while it was read has a newer mtime than st and is compiled again next time
	runtimeChunks.Store(filepath.Clean(path), &runtimeChunk{st.Size(), st.ModTime(), fn.Proto})
	return fn, nil
}
