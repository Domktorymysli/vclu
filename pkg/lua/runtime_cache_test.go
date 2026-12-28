package lua

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	lua "github.com/yuin/gopher-lua"
)

// pkg/lua's tests share compiled runtime files between their engines (see runtime_cache.go).
func init() { shareRuntimeChunks = true }

// proto is the compiled chunk the cache holds for a path, nil if none.
func proto(path string) *lua.FunctionProto {
	if v, ok := runtimeChunks.Load(filepath.Clean(path)); ok {
		return v.(*runtimeChunk).proto
	}
	return nil
}

// require of a runtime file goes through the cache: compiled once, again when the file
// changes (also at the same size); require of a file outside the runtime directory never.
func TestRuntimeLoader_CachesRuntimeFilesOnly(t *testing.T) {
	rt := t.TempDir()
	user := rt + "2" // shares the runtime directory's prefix, without its separator
	if err := os.Mkdir(user, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(user) })
	write := func(dir, src string, mtime time.Time) string {
		t.Helper()
		path := filepath.Join(dir, "m.lua")
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
		return path
	}
	require := func(dir string) lua.LValue {
		t.Helper()
		L := lua.NewState()
		defer L.Close()
		installRuntimeLoader(L, rt)
		if err := L.DoString(`package.path = "` + dir + `/?.lua"; M = require("m")`); err != nil {
			t.Fatal(err)
		}
		return L.GetGlobal("M")
	}

	at := time.Now().Add(-time.Hour)
	path := write(rt, `return 1`, at)
	if v1, v2 := require(rt), require(rt); v1 != lua.LNumber(1) || v2 != lua.LNumber(1) {
		t.Fatalf("runtime file gave %v %v, want 1 1", v1, v2)
	}
	first := proto(path)
	if first == nil {
		t.Fatal("a required runtime file was not cached")
	}
	write(rt, `return 2`, at.Add(time.Second)) // same size, later mtime
	if v := require(rt); v != lua.LNumber(2) {
		t.Fatalf("changed runtime file gave %v, want 2", v)
	}
	if p := proto(path); p == nil || p == first {
		t.Fatal("a changed runtime file was not compiled again in place of the old chunk")
	}

	userPath := write(user, `return 3`, at)
	if v := require(user); v != lua.LNumber(3) {
		t.Fatalf("user file gave %v, want 3", v)
	}
	if proto(userPath) != nil {
		t.Fatal("a file outside the runtime directory was cached")
	}
}

func TestRuntimeLoader_MissingModuleError(t *testing.T) {
	L := lua.NewState()
	defer L.Close()
	installRuntimeLoader(L, t.TempDir())
	err := L.DoString(`package.path = "/nonexistent/?.lua"; require("nope")`)
	if err == nil {
		t.Fatal("require of a missing module succeeded")
	}
}

// WarmRuntimeChunks compiles what is missing or changed, and leaves out a file that does not compile.
func TestWarmRuntimeChunks(t *testing.T) {
	rt := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rt, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	good, bad := filepath.Join(rt, "core", "a.lua"), filepath.Join(rt, "b.lua")
	if err := os.WriteFile(good, []byte(`return 1`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte(`return (`), 0o644); err != nil {
		t.Fatal(err)
	}
	WarmRuntimeChunks(rt)
	first := proto(good)
	if first == nil || proto(bad) != nil {
		t.Fatalf("warm cached %v and %v, want only the file that compiles", first, proto(bad))
	}
	WarmRuntimeChunks(rt)
	if proto(good) != first {
		t.Fatal("an unchanged file was compiled again")
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(good, later, later); err != nil {
		t.Fatal(err)
	}
	WarmRuntimeChunks(rt)
	if p := proto(good); p == nil || p == first {
		t.Fatal("a changed file was not compiled again")
	}

	// DoRuntimeFile runs the cached chunk, and a fresh closure each time
	L := lua.NewState()
	defer L.Close()
	if err := DoRuntimeFile(L, good); err != nil || L.Get(-1) != lua.LNumber(1) {
		t.Fatalf("DoRuntimeFile: %v, %v", err, L.Get(-1))
	}
	if err := DoRuntimeFile(L, bad); err == nil {
		t.Fatal("DoRuntimeFile of a broken file succeeded")
	}

	DropRuntimeChunks()
	if proto(good) != nil {
		t.Fatal("DropRuntimeChunks left a chunk")
	}
}
