package lua

import (
	"os"
	"path/filepath"
	"testing"
)

// A device exposed again in a module loaded with require() (after exposeRegistry) points at the
// module's expose(), where its options are changed (e2e v1.16).
func TestExposedFromRequiredModule(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "x", "init.lua")
	if err := os.WriteFile(sub, []byte("local a = 1\n\nexpose(reqObj, 'switch', { name = 'Biuro' })\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustExec(t, engine, `package.path = `+"'"+dir+"/?.lua;"+dir+"/?/init.lua;' .. package.path")
	// already exposed (as exposeRegistry does) before the module runs
	mustExec(t, engine, `
		reqObj = { get = function() return 0 end }
		ExposedObjects._inRegistry = true
		expose(reqObj, 'switch', { id = 'req' })
		ExposedObjects._inRegistry = nil`)
	mustExec(t, engine, `require('x')`)
	if got := mustExec(t, engine, `local f = ExposedObjects:get('vclu:req')._from return f and (f.file .. ':' .. f.line) or 'none'`); got != sub+":3" {
		t.Errorf("from = %s, want %s:3", got, sub)
	}
}

// A bare expose() that only gets the handle leaves the report pointing where the options were set.
func TestExposedFromBareExposeKeepsPlace(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.lua"), filepath.Join(dir, "b.lua")
	if err := os.WriteFile(a, []byte("bareObj = { get = function() return 0 end }\nexpose(bareObj, 'switch', { id = 'bare', name = 'X' })\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("\n\nexpose(bareObj, 'switch')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := engine.doFile(a); err != nil {
		t.Fatal(err)
	}
	if err := engine.doFile(b); err != nil {
		t.Fatal(err)
	}
	if got := mustExec(t, engine, `local f = ExposedObjects:get('vclu:bare')._from return f and (f.file .. ':' .. f.line) or 'none'`); got != a+":2" {
		t.Errorf("from = %s, want %s:2", got, a)
	}
}
