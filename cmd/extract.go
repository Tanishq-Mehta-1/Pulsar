package main

import (
	"fmt"
	"os"
	archive "pulsar/internal"
	"sync/atomic"
	"time"
)

func extract(path string, dst string, numWorkers int, targets []string, quiet bool) error {

	reader := archive.ArchiveReader{}
	if err := reader.OpenArchive(path); err != nil {
		return err
	}

	defer reader.Close()

	if numWorkers < 0 {
		return fmt.Errorf("EXTRACT::invalid worker count")
	} else if numWorkers == 0 {
		numWorkers = archive.ResolveWorkers(numWorkers, "extract")
	}

	totalBytes := reader.ExtractBytes(targets)
	var doneBytes atomic.Int64
	reader.Progress = &doneBytes
	start := time.Now()
	pb := startProgress("Extracting", totalBytes, &doneBytes, quiet)
	defer pb.Stop()

	if len(targets) == 0 {
		if err := reader.ExtractAllConcurrent(dst, numWorkers); err != nil {
			return err
		}
	} else {
		if err := reader.ExtractSelectedConcurrent(dst, targets, numWorkers); err != nil {
			return err
		}
	}
	pb.Stop()

	if !quiet {
		elapsed := time.Since(start).Round(time.Millisecond)
		check := styleGreen(os.Stdout, "✓")
		if dst != "" {
			fmt.Printf("%s Extracted to %s (%s) in %s\n", check, dst, formatSize(uint64(totalBytes)), elapsed)
		} else {
			fmt.Printf("%s Extracted locally (%s) in %s\n", check, formatSize(uint64(totalBytes)), elapsed)
		}
	}

	return nil
}
