//go:build unix

package lua

import (
	"os/exec"
	"syscall"
)

// killGroup makes cmd's cancel kill its whole process group: the termux-api helper a script
// starts would outlive the script.
func killGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
