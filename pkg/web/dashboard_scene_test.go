package web

import (
	"os/exec"
	"strings"
	"testing"
)

// The panel's scene renderer (web/static/js/scene.js) against the contract's test data in
// pkg/scene/testdata: every computation of vectors.json, the regions of every fixture in Polish
// and English, the refusal codes of invalid.json (testdata/scene_client.js). Skipped without node.
func TestSceneClient(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	out, err := exec.Command(node, "testdata/scene_client.js", "../../web/static/js/scene.js", "../scene/testdata").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("%v\n%s", err, out)
	}
}
