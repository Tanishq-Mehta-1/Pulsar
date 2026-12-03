//go:build !linux

package archive

import "runtime"

func LogicalCores() int {
	return max(1, runtime.GOMAXPROCS(0))
}

func DetectPhysicalCores() int {
	logical := LogicalCores()
	return max(1, logical/2)
}

func ResolveWorkers(requested int, codec string) int {
	if requested > 0 {
		return requested
	}

	logical := LogicalCores()
	phys := DetectPhysicalCores()

	switch codec {
	case "zstd":
		return min(phys, 8)
	case "deflate":
		return min(logical, 12)
	case "stored":
		return min(phys, 4)
	default:
		return logical
	}
}
