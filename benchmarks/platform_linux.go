//go:build linux

package main

import (
	"os"
	"os/exec"
	"syscall"
)

const posixFadvDontNeed = 4 // POSIX_FADV_DONTNEED on Linux

// evictFileCache tells the Linux kernel to drop cached pages for a single file.
func evictFileCache(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	_, _, _ = syscall.Syscall6(syscall.SYS_FADVISE64, f.Fd(), 0, 0, posixFadvDontNeed, 0, 0)
}

func maxRSSMB(cmd *exec.Cmd) float64 {
	if cmd == nil || cmd.ProcessState == nil {
		return 0
	}
	if ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok && ru != nil {
		// On Linux, Maxrss is reported in kilobytes.
		return float64(ru.Maxrss) / 1024.0
	}
	return 0
}
