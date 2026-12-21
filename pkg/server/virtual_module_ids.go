package server

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/omparser"
)

// errNoRename skips the write of .vclu.json when no id changes.
var errNoRename = errors.New("no id changes")

// takeVirtualModuleIDs gives the objects of vCLU's virtual modules the ids of the
// project in a/om.lua (#462); the runtime already runs om.lua's, the config lists them.
func takeVirtualModuleIDs(serverDir string) []config.IORename {
	mc, err := config.ReadMasterConfig(serverDir)
	if err != nil || mc == nil || mc.Device == nil || len(mc.Device.IOObjects) == 0 {
		return nil
	}
	content, err := os.ReadFile(filepath.Join(serverDir, "a", "om.lua"))
	if err != nil {
		return nil
	}
	parsed, err := omparser.Parse(string(content))
	if err != nil {
		log.Printf("[MODULES] om.lua not read for the module ids: %v", err)
		return nil
	}
	// only a project for this CLU names its modules
	if parsed.CLU.ID != fmt.Sprintf("CLU%d", mc.Device.SerialNumber) {
		return nil
	}
	objs := make([]config.ProjectObject, 0, len(parsed.Objects))
	for _, o := range parsed.Objects {
		if o.ModuleID != "" {
			objs = append(objs, config.ProjectObject{ID: o.ID, Module: o.ModuleID, Class: int(o.Class), Index: o.Index})
		}
	}
	var renames []config.IORename
	err = config.UpdateMasterConfig(serverDir, func(c *config.VCLUConfig) error {
		renames = c.Device.TakeProjectIDs(objs)
		if len(renames) == 0 {
			return errNoRename
		}
		return nil
	})
	if err != nil {
		if !errors.Is(err, errNoRename) {
			log.Printf("[MODULES] module ids from the project not saved: %v", err)
		}
		return nil
	}
	clu := parsed.CLU.ID
	for _, r := range renames {
		log.Printf("[MODULES] %s %s%d: %s.%s is now %s.%s (id from the Object Manager project)",
			r.Module.Name, strings.ToUpper(r.TypeID), r.Index+1, clu, r.Old, clu, r.New)
	}
	live := make(map[string]bool, len(parsed.ObjectMap))
	for id := range parsed.ObjectMap {
		live[id] = true
	}
	warnOldIDs(serverDir, clu, renames, live)
	return renames
}

// warnOldIDs names the user files that still use an old id; vCLU does not change them.
// An old id the project still has (another object's now) is no mistake.
func warnOldIDs(serverDir, clu string, renames []config.IORename, live map[string]bool) {
	var parts []string
	next := make(map[string]string, len(renames))
	for _, r := range renames {
		if !live[r.Old] {
			parts = append(parts, regexp.QuoteMeta(r.Old))
			next[r.Old] = r.New
		}
	}
	if len(parts) == 0 {
		return
	}
	re := regexp.MustCompile(`\b(` + strings.Join(parts, "|") + `)\b`)
	check := func(path string) {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		seen := map[string]bool{}
		for _, m := range re.FindAllString(string(data), -1) {
			if seen[m] {
				continue
			}
			seen[m] = true
			rel, _ := filepath.Rel(serverDir, path)
			log.Printf("[MODULES] WARNING: %s uses %s.%s, now %s.%s: change it", rel, clu, m, clu, next[m])
		}
	}
	check(filepath.Join(serverDir, "a", "user.lua"))
	_ = filepath.WalkDir(filepath.Join(serverDir, "modules"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".lua") {
			check(path)
		}
		return nil
	})
}
