package main

import (
	"archive/zip"
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Result struct {
	Name        string
	Workers     int
	ChunkKB     int
	ShowDyn     bool
	ArchiveSize int64
	Compress    time.Duration
	CompressIQR time.Duration
	Extract     time.Duration
	MeanRAMMB   float64
	MaxRAMMB    float64
	MeanDiskMBS float64
	MaxDiskMBS  float64
}

type RunMetrics struct {
	Compress    time.Duration
	Extract     time.Duration
	ArchiveSize int64
	MeanRAMMB   float64
	MaxRAMMB    float64
	MeanDiskMBS float64
	MaxDiskMBS  float64
}

type Benchmark func(archivePath, input, output string, originalSize int64, cold bool) (RunMetrics, error)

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

// dropKernelCaches drops page cache, dentries, and inodes if running as root.
func dropKernelCaches() bool {
	_ = exec.Command("sync").Run()
	return os.WriteFile("/proc/sys/vm/drop_caches", []byte("3\n"), 0644) == nil
}

// evictTreeCache flushes page cache for every file in a directory (or drops globally if root).
func evictTreeCache(root string) {
	if dropKernelCaches() {
		return
	}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			evictFileCache(path)
		}
		return nil
	})
}

func evictArchive(path string, cold bool) {
	if !cold {
		return
	}
	if !dropKernelCaches() {
		evictFileCache(path)
	}
}

// sampleProcessTreeRSSMB reads VmRSS from /proc/<pid>/status for the root process
// and any child processes on Linux.
func sampleProcessTreeRSSMB(rootPID int) float64 {
	var totalKB float64

	readRSSKB := func(pid int) float64 {
		data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
		if err != nil {
			return 0
		}
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "VmRSS:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					if v, err := strconv.ParseFloat(fields[1], 64); err == nil {
						return v
					}
				}
				break
			}
		}
		return 0
	}

	queue := []int{rootPID}
	seen := map[int]bool{rootPID: true}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		totalKB += readRSSKB(pid)

		taskDirs, err := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", pid))
		if err != nil {
			continue
		}
		for _, childFile := range taskDirs {
			raw, err := os.ReadFile(childFile)
			if err != nil {
				continue
			}
			for _, f := range strings.Fields(string(raw)) {
				if childPID, err := strconv.Atoi(f); err == nil && !seen[childPID] {
					seen[childPID] = true
					queue = append(queue, childPID)
				}
			}
		}
	}

	return totalKB / 1024.0
}

// readProcDiskBytes returns total (read_bytes + write_bytes) across the process tree
// from /proc/<pid>/io on Linux.
func readProcDiskBytes(rootPID int) uint64 {
	var total uint64

	readIO := func(pid int) uint64 {
		data, err := os.ReadFile(fmt.Sprintf("/proc/%d/io", pid))
		if err != nil {
			return 0
		}
		var sum uint64
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "read_bytes:") || strings.HasPrefix(line, "write_bytes:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					if v, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
						sum += v
					}
				}
			}
		}
		return sum
	}

	queue := []int{rootPID}
	seen := map[int]bool{rootPID: true}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		total += readIO(pid)

		taskDirs, err := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", pid))
		if err != nil {
			continue
		}
		for _, childFile := range taskDirs {
			raw, err := os.ReadFile(childFile)
			if err != nil {
				continue
			}
			for _, f := range strings.Fields(string(raw)) {
				if childPID, err := strconv.Atoi(f); err == nil && !seen[childPID] {
					seen[childPID] = true
					queue = append(queue, childPID)
				}
			}
		}
	}

	return total
}

func maxRSSMB(cmd *exec.Cmd) float64 {
	if cmd == nil || cmd.ProcessState == nil {
		return 0
	}
	if ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok && ru != nil {
		return float64(ru.Maxrss) / 1024.0
	}
	return 0
}

type phaseStats struct {
	elapsed     time.Duration
	meanRAMMB   float64
	maxRAMMB    float64
	meanDiskMBS float64
	maxDiskMBS  float64
}

// runCommandMonitored executes a command while sampling RAM and disk I/O at 10ms intervals.
func runCommandMonitored(dir, name string, fallbackDiskBytes int64, args ...string) (phaseStats, error) {
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}

	var outBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &outBuf

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return phaseStats{}, fmt.Errorf("%s %v: %w", name, args, err)
	}

	pid := cmd.Process.Pid
	var (
		mu          sync.Mutex
		ramSum      float64
		ramSamples  int
		peakRAM     float64
		peakDiskMBS float64
		totalDiskB  uint64
		prevDiskB   uint64
		prevTime    = start
		done        = make(chan struct{})
	)

	if r := sampleProcessTreeRSSMB(pid); r > 0 {
		ramSum += r
		ramSamples++
		peakRAM = r
	}
	prevDiskB = readProcDiskBytes(pid)
	totalDiskB = prevDiskB

	go func() {
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case now := <-ticker.C:
				rss := sampleProcessTreeRSSMB(pid)
				curDiskB := readProcDiskBytes(pid)

				mu.Lock()
				if rss > 0 {
					ramSum += rss
					ramSamples++
					if rss > peakRAM {
						peakRAM = rss
					}
				}
				if curDiskB >= prevDiskB {
					deltaB := curDiskB - prevDiskB
					totalDiskB += deltaB
					dt := now.Sub(prevTime).Seconds()
					if dt > 0 {
						instMBS := float64(deltaB) / dt / (1024 * 1024)
						if instMBS > peakDiskMBS {
							peakDiskMBS = instMBS
						}
					}
					prevDiskB = curDiskB
				}
				prevTime = now
				mu.Unlock()
			}
		}
	}()

	waitErr := cmd.Wait()
	close(done)
	elapsed := time.Since(start)

	if waitErr != nil {
		return phaseStats{}, fmt.Errorf("%s %v: %w\n%s", name, args, waitErr, outBuf.String())
	}

	rusagePeak := maxRSSMB(cmd)
	mu.Lock()
	if rusagePeak > peakRAM {
		peakRAM = rusagePeak
	}
	meanRAM := peakRAM
	if ramSamples > 0 {
		meanRAM = ramSum / float64(ramSamples)
	}

	effectiveDiskBytes := float64(totalDiskB)
	if effectiveDiskBytes == 0 && fallbackDiskBytes > 0 {
		effectiveDiskBytes = float64(fallbackDiskBytes)
	}
	meanDiskMBS := 0.0
	if elapsed.Seconds() > 0 && effectiveDiskBytes > 0 {
		meanDiskMBS = effectiveDiskBytes / elapsed.Seconds() / (1024 * 1024)
	}
	if meanDiskMBS > peakDiskMBS {
		peakDiskMBS = meanDiskMBS
	}
	mu.Unlock()

	return phaseStats{
		elapsed:     elapsed,
		meanRAMMB:   meanRAM,
		maxRAMMB:    peakRAM,
		meanDiskMBS: meanDiskMBS,
		maxDiskMBS:  peakDiskMBS,
	}, nil
}

func combinePhaseMetrics(comp, ext phaseStats, archiveSize int64) RunMetrics {
	totalElapsed := comp.elapsed + ext.elapsed
	meanRAM := comp.meanRAMMB
	meanDisk := comp.meanDiskMBS
	if totalElapsed > 0 {
		wComp := comp.elapsed.Seconds() / totalElapsed.Seconds()
		wExt := ext.elapsed.Seconds() / totalElapsed.Seconds()
		meanRAM = comp.meanRAMMB*wComp + ext.meanRAMMB*wExt
		meanDisk = comp.meanDiskMBS*wComp + ext.meanDiskMBS*wExt
	}

	return RunMetrics{
		Compress:    comp.elapsed,
		Extract:     ext.elapsed,
		ArchiveSize: archiveSize,
		MeanRAMMB:   meanRAM,
		MaxRAMMB:    max(comp.maxRAMMB, ext.maxRAMMB),
		MeanDiskMBS: meanDisk,
		MaxDiskMBS:  max(comp.maxDiskMBS, ext.maxDiskMBS),
	}
}

func requireTools(names ...string) map[string]bool {
	available := make(map[string]bool, len(names))
	for _, name := range names {
		_, err := exec.LookPath(name)
		available[name] = err == nil
	}
	return available
}

func fileSHA256(path string) ([32]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return [32]byte{}, err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return [32]byte{}, err
	}
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

func collectManifest(root string) (map[string][32]byte, error) {
	manifest := make(map[string][32]byte)
	base := filepath.Base(filepath.Clean(root))
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("benchmark dataset contains symlink: %s", path)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		key := filepath.ToSlash(filepath.Join(base, rel))
		sum, err := fileSHA256(path)
		if err != nil {
			return err
		}
		manifest[key] = sum
		return nil
	})
	return manifest, err
}

func verifyExtracted(manifest map[string][32]byte, outputDir string) error {
	for rel, expected := range manifest {
		extractedPath := filepath.Join(outputDir, filepath.FromSlash(rel))
		actual, err := fileSHA256(extractedPath)
		if err != nil {
			return fmt.Errorf("verify %s: %w", rel, err)
		}
		if actual != expected {
			return fmt.Errorf("verify %s: SHA-256 mismatch", rel)
		}
	}
	return nil
}

func runPulsar(binary, archivePath, input, output string, originalSize int64, cold bool, version int, codec string, chunkSizeKB, workers int) (RunMetrics, error) {
	_ = os.Remove(archivePath)
	_ = os.RemoveAll(output)

	archiveName := strings.TrimSuffix(
		filepath.Base(archivePath),
		filepath.Ext(archivePath),
	)
	actualArchivePath := filepath.Join(
		filepath.Dir(archivePath),
		archiveName+".plsr",
	)

	_ = os.Remove(actualArchivePath)
	defer os.Remove(actualArchivePath)

	createArgs := []string{
		"create", archiveName, input,
		"-o", filepath.Dir(archivePath),
		"--workers", fmt.Sprint(workers),
		"-v", fmt.Sprint(version),
		"--codec", codec,
	}
	if version == 2 {
		createArgs = append(createArgs, "--chunk-size", fmt.Sprint(chunkSizeKB))
	}

	compStats, err := runCommandMonitored("", binary, originalSize, createArgs...)
	if err != nil {
		return RunMetrics{}, fmt.Errorf("Pulsar v%d (%s) create: %w", version, codec, err)
	}

	info, err := os.Stat(actualArchivePath)
	if err != nil {
		return RunMetrics{}, fmt.Errorf("expected archive %s: %w", actualArchivePath, err)
	}
	if compStats.meanDiskMBS == 0 && compStats.elapsed.Seconds() > 0 {
		compStats.meanDiskMBS = float64(originalSize+info.Size()) / compStats.elapsed.Seconds() / (1024 * 1024)
		compStats.maxDiskMBS = max(compStats.maxDiskMBS, compStats.meanDiskMBS)
	}

	evictArchive(actualArchivePath, cold)

	extStats, err := runCommandMonitored(
		"", binary, originalSize+info.Size(),
		"extract", actualArchivePath,
		"-o", output, "--workers", fmt.Sprint(workers),
	)
	if err != nil {
		return RunMetrics{}, fmt.Errorf("Pulsar v%d (%s) extract: %w", version, codec, err)
	}

	return combinePhaseMetrics(compStats, extStats, info.Size()), nil
}

func benchmarkExternal(
	archivePath, input, output, workDir string, originalSize int64, cold bool,
	createArgs, extractArgs func(archivePath, input, output string) []string,
) (RunMetrics, error) {
	_ = os.Remove(archivePath)
	_ = os.RemoveAll(output)

	create := createArgs(archivePath, input, output)
	compStats, err := runCommandMonitored(workDir, create[0], originalSize, create[1:]...)
	if err != nil {
		return RunMetrics{}, err
	}

	info, err := os.Stat(archivePath)
	if err != nil {
		return RunMetrics{}, err
	}

	evictArchive(archivePath, cold)

	if err := os.MkdirAll(output, 0755); err != nil {
		return RunMetrics{}, err
	}
	args := extractArgs(archivePath, input, output)
	extStats, err := runCommandMonitored(workDir, args[0], originalSize+info.Size(), args[1:]...)
	if err != nil {
		return RunMetrics{}, err
	}

	return combinePhaseMetrics(compStats, extStats, info.Size()), nil
}

func createGoZip(input, archivePath string) error {
	file, err := os.Create(archivePath)
	if err != nil {
		return err
	}
	writer := zip.NewWriter(file)

	root := filepath.Dir(input)
	err = filepath.Walk(input, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("benchmark dataset contains symlink: %s", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		if info.IsDir() {
			header.Name += "/"
		} else {
			header.Method = zip.Deflate
		}
		dst, err := writer.CreateHeader(header)
		if err != nil || info.IsDir() {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(dst, src)
		closeErr := src.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	closeErr := writer.Close()
	fileErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return fileErr
}

func extractGoZip(archivePath, output string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer reader.Close()

	for _, file := range reader.File {
		if !filepath.IsLocal(filepath.FromSlash(file.Name)) {
			return fmt.Errorf("invalid ZIP path: %s", file.Name)
		}
		dst := filepath.Join(output, filepath.FromSlash(file.Name))
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return err
		}
		src, err := file.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
		if err != nil {
			_ = src.Close()
			return err
		}
		_, copyErr := io.Copy(out, src)
		srcErr := src.Close()
		outErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if srcErr != nil {
			return srcErr
		}
		if outErr != nil {
			return outErr
		}
	}
	return nil
}

// runGoZipSubprocess spawns self as a subprocess so RSS and disk I/O are measured
// identically to external CLI baselines.
func runGoZipSubprocess(selfBin, archivePath, input, output string, originalSize int64, cold bool) (RunMetrics, error) {
	return benchmarkExternal(archivePath, input, output, "", originalSize, cold,
		func(a, i, _ string) []string {
			return []string{selfBin, "--gozip-mode", "create", "--gozip-archive", a, "--gozip-target", i}
		},
		func(a, _, o string) []string {
			return []string{selfBin, "--gozip-mode", "extract", "--gozip-archive", a, "--gozip-target", o}
		})
}

func medianAndSpreadDuration(values []time.Duration) (time.Duration, time.Duration) {
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	med := sorted[len(sorted)/2]
	spread := sorted[len(sorted)-1] - sorted[0]
	return med, spread
}

func medianInt64(values []int64) int64 {
	sorted := append([]int64(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[len(sorted)/2]
}

func medianFloat64(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[len(sorted)/2]
}

func maxFloat64(values []float64) float64 {
	var m float64
	for _, v := range values {
		if v > m {
			m = v
		}
	}
	return m
}

func totalSizeAndCount(root string) (int64, int, error) {
	var total int64
	var count int
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("benchmark dataset contains symlink: %s", path)
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			total += info.Size()
			count++
		}
		return nil
	})
	return total, count, err
}

func parseIntList(raw string, allowZero bool) ([]int, error) {
	parts := strings.Split(raw, ",")
	vals := make([]int, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		val, err := strconv.Atoi(p)
		if err != nil || val < 0 || (!allowZero && val == 0) {
			return nil, fmt.Errorf("invalid integer value %q", p)
		}
		vals = append(vals, val)
	}
	if len(vals) == 0 {
		return nil, fmt.Errorf("at least one value is required")
	}
	return vals, nil
}

func parseStringList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func printResult(r Result, originalSize int64) {
	ratio := float64(r.ArchiveSize) / float64(originalSize) * 100
	compressSpeed := float64(originalSize) / r.Compress.Seconds() / (1024 * 1024)
	extractSpeed := float64(originalSize) / r.Extract.Seconds() / (1024 * 1024)
	chunkCol := "-"
	if r.ShowDyn {
		chunkCol = "dyn"
	} else if r.ChunkKB > 0 {
		chunkCol = fmt.Sprintf("%d", r.ChunkKB)
	}
	workersCol := "Auto"
	if r.Workers > 0 {
		workersCol = fmt.Sprintf("%d", r.Workers)
	}

	fmt.Printf("%-18s %-8s %-9s %-11.2f %-10.2f %-9.2f %-11.2f %-9.2f %-11.2f %-12.2f %-11.1f %-11.1f %-13.1f %-13.1f\n",
		r.Name, workersCol, chunkCol,
		float64(r.ArchiveSize)/(1024*1024),
		r.Compress.Seconds(), r.CompressIQR.Seconds(), r.Extract.Seconds(), ratio,
		compressSpeed, extractSpeed,
		r.MeanRAMMB, r.MaxRAMMB, r.MeanDiskMBS, r.MaxDiskMBS)
}

func runRepeated(name string, workers int, chunkKB int, showDyn bool, runs int, cold bool, originalSize int64, manifest map[string][32]byte,
	tempDir, input string, benchmark Benchmark) error {
	var compressTimes, extractTimes []time.Duration
	var archiveSizes []int64
	var meanRAMs, maxRAMs, meanDisks, maxDisks []float64

	safeID := strings.NewReplacer(" ", "-", "/", "-", "(", "", ")", "", ",", "-").Replace(name)
	if showDyn {
		safeID = fmt.Sprintf("%s-dyn-%dw", safeID, workers)
	} else if chunkKB > 0 {
		safeID = fmt.Sprintf("%s-%dKB-%dw", safeID, chunkKB, workers)
	} else if workers > 0 {
		safeID = fmt.Sprintf("%s-%dw", safeID, workers)
	}

	for run := 0; run < runs; run++ {
		if cold {
			runtime.GC()
			evictTreeCache(input)
		}

		archivePath := filepath.Join(tempDir, fmt.Sprintf("bench-%s-%d.archive", safeID, run))
		output := filepath.Join(tempDir, fmt.Sprintf("out-%s-%d", safeID, run))

		var runErr error
		func() {
			defer os.RemoveAll(output)
			defer os.Remove(archivePath)

			m, err := benchmark(archivePath, input, output, originalSize, cold)
			if err != nil {
				runErr = fmt.Errorf("%s run %d: %w", name, run+1, err)
				return
			}
			if manifest != nil {
				if err := verifyExtracted(manifest, output); err != nil {
					runErr = fmt.Errorf("%s run %d verification failed: %w", name, run+1, err)
					return
				}
			}
			compressTimes = append(compressTimes, m.Compress)
			extractTimes = append(extractTimes, m.Extract)
			archiveSizes = append(archiveSizes, m.ArchiveSize)
			meanRAMs = append(meanRAMs, m.MeanRAMMB)
			maxRAMs = append(maxRAMs, m.MaxRAMMB)
			meanDisks = append(meanDisks, m.MeanDiskMBS)
			maxDisks = append(maxDisks, m.MaxDiskMBS)
		}()
		if runErr != nil {
			return runErr
		}
	}

	medComp, spreadComp := medianAndSpreadDuration(compressTimes)
	medExt, _ := medianAndSpreadDuration(extractTimes)

	printResult(Result{
		Name:        name,
		Workers:     workers,
		ChunkKB:     chunkKB,
		ShowDyn:     showDyn,
		ArchiveSize: medianInt64(archiveSizes),
		Compress:    medComp,
		CompressIQR: spreadComp,
		Extract:     medExt,
		MeanRAMMB:   medianFloat64(meanRAMs),
		MaxRAMMB:    maxFloat64(maxRAMs),
		MeanDiskMBS: medianFloat64(meanDisks),
		MaxDiskMBS:  maxFloat64(maxDisks),
	}, originalSize)
	return nil
}

func parseSelectionSet(raw string, valid []string) (map[string]bool, error) {
	selected := make(map[string]bool, len(valid))
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	if trimmed == "" || trimmed == "none" {
		return selected, nil
	}
	if trimmed == "all" {
		for _, v := range valid {
			selected[v] = true
		}
		return selected, nil
	}

	validSet := make(map[string]bool, len(valid))
	for _, v := range valid {
		validSet[v] = true
	}
	for _, item := range parseStringList(trimmed) {
		if !validSet[item] {
			return nil, fmt.Errorf("unknown selection %q (valid: %v)", item, valid)
		}
		selected[item] = true
	}
	return selected, nil
}

func benchmarkDataset(selfBin, binaryPath, inputRaw string, runs int, cold bool, versions, codecs map[string]bool, chunkSizes, workerCounts []int, baselines map[string]bool, verify bool, available map[string]bool) error {
	inputPath, err := filepath.Abs(inputRaw)
	if err != nil {
		return err
	}
	info, err := os.Stat(inputPath)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("input %q must be an existing directory", inputRaw)
	}

	originalSize, fileCount, err := totalSizeAndCount(inputPath)
	if err != nil {
		return err
	}
	if originalSize == 0 {
		return fmt.Errorf("dataset %q contains no data", inputPath)
	}

	var manifest map[string][32]byte
	if verify {
		manifest, err = collectManifest(inputPath)
		if err != nil {
			return fmt.Errorf("failed to build verification manifest: %w", err)
		}
	}

	if cold {
		runtime.GC()
		evictTreeCache(inputPath)
	}

	tempDir, err := os.MkdirTemp("", "pulsar-benchmark-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)

	fmt.Printf("\nDataset: %s (%d files)\nOriginal size: %.2f MB\nRuns: %d (cold-cache: %v)\nV2 Chunk sizes (KB): %v\n\n",
		inputPath, fileCount, float64(originalSize)/(1024*1024), runs, cold, chunkSizes)

	fmt.Printf("%-18s %-8s %-9s %-11s %-10s %-9s %-11s %-9s %-11s %-12s %-11s %-11s %-13s %-13s\n",
		"Format", "Workers", "Chunk KB", "Archive MB", "Compress s", "Spread s", "Extract s",
		"Ratio %", "Comp MB/s", "Extract MB/s",
		"Mean RAM MB", "Max RAM MB", "Mean Disk MB/s", "Max Disk MB/s")

	pulsarBench := func(version int, codec string, cKB, workers int) Benchmark {
		return func(a, i, o string, origSize int64, isCold bool) (RunMetrics, error) {
			return runPulsar(binaryPath, a, i, o, origSize, isCold, version, codec, cKB, workers)
		}
	}

	codecList := make([]string, 0, 3)
	for _, c := range []string{"deflate", "zstd", "stored"} {
		if codecs[c] {
			codecList = append(codecList, c)
		}
	}

	// Pulsar V1 matrix
	if versions["1"] {
		for _, codec := range codecList {
			for _, workers := range workerCounts {
				name := fmt.Sprintf("PulsarV1-%s", codec)
				if err := runRepeated(name, workers, 0, false, runs, cold, originalSize, manifest, tempDir, inputPath, pulsarBench(1, codec, 0, workers)); err != nil {
					return err
				}
			}
		}
	}

	// Pulsar V2 matrix
	if versions["2"] {
		for _, cKB := range chunkSizes {
			showDyn := cKB == 0
			for _, codec := range codecList {
				for _, workers := range workerCounts {
					name := fmt.Sprintf("PulsarV2-%s", codec)
					if err := runRepeated(name, workers, cKB, showDyn, runs, cold, originalSize, manifest, tempDir, inputPath, pulsarBench(2, codec, cKB, workers)); err != nil {
						return err
					}
				}
			}
		}
	}

	parent, base := filepath.Dir(inputPath), filepath.Base(inputPath)

	// Must-haves: tar + zstd, tar + pigz, 7z LZMA2, Info-ZIP, 7z Deflate
	if baselines["zstd"] && available["tar"] && available["zstd"] {
		bench := func(a, _, o string, origSize int64, isCold bool) (RunMetrics, error) {
			return benchmarkExternal(a, inputPath, o, parent, origSize, isCold,
				func(a, _, _ string) []string {
					return []string{"tar", "-I", "zstd -T0 -3", "-cf", a, "-C", parent, base}
				},
				func(a, _, o string) []string {
					return []string{"tar", "-I", "zstd -d", "-xf", a, "-C", o}
				})
		}
		if err := runRepeated("tar + zstd", 0, 0, false, runs, cold, originalSize, manifest, tempDir, inputPath, bench); err != nil {
			return err
		}
	}

	if baselines["pigz"] && available["tar"] && available["pigz"] {
		bench := func(a, _, o string, origSize int64, isCold bool) (RunMetrics, error) {
			return benchmarkExternal(a, inputPath, o, parent, origSize, isCold,
				func(a, _, _ string) []string {
					return []string{"tar", "-I", "pigz -6", "-cf", a, "-C", parent, base}
				},
				func(a, _, o string) []string {
					return []string{"tar", "-I", "pigz -d", "-xf", a, "-C", o}
				})
		}
		if err := runRepeated("tar + pigz", 0, 0, false, runs, cold, originalSize, manifest, tempDir, inputPath, bench); err != nil {
			return err
		}
	}

	sevenZipBin := ""
	if available["7zz"] {
		sevenZipBin = "7zz"
	} else if available["7z"] {
		sevenZipBin = "7z"
	}
	if sevenZipBin != "" {
		if baselines["7z-lzma2"] {
			bench := func(a, i, o string, origSize int64, isCold bool) (RunMetrics, error) {
				return benchmarkExternal(a, i, o, parent, origSize, isCold,
					func(a, _, _ string) []string {
						return []string{sevenZipBin, "a", "-y", "-bd", "-t7z", "-m0=lzma2", "-mx=5", "-mmt=on", a, base}
					},
					func(a, _, o string) []string {
						return []string{sevenZipBin, "x", "-y", "-bd", "-o" + o, a}
					})
			}
			if err := runRepeated("7z LZMA2", 0, 0, false, runs, cold, originalSize, manifest, tempDir, inputPath, bench); err != nil {
				return err
			}
		}

		if baselines["7z-deflate"] {
			bench := func(a, i, o string, origSize int64, isCold bool) (RunMetrics, error) {
				return benchmarkExternal(a, i, o, parent, origSize, isCold,
					func(a, _, _ string) []string {
						return []string{sevenZipBin, "a", "-y", "-bd", "-tzip", "-mm=Deflate", "-mx=6", "-mmt=on", a, base}
					},
					func(a, _, o string) []string {
						return []string{sevenZipBin, "x", "-y", "-bd", "-o" + o, a}
					})
			}
			if err := runRepeated("7z Deflate", 0, 0, false, runs, cold, originalSize, manifest, tempDir, inputPath, bench); err != nil {
				return err
			}
		}
	}

	if baselines["zip"] && available["zip"] && available["unzip"] {
		bench := func(a, i, o string, origSize int64, isCold bool) (RunMetrics, error) {
			return benchmarkExternal(a, i, o, parent, origSize, isCold,
				func(a, _, _ string) []string { return []string{"zip", "-q", "-r", "-6", a, base} },
				func(a, _, o string) []string { return []string{"unzip", "-q", a, "-d", o} })
		}
		if err := runRepeated("Info-ZIP", 1, 0, false, runs, cold, originalSize, manifest, tempDir, inputPath, bench); err != nil {
			return err
		}
	}

	// Strongly recommended: Go archive/zip (subprocess), SquashFS (zstd), tar + xz -T0
	if baselines["gozip"] {
		bench := func(a, i, o string, origSize int64, isCold bool) (RunMetrics, error) {
			return runGoZipSubprocess(selfBin, a, i, o, origSize, isCold)
		}
		if err := runRepeated("Go archive/zip", 1, 0, false, runs, cold, originalSize, manifest, tempDir, inputPath, bench); err != nil {
			return err
		}
	}

	if baselines["squashfs"] && available["mksquashfs"] && available["unsquashfs"] {
		bench := func(a, i, o string, origSize int64, isCold bool) (RunMetrics, error) {
			return benchmarkExternal(a, i, o, parent, origSize, isCold,
				func(a, _, _ string) []string {
					return []string{"mksquashfs", base, a, "-comp", "zstd", "-Xcompression-level", "3", "-b", "1M", "-no-progress", "-quiet"}
				},
				func(a, _, o string) []string {
					return []string{"unsquashfs", "-f", "-d", filepath.Join(o, base), a}
				})
		}
		if err := runRepeated("SquashFS-zstd", 0, 1024, false, runs, cold, originalSize, manifest, tempDir, inputPath, bench); err != nil {
			return err
		}
	}

	if baselines["xz"] && available["tar"] && available["xz"] {
		bench := func(a, _, o string, origSize int64, isCold bool) (RunMetrics, error) {
			return benchmarkExternal(a, inputPath, o, parent, origSize, isCold,
				func(a, _, _ string) []string {
					return []string{"tar", "-I", "xz -T0", "-cf", a, "-C", parent, base}
				},
				func(a, _, o string) []string {
					return []string{"tar", "-I", "xz -d", "-xf", a, "-C", o}
				})
		}
		if err := runRepeated("tar + xz", 0, 0, false, runs, cold, originalSize, manifest, tempDir, inputPath, bench); err != nil {
			return err
		}
	}

	// Floors & single-threaded reference: tar (stored), zip -0 (stored), tar + gzip
	if baselines["tar"] && available["tar"] {
		bench := func(a, _, o string, origSize int64, isCold bool) (RunMetrics, error) {
			return benchmarkExternal(a, inputPath, o, parent, origSize, isCold,
				func(a, _, _ string) []string {
					return []string{"tar", "-cf", a, "-C", parent, base}
				},
				func(a, _, o string) []string {
					return []string{"tar", "-xf", a, "-C", o}
				})
		}
		if err := runRepeated("tar (stored)", 1, 0, false, runs, cold, originalSize, manifest, tempDir, inputPath, bench); err != nil {
			return err
		}
	}

	if baselines["zip-stored"] && available["zip"] && available["unzip"] {
		bench := func(a, i, o string, origSize int64, isCold bool) (RunMetrics, error) {
			return benchmarkExternal(a, i, o, parent, origSize, isCold,
				func(a, _, _ string) []string { return []string{"zip", "-q", "-r", "-0", a, base} },
				func(a, _, o string) []string { return []string{"unzip", "-q", a, "-d", o} })
		}
		if err := runRepeated("zip -0 (stored)", 1, 0, false, runs, cold, originalSize, manifest, tempDir, inputPath, bench); err != nil {
			return err
		}
	}

	if baselines["gzip"] && available["tar"] && available["gzip"] {
		bench := func(a, _, o string, origSize int64, isCold bool) (RunMetrics, error) {
			return benchmarkExternal(a, inputPath, o, parent, origSize, isCold,
				func(a, _, _ string) []string {
					return []string{"tar", "-I", "gzip -6", "-cf", a, "-C", parent, base}
				},
				func(a, _, o string) []string {
					return []string{"tar", "-I", "gzip -d", "-xf", a, "-C", o}
				})
		}
		if err := runRepeated("tar + gzip", 1, 0, false, runs, cold, originalSize, manifest, tempDir, inputPath, bench); err != nil {
			return err
		}
	}

	return nil
}

func main() {
	gozipMode := flag.String("gozip-mode", "", "Internal subprocess mode for Go archive/zip baseline")
	gozipArchive := flag.String("gozip-archive", "", "Internal subprocess archive path")
	gozipTarget := flag.String("gozip-target", "", "Internal subprocess input/output path")

	binary := flag.String("plsr", "./plsr", "Path to Pulsar executable")
	input := flag.String("input", "", "Comma-separated input directories to benchmark")
	runs := flag.Int("runs", 3, "Number of benchmark repetitions")
	cold := flag.Bool("cold", true, "Evict OS page cache before each run and extraction")
	versionsFlag := flag.String("versions", "2", "Comma-separated Pulsar versions to benchmark (1, 2, all, or none)")
	codecsFlag := flag.String("codecs", "zstd,deflate,stored", "Comma-separated Pulsar codecs to benchmark (deflate, zstd, stored, all, or none)")
	chunkSizesFlag := flag.String("chunk-sizes", "4096,8192", "Comma-separated chunk sizes in KB for Pulsar V2 (0 = dynamic)")
	workersFlag := flag.String("workers", "0", "Comma-separated worker counts to benchmark (0 = Auto)")
	baselinesFlag := flag.String("baselines", "all", "Comma-separated baselines (all, none, or subset of: zstd,pigz,7z-lzma2,7z-deflate,zip,gozip,squashfs,xz,tar,zip-stored,gzip)")
	verify := flag.Bool("verify", true, "Verify extracted files SHA-256 byte-for-byte against input")
	flag.Parse()

	if *gozipMode != "" {
		switch *gozipMode {
		case "create":
			if err := createGoZip(*gozipTarget, *gozipArchive); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		case "extract":
			if err := extractGoZip(*gozipArchive, *gozipTarget); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		default:
			os.Exit(1)
		}
		return
	}

	if *input == "" || *runs <= 0 {
		flag.Usage()
		os.Exit(1)
	}

	datasets := parseStringList(*input)
	if len(datasets) == 0 {
		flag.Usage()
		os.Exit(1)
	}

	versions, err := parseSelectionSet(*versionsFlag, []string{"1", "2"})
	if err != nil {
		panic(err)
	}
	codecs, err := parseSelectionSet(*codecsFlag, []string{"deflate", "zstd", "stored"})
	if err != nil {
		panic(err)
	}
	baselines, err := parseSelectionSet(*baselinesFlag, []string{
		"zstd", "pigz", "7z-lzma2", "7z-deflate", "zip",
		"gozip", "squashfs", "xz",
		"tar", "zip-stored", "gzip",
	})
	if err != nil {
		panic(err)
	}

	chunkSizes, err := parseIntList(*chunkSizesFlag, true)
	if err != nil {
		panic(err)
	}
	workerCounts, err := parseIntList(*workersFlag, true)
	if err != nil {
		panic(err)
	}

	selfBin, err := os.Executable()
	if err != nil {
		panic(err)
	}

	binaryPath, err := filepath.Abs(*binary)
	if err != nil {
		panic(err)
	}
	if _, err := os.Stat(binaryPath); err != nil {
		panic(fmt.Errorf("Pulsar binary not found: %w", err))
	}

	available := requireTools("zip", "unzip", "7z", "7zz", "mksquashfs", "unsquashfs", "tar", "pigz", "gzip", "zstd", "xz")

	for _, ds := range datasets {
		if err := benchmarkDataset(selfBin, binaryPath, ds, *runs, *cold, versions, codecs, chunkSizes, workerCounts, baselines, *verify, available); err != nil {
			panic(err)
		}
	}
}
