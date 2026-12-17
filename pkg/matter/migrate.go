package matter

import (
	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/config"
)

// AccessWriter is what MigrateExcluded writes to (pkg/accesscontrol's Manager).
type AccessWriter interface {
	SetAccess(integration accesscontrol.Integration, path string, level accesscontrol.AccessLevel)
	Save() error
}

// MigrateExcluded moves the old matter.excluded list of .vclu.json to the Matter access level
// Hidden, then clears the list. It runs at start; with no list it does nothing.
func MigrateExcluded(dir string, a AccessWriter) (int, error) {
	mc, err := config.ReadMasterConfig(dir)
	if err != nil || mc == nil || mc.Matter == nil || len(mc.Matter.Excluded) == 0 {
		return 0, err
	}
	paths := mc.Matter.Excluded
	for _, p := range paths {
		a.SetAccess(accesscontrol.IntegrationMatter, p, accesscontrol.AccessHidden)
	}
	if err := a.Save(); err != nil {
		return 0, err
	}
	return len(paths), config.UpdateMasterConfig(dir, func(mc *config.VCLUConfig) error {
		if mc.Matter != nil {
			mc.Matter.Excluded = nil
		}
		return nil
	})
}
