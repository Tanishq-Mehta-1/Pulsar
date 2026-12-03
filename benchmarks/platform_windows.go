//go:build windows

package main

import "os/exec"

func evictFileCache(path string) {}

func maxRSSMB(cmd *exec.Cmd) float64 {
	return 0
}
