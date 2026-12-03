package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	archive "pulsar/internal"
	"sync/atomic"
	"time"
)

const KB = 1024

func processArg(
	path string,
	files,
	dirs []string) ([]string, []string, error) {

	info, err := os.Stat(path)
	if err != nil {
		return files, dirs, err
	}

	if info.IsDir() {
		dirs = append(dirs, path)
	} else if info.Mode().IsRegular() {
		files = append(files, path)
	} else {
		return files, dirs, fmt.Errorf("unsupported input type: %s", path)
	}

	return files, dirs, nil
}

func computeInputBytes(files, dirs []string) int64 {
	var total int64
	for _, f := range files {
		if info, err := os.Stat(f); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
	}
	for _, d := range dirs {
		_ = filepath.WalkDir(d, func(_ string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return nil
			}
			if info, statErr := entry.Info(); statErr == nil && info.Mode().IsRegular() {
				total += info.Size()
			}
			return nil
		})
	}
	return total
}

func createV1(
	path string,
	files []string,
	dirs []string,
	outputDir string,
	numWorkers int,
	codecStr string,
	preset archive.CompressionMethod,
	quiet bool) (err error) {

	codec, err := archive.ParseCodec(codecStr)
	if err != nil {
		return err
	}

	writer := archive.ArchiveWriterV1{}
	if err := writer.CreateArchive(path, outputDir); err != nil {
		return fmt.Errorf("CREATE::%w", err)
	}

	totalBytes := computeInputBytes(files, dirs)
	var doneBytes atomic.Int64
	writer.Progress = &doneBytes
	start := time.Now()
	pb := startProgress("Compressing", totalBytes, &doneBytes, quiet)
	defer pb.Stop()

	defer func() {
		if err != nil {
			writer.OutputFile.Close()
			remErr := os.Remove(writer.OutputFile.Name())
			err = errors.Join(err, remErr)
		}
	}()

	fileEntries := make([]archive.FileStruct, len(files))

	for i, file := range files {
		fileEntries[i] = archive.FileStruct{Path: file, Method: preset}
	}

	if err := writer.AddFilesConcurrent(fileEntries, numWorkers, codec); err != nil {
		return fmt.Errorf("CREATE::%w", err)
	}

	for _, dir := range dirs {
		if err := writer.AddDirectory(dir, numWorkers, codec, preset); err != nil {
			return fmt.Errorf("CREATE::%w", err)
		}
	}

	archiveOut := writer.OutputFile.Name()
	if err := writer.Close(); err != nil {
		return err
	}
	pb.Stop()

	if !quiet {
		printCreateSummary(archiveOut, 1, codecStr, totalBytes, time.Since(start))
	}

	return nil
}

func createV2(
	path string,
	files []string,
	dirs []string,
	outputDir string,
	numWorkers int,
	chunkSize uint32,
	codec_str string,
	preset archive.CompressionMethod,
	quiet bool) (err error) {

	writer := archive.ArchiveWriterV2{}
	if err := writer.CreateArchive(path, outputDir, chunkSize); err != nil {
		return fmt.Errorf("CREATE::%w", err)
	}

	totalBytes := computeInputBytes(files, dirs)
	var doneBytes atomic.Int64
	writer.Progress = &doneBytes
	start := time.Now()
	pb := startProgress("Compressing", totalBytes, &doneBytes, quiet)
	defer pb.Stop()

	defer func() {
		if err != nil {
			writer.OutputFile.Close()
			remErr := os.Remove(writer.OutputFile.Name())
			err = errors.Join(err, remErr)
		}
	}()

	fileEntries := make([]archive.FileStruct, len(files))

	for i, file := range files {
		fileEntries[i] = archive.FileStruct{Path: file, Method: preset}
	}

	codec, err := archive.ParseCodec(codec_str)
	if err != nil {
		return fmt.Errorf("CREATE::%v", err)
	}

	if err := writer.AddFilesConcurrent(fileEntries, numWorkers, codec); err != nil {
		return fmt.Errorf("CREATE::%v", err)
	}

	for _, dir := range dirs {
		if err := writer.AddDirectory(dir, numWorkers, codec, preset); err != nil {
			return fmt.Errorf("CREATE::%v", err)
		}
	}

	archiveOut := writer.OutputFile.Name()
	if err := writer.Close(); err != nil {
		return err
	}
	pb.Stop()

	if !quiet {
		printCreateSummary(archiveOut, 2, codec_str, totalBytes, time.Since(start))
	}

	return nil
}

func printCreateSummary(archiveOut string, version int, codec string, origBytes int64, elapsed time.Duration) {
	var archiveSize int64
	if info, err := os.Stat(archiveOut); err == nil {
		archiveSize = info.Size()
	}

	check := styleGreen(os.Stdout, "✓")
	if origBytes > 0 && archiveSize > 0 {
		ratio := float64(archiveSize) / float64(origBytes) * 100
		fmt.Printf("%s Created %s (v%d, %s) — %s -> %s (%.1f%%) in %s\n",
			check, archiveOut, version, codec,
			formatSize(uint64(origBytes)), formatSize(uint64(archiveSize)), ratio,
			elapsed.Round(time.Millisecond))
		return
	}
	fmt.Printf("%s Created %s (v%d, %s) — %s in %s\n",
		check, archiveOut, version, codec, formatSize(uint64(archiveSize)), elapsed.Round(time.Millisecond))
}

func create(
	path string,
	files []string,
	dirs []string,
	outputDir string,
	version int,
	numWorkers int,
	chunkSize uint32,
	codec string,
	preset archive.CompressionMethod,
	quiet bool) (err error) {

	if numWorkers < 0 {
		return fmt.Errorf("CREATE::invalid worker count")
	} else if numWorkers == 0 {
		numWorkers = archive.ResolveWorkers(numWorkers, codec)
	}

	if chunkSize > archive.MAXCHUNKSIZE/KB {
		return fmt.Errorf("CREATE::invalid chunk-size: %d, must be in range [0, %d]", chunkSize, archive.MAXCHUNKSIZE/KB)
	}

	switch version {
	case 1:
		return createV1(path, files, dirs, outputDir, numWorkers, codec, preset, quiet)
	case 2:
		return createV2(path, files, dirs, outputDir, numWorkers, chunkSize*KB, codec, preset, quiet)
	default:
		return fmt.Errorf("CREATE::invalid writer version")
	}
}
