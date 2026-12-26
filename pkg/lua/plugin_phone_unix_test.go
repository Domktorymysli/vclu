//go:build unix

package lua

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A command killed on the timeout takes its children with it: the termux-api helper a script
// starts waits for the app forever, and one left behind per call piles up.
func TestRunTermuxKillsTheChildrenOnTimeout(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	script := "#!/bin/sh\n/bin/sleep 300 &\necho $! >" + pidFile + "\nwait\n"
	if err := os.WriteFile(filepath.Join(dir, "termux-battery-status"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TERMUX_VERSION", "0.118.3")
	t.Setenv("PATH", dir)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := runTermux(ctx, "termux-battery-status", nil); !strings.Contains(fmt.Sprint(err), "did not answer") {
		t.Fatalf("on the timeout: %v", err)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the command did not start: %v", err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	defer syscall.Kill(pid, syscall.SIGKILL)
	time.Sleep(200 * time.Millisecond)
	if syscall.Kill(pid, 0) == nil {
		t.Errorf("the command's child %d still runs after the timeout", pid)
	}
}
