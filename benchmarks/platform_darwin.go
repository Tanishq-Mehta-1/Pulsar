//go:build darwin

package main

import (
	"os/exec"
	"syscall"
)

func evictFileCache(path string) {}

func maxRSSMB(cmd *exec.Cmd) float64 {
	if cmd == nil || cmd.ProcessState == nil {
		return 0
	}
	if ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok && ru != nil {
		// On macOS, Maxrss is reported in bytes.
		return float64(ru.Maxrss) / (1024.0 * 1024.0)
	}
	return 0
}
