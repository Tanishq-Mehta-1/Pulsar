package main

import (
	"fmt"
	archive "pulsar/internal"
)

func extract(path string, dst string, numWorkers int, targets []string) error {

	reader := archive.ArchiveReader{}
	if err := reader.OpenArchive(path); err != nil {
		return err
	}

	defer reader.Close()

	if numWorkers < 0 {
		return fmt.Errorf("EXTRACT::invalid worker count")
	} else if numWorkers == 0 {
		numWorkers = archive.ResolveWorkers(numWorkers, "extract")
		// fmt.Printf("Workers assigned: %d", numWorkers)
	}

	if len(targets) == 0 {
		if err := reader.ExtractAllConcurrent(dst, numWorkers); err != nil {
			return err
		}
	} else {
		if err := reader.ExtractSelectedConcurrent(dst, targets, numWorkers); err != nil {
			return err
		}
	}

	if dst != "" {
		fmt.Printf("Extracted to %s\n", dst)
	} else {
		fmt.Printf("Extracted locally\n")
	}

	return nil
}
