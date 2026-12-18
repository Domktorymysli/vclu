package matter

import (
	"testing"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/config"
)

// The old matter.excluded list becomes Matter Hidden once, survives a restart and is cleared.
func TestMigrateExcluded(t *testing.T) {
	dir := enabledDir(t, "CLU212345678.DOU0001", "CLU212345678.DOU0002")
	am := accesscontrol.NewManager(dir)
	if err := am.Load(); err != nil {
		t.Fatal(err)
	}
	n, err := MigrateExcluded(dir, am)
	if err != nil || n != 2 {
		t.Fatalf("migrated %d, %v", n, err)
	}
	mc, _ := config.ReadMasterConfig(dir)
	if len(mc.Matter.Excluded) != 0 || !mc.Matter.Enabled || mc.Matter.Name != "vclu test" {
		t.Errorf("matter config after = %+v", mc.Matter)
	}

	again := accesscontrol.NewManager(dir) // read back from the file
	if err := again.Load(); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]accesscontrol.AccessLevel{
		"CLU212345678.DOU0001": accesscontrol.AccessHidden,
		"CLU212345678.DOU0002": accesscontrol.AccessHidden,
		"CLU212345678.DOU0003": accesscontrol.AccessFull,
	} {
		if got := again.GetAccess(accesscontrol.IntegrationMatter, path); got != want {
			t.Errorf("%s matter = %s, want %s", path, got, want)
		}
		if got := again.GetAccess(accesscontrol.IntegrationHomeKit, path); got != accesscontrol.AccessFull {
			t.Errorf("%s homekit = %s, untouched", path, got)
		}
	}

	if n, err := MigrateExcluded(dir, again); err != nil || n != 0 {
		t.Errorf("second run migrated %d, %v", n, err)
	}
	if n, err := MigrateExcluded(t.TempDir(), again); err != nil || n != 0 {
		t.Errorf("no .vclu.json: %d, %v", n, err)
	}
}
