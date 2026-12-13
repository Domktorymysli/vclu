//go:build !unix

package lua

import "os/exec"

func killGroup(*exec.Cmd) {}
