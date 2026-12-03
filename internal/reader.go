package archive

import (
	"compress/flate"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
)

type ArchiveReader struct {
	OutputFile *os.File
	Files      []FileEntry
	FilesV2    []FileEntryChunk
	ChunksV2   []ChunkEntry
	Version    uint16
	Status     ObjStatus
	Progress   *atomic.Int64
}

func (reader *ArchiveReader) validateChunks() (bool, error) {
	if reader.Version != 2 || reader.Status != Created {
		return false, fmt.Errorf("READER::validating the wrong archive")
	}

	for i, chunk := range reader.ChunksV2 {
		if chunk.ChunkID != uint32(i) {
			return false, fmt.Errorf("READER::chunk id not sequential: got %d, want %d", chunk.ChunkID, i)
		}
	}

	for _, file := range reader.FilesV2 {
		switch file.Type {
		case Directory:
			if len(file.Spans) != 0 {
				return false, fmt.Errorf("READER::invalid directory: span count %d > 0", len(file.Spans))
			}
		case File:
			if file.OriginalSize == 0 && len(file.Spans) != 0 {
				return false, fmt.Errorf("READER::empty file must have 0 spans, got %d", len(file.Spans))
			}
			if file.OriginalSize > 0 && len(file.Spans) == 0 {
				return false, fmt.Errorf("READER::non-empty file %q has 0 spans", file.Filename)
			}
		}
	}

	return true, nil
}

func (reader *ArchiveReader) OpenArchive(
	path string) error {

	if reader.Status != Created {
		return fmt.Errorf("READER::invalid ArchiveReader status %d", reader.Status)
	}

	if filepath.Ext(path) != ".plsr" {
		return fmt.Errorf("READER::invalid archive extension")
	}

	file, err := os.Open(path)
	if err != nil {
		return err
	}

	ok := false

	defer func() {
		if !ok {
			file.Close()
			reader.Status = Failed
			reader.Files = nil
			reader.FilesV2 = nil
			reader.ChunksV2 = nil
		}
	}()

	outputFileInfo, err := file.Stat()
	if err != nil {
		return err
	}

	//lower bound
	if outputFileInfo.Size() < int64(HeaderSize+FooterSizeV1) {
		return fmt.Errorf("READER::selected archive size: %d is smaller than min size: %d", outputFileInfo.Size(), HeaderSize+FooterSizeV1)
	}

	//read header
	headerBuffer := make([]byte, HeaderSize)

	n, err := file.ReadAt(headerBuffer, 0)
	if err != nil || n != HeaderSize {
		if err != nil {
			return err
		}

		return fmt.Errorf("READER::read %d bytes instead of %d", n, HeaderSize)
	}

	header, err := DeserializeHeader([12]byte(headerBuffer))
	if err != nil {
		return err
	}

	switch header.Version {
	case 1:
		reader.Version = 1

		footerBuffer := make([]byte, FooterSizeV1)
		n, err = file.ReadAt(footerBuffer, outputFileInfo.Size()-int64(FooterSizeV1))
		if err != nil || n != FooterSizeV1 {
			if err != nil {
				return err
			}

			return fmt.Errorf("READER::read %d bytes instead of %d", n, FooterSizeV1)
		}

		archiveFooter, err := DeserializeFooterV1([24]byte(footerBuffer))
		if err != nil {
			return err
		}

		//validate footer
		size := uint64(outputFileInfo.Size())
		footerStart := size - uint64(FooterSizeV1)

		if archiveFooter.DirectoryOffset < uint64(HeaderSize) ||
			archiveFooter.DirectoryOffset > footerStart ||
			archiveFooter.DirectorySize != footerStart-archiveFooter.DirectoryOffset {
			return fmt.Errorf("READER::footer directory offset and size don't match archive size")
		}

		//read the directory
		directoryData := make([]byte, archiveFooter.DirectorySize)
		n, err = file.ReadAt(directoryData, int64(archiveFooter.DirectoryOffset))
		if err != nil || n != int(archiveFooter.DirectorySize) {
			if err != nil {
				return err
			}

			return fmt.Errorf("READER::read %d bytes instead of %d", n, archiveFooter.DirectorySize)
		}

		//extract file entries
		position := 0
		filesRead := 0

		for position < len(directoryData) {
			fileEntry, bytesRead, err := DeserializeFileEntry(directoryData[position:])
			if err != nil {

				//undo changes
				reader.Files = nil
				return err
			}
			switch fileEntry.Type {

			case Directory:
				// Directory entries don't reference file data.
				if fileEntry.DataOffset != 0 ||
					fileEntry.CompressedSize != 0 ||
					fileEntry.OriginalSize != 0 {
					return fmt.Errorf("READER::invalid directory entry")
				}

			case File:
				end := fileEntry.DataOffset + fileEntry.CompressedSize

				if fileEntry.DataOffset < uint64(HeaderSize) ||
					end < fileEntry.DataOffset ||
					end > archiveFooter.DirectoryOffset {
					return fmt.Errorf("READER::incorrect file entry data offset")
				}

				if fileEntry.CompressionMethod == None &&
					fileEntry.OriginalSize != fileEntry.CompressedSize {
					return fmt.Errorf("READER::incorrect compression for Method: NONE")
				}

				switch fileEntry.CompressionMethod {
				case None, BestCompression, BestSpeed, HuffmanOnly, Default:
				default:
					return fmt.Errorf("READER::incorrect compression method")
				}
			}

			reader.Files = append(reader.Files, *fileEntry)
			position += bytesRead
			filesRead++
		}

		if position != len(directoryData) {
			//undo changes
			reader.Files = nil
			return errors.New("READER::error reading central directory")
		}

		if filesRead != int(archiveFooter.EntryCount) {
			//undo changes
			reader.Files = nil
			return fmt.Errorf("READER::read %d files instead of %d", filesRead, archiveFooter.EntryCount)
		}
	case 2:
		reader.Version = 2

		footerBuffer := make([]byte, FooterSizeV2)
		n, err = file.ReadAt(footerBuffer, outputFileInfo.Size()-int64(FooterSizeV2))
		if err != nil || n != FooterSizeV2 {
			if err != nil {
				return err
			}

			return fmt.Errorf("READER::read %d bytes instead of %d", n, FooterSizeV2)
		}

		archiveFooter, err := DeserializeFooterV2([28]byte(footerBuffer))
		if err != nil {
			return err
		}

		//validate footer
		minSize := uint64(archiveFooter.EntryCount)*uint64(FileEntryChunkLength) +
			uint64(archiveFooter.ChunkCount)*uint64(ChunkEntryLength)

		if archiveFooter.DirectorySize < minSize {
			return fmt.Errorf("READER::directory size: %d smaller than minSize: %d", archiveFooter.DirectorySize, minSize)
		}

		size := uint64(outputFileInfo.Size())
		footerStart := size - uint64(FooterSizeV2)

		if archiveFooter.DirectoryOffset < uint64(HeaderSize) ||
			archiveFooter.DirectoryOffset > footerStart ||
			archiveFooter.DirectorySize != footerStart-archiveFooter.DirectoryOffset {
			return fmt.Errorf("READER::footer directory offset and size don't match archive size")
		}

		//read the directory
		directoryData := make([]byte, archiveFooter.DirectorySize)
		n, err = file.ReadAt(directoryData, int64(archiveFooter.DirectoryOffset))
		if err != nil || n != int(archiveFooter.DirectorySize) {
			if err != nil {
				return err
			}

			return fmt.Errorf("READER::read %d bytes instead of %d", n, archiveFooter.DirectorySize)
		}

		//extract file entries
		position := 0
		filesRead := 0

		idMap := make(map[uint32]bool)
		seenPaths := make(map[string]bool)
		for filesRead < int(archiveFooter.EntryCount) {

			fileEntry, bytesRead, err := DeserializeFileEntryChunk(directoryData[position:])
			if err != nil {

				//undo changes
				reader.FilesV2 = nil
				return err
			}

			if fileEntry.FilenameLength == 0 ||
				len(fileEntry.Filename) != int(fileEntry.FilenameLength) {
				return fmt.Errorf("READER::invalid filename length")
			}

			if seenPaths[fileEntry.Filename] {
				return fmt.Errorf(
					"READER::duplicate archive path: %s",
					fileEntry.Filename,
				)
			}

			seenPaths[fileEntry.Filename] = true

			switch fileEntry.Type {

			case Directory:
				// Directory entries don't reference file data.
				if fileEntry.OriginalSize != 0 ||
					// fileEntry.ChunkCount != 0 ||
					fileEntry.FileID != 0 {
					return fmt.Errorf("READER::invalid directory entry")
				}

			case File:
				if fileEntry.FileID == 0 {
					return fmt.Errorf("READER::FileID 0 is reserved")
				}

				if _, ok := idMap[fileEntry.FileID]; ok {
					return fmt.Errorf("READER::duplicate file id: %d", fileEntry.FileID)
				}
				idMap[fileEntry.FileID] = true

			default:
				return fmt.Errorf("READER::invalid fileEntry type")
			}

			reader.FilesV2 = append(reader.FilesV2, *fileEntry)
			position += bytesRead
			filesRead++
		}

		//extract chunk entries
		chunksRead := 0

		for chunksRead < int(archiveFooter.ChunkCount) {
			chunkEntry, bytesRead, err := DeserializeChunkEntry(directoryData[position:])
			if err != nil {
				//undo changes
				reader.ChunksV2 = nil
				return err
			}

			end := chunkEntry.DataOffset + chunkEntry.CompressedSize

			if chunkEntry.DataOffset < uint64(HeaderSize) ||
				end < chunkEntry.DataOffset ||
				end > archiveFooter.DirectoryOffset {
				return fmt.Errorf("READER::invalid chunk data offset")
			}

			switch chunkEntry.CompressionMethod {
			case HuffmanOnly, Default, BestCompression, BestSpeed, None:
			default:
				return fmt.Errorf("READER::invalid chunk compression method: %d", chunkEntry.CompressionMethod)
			}

			if chunkEntry.CompressionMethod == None && chunkEntry.OriginalSize != chunkEntry.CompressedSize {
				return fmt.Errorf("READER::chunk with invalid [None] compression")
			}

			reader.ChunksV2 = append(reader.ChunksV2, *chunkEntry)

			position += bytesRead
			chunksRead++
		}

		if position != len(directoryData) {
			//undo changes
			reader.FilesV2 = nil
			reader.ChunksV2 = nil
			return errors.New("READER::error reading central directory")
		}

		if chunksRead != int(archiveFooter.ChunkCount) {
			//undo changes
			reader.FilesV2 = nil
			reader.ChunksV2 = nil
			return fmt.Errorf("READER::read %d chunks instead of %d", chunksRead, archiveFooter.ChunkCount)
		}

		for _, fileEntry := range reader.FilesV2 {
			totalChunks := uint32(len(reader.ChunksV2))

			var sumLen uint64 = 0
			for _, span := range fileEntry.Spans {
				if span.ChunkID >= totalChunks {
					return fmt.Errorf("READER::invalid ChunkID: %d, with total chunks: %d", span.ChunkID, totalChunks)
				}

				if uint64(span.OffsetInChunk)+uint64(span.Length) > reader.ChunksV2[span.ChunkID].OriginalSize {
					return fmt.Errorf("READER::invalid chunk offset and length for span")
				}

				sumLen += uint64(span.Length)
			}

			if sumLen != fileEntry.OriginalSize {
				return fmt.Errorf("READER::sum of span lengths : %d does not match FileEntry's length: %d", sumLen, fileEntry.OriginalSize)
			}
		}

		if filesRead != int(archiveFooter.EntryCount) {
			//undo changes
			reader.FilesV2 = nil
			reader.ChunksV2 = nil
			return fmt.Errorf("READER::read %d files instead of %d", filesRead, archiveFooter.EntryCount)
		}

		if ok, err := reader.validateChunks(); !ok {
			return fmt.Errorf("READER::invalid chunks in archive: %w", err)
		}

	default:
		return fmt.Errorf("READER::invalid archive version: %d", header.Version)
	}

	//read footer
	reader.OutputFile = file
	reader.Status = Active
	ok = true

	return nil
}

func (reader *ArchiveReader) ExtractFile(
	fileName string,
	dst string) (err error) {

	if reader.Status != Active {
		return fmt.Errorf("READER::invalid ArchiveWriter status %d", reader.Status)
	}

	if len(fileName) > 255 {
		return errors.New("READER::filename is too long")
	}

	var requiredFileEntry FileEntry
	found := false
	for _, fileEntry := range reader.Files {
		if fileEntry.Filename == fileName {
			requiredFileEntry, found = fileEntry, true
			break
		}
	}

	if !found {
		return fmt.Errorf("READER::no file with name: %s found in the archive", fileName)
	}

	dist, err := os.Create(dst)
	if err != nil {
		return err
	}

	defer dist.Close()

	//extract file and put into dist
	success := false

	defer func() {
		if !success {
			if rmErr := os.Remove(dist.Name()); rmErr != nil {
				err = errors.Join(err, fmt.Errorf("READER::error deleting file: %s after failed extraction", dist.Name()), rmErr)
				return
			}

			return
		}
	}()

	switch requiredFileEntry.CompressionMethod {
	case None:

		hasher := crc32.NewIEEE()
		multiWriter := io.MultiWriter(hasher, dist)

		sectionReader := io.NewSectionReader(
			reader.OutputFile,
			int64(requiredFileEntry.DataOffset),
			int64(requiredFileEntry.OriginalSize))

		n, err := io.Copy(multiWriter, sectionReader)
		if n != int64(requiredFileEntry.OriginalSize) || err != nil {
			if err != nil {
				return err
			}

			err = fmt.Errorf("READER::wrote %d bytes instead of %d", n, requiredFileEntry.OriginalSize)
			return err
		}

		checksum := hasher.Sum32()
		if checksum != requiredFileEntry.Checksum {
			err = fmt.Errorf("READER::checksum invalid. Calculated: %d, Actual: %d", checksum, requiredFileEntry.Checksum)
			return err
		}
	case Default, BestSpeed, BestCompression, HuffmanOnly:

		if err = reader.extractCompressed(requiredFileEntry, dist); err != nil {
			return err
		}
	default:
		return errors.New("READER::unsupported compression method")
	}

	success = true
	return nil
}

// normalizeTargetPath converts a user-supplied selector into a canonical
// slash-separated archive path and rejects empty or traversal paths.
func normalizeTargetPath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", fmt.Errorf("READER::empty target path")
	}

	slash := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(slash, "/") {
		return "", fmt.Errorf("READER::invalid target path: %s", raw)
	}

	cleaned := path.Clean(slash)
	cleaned = strings.TrimPrefix(cleaned, "./")
	cleaned = strings.Trim(cleaned, "/")

	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("READER::invalid target path: %s", raw)
	}
	if !filepath.IsLocal(filepath.FromSlash(cleaned)) {
		return "", fmt.Errorf("READER::invalid target path: %s", raw)
	}

	return cleaned, nil
}

func normalizeArchiveEntryPath(raw string) string {
	slash := strings.ReplaceAll(raw, "\\", "/")
	cleaned := strings.TrimPrefix(path.Clean(slash), "./")
	return strings.TrimSuffix(cleaned, "/")
}

func matchesTarget(entryPath, target string) bool {
	return entryPath == target || strings.HasPrefix(entryPath, target+"/")
}

func safeOutputPath(outputDir, archiveFilename string) (string, error) {
	relSlash := filepath.FromSlash(archiveFilename)
	if !filepath.IsLocal(relSlash) {
		return "", fmt.Errorf("READER::invalid archive path: %s", archiveFilename)
	}

	cleanDst := filepath.Clean(outputDir)
	targetPath := filepath.Join(cleanDst, relSlash)
	rel, err := filepath.Rel(cleanDst, targetPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("READER::archive path escapes output directory: %s", archiveFilename)
	}

	return targetPath, nil
}

func filterSelectedIndices(targets []string, count int, nameAt func(int) string) ([]int, error) {
	if len(targets) == 0 {
		indices := make([]int, count)
		for i := range count {
			indices[i] = i
		}
		return indices, nil
	}

	matched := make([]bool, len(targets))
	var indices []int
	for idx := range count {
		entryPath := normalizeArchiveEntryPath(nameAt(idx))
		entryMatched := false
		for ti, target := range targets {
			if matchesTarget(entryPath, target) {
				matched[ti] = true
				entryMatched = true
			}
		}
		if entryMatched {
			indices = append(indices, idx)
		}
	}

	var missing []string
	for ti, ok := range matched {
		if !ok {
			missing = append(missing, targets[ti])
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("READER::target path(s) not found in archive: %s", strings.Join(missing, ", "))
	}

	return indices, nil
}

// ExtractBytes returns the total uncompressed bytes that will be processed
// when extracting the given targets (or the entire archive when targets is empty).
func (reader *ArchiveReader) ExtractBytes(targets []string) int64 {
	var normalized []string
	for _, t := range targets {
		if norm, err := normalizeTargetPath(t); err == nil {
			normalized = append(normalized, norm)
		}
	}

	switch reader.Version {
	case 1:
		selected, err := filterSelectedIndices(normalized, len(reader.Files), func(i int) string {
			return reader.Files[i].Filename
		})
		if err != nil {
			return 0
		}
		var total int64
		for _, idx := range selected {
			total += int64(reader.Files[idx].OriginalSize)
		}
		return total
	case 2:
		selected, err := filterSelectedIndices(normalized, len(reader.FilesV2), func(i int) string {
			return reader.FilesV2[i].Filename
		})
		if err != nil {
			return 0
		}
		seenChunks := make([]bool, len(reader.ChunksV2))
		var total int64
		for _, idx := range selected {
			for _, span := range reader.FilesV2[idx].Spans {
				if int(span.ChunkID) < len(reader.ChunksV2) && !seenChunks[span.ChunkID] {
					seenChunks[span.ChunkID] = true
					total += int64(reader.ChunksV2[span.ChunkID].OriginalSize)
				}
			}
		}
		return total
	default:
		return 0
	}
}

func (reader *ArchiveReader) ExtractAllConcurrent(
	outputDir string,
	numWorkers int) error {
	return reader.extractConcurrent(outputDir, nil, numWorkers)
}

// ExtractSelectedConcurrent extracts only the entries matching targets (exact
// files or directory subtrees) from a V1 or V2 archive.
func (reader *ArchiveReader) ExtractSelectedConcurrent(
	outputDir string,
	targets []string,
	numWorkers int) error {

	if len(targets) == 0 {
		return reader.ExtractAllConcurrent(outputDir, numWorkers)
	}

	normalized := make([]string, 0, len(targets))
	seen := make(map[string]struct{}, len(targets))
	for _, t := range targets {
		norm, err := normalizeTargetPath(t)
		if err != nil {
			return err
		}
		if _, ok := seen[norm]; !ok {
			seen[norm] = struct{}{}
			normalized = append(normalized, norm)
		}
	}

	return reader.extractConcurrent(outputDir, normalized, numWorkers)
}

func (reader *ArchiveReader) extractConcurrent(
	outputDir string,
	targets []string,
	numWorkers int) error {

	if reader.Status != Active {
		return fmt.Errorf("READER::invalid ArchiveWriter status %d", reader.Status)
	}

	if numWorkers <= 0 {
		return fmt.Errorf("READER::invalid numWorkers: %d", numWorkers)
	}

	if outputDir == "" {
		outputDir = "."
	}

	switch reader.Version {
	case 1:
		selected, err := filterSelectedIndices(targets, len(reader.Files), func(i int) string {
			return reader.Files[i].Filename
		})
		if err != nil {
			return err
		}

		jobs := make([]JobDecompress, 0, len(selected))
		for _, idx := range selected {
			entry := reader.Files[idx]
			if _, err := safeOutputPath(outputDir, entry.Filename); err != nil {
				return err
			}
			jobs = append(jobs, JobDecompress{Entry: entry, OutputDir: outputDir})
		}

		return StartDecompressionPool(jobs, reader, numWorkers)
	case 2:
		selected, err := filterSelectedIndices(targets, len(reader.FilesV2), func(i int) string {
			return reader.FilesV2[i].Filename
		})
		if err != nil {
			return err
		}

		createdDirs := make(map[string]bool)
		fileMap := make(map[uint32]*os.File)
		remainingMap := make(map[uint32]*atomic.Int32)

		success := false
		defer func() {
			if !success {
				reader.Status = Failed
				for _, file := range fileMap {
					_ = file.Close()
				}
			}
		}()

		// Create required directories and destination files for selected entries.
		for _, idx := range selected {
			entry := reader.FilesV2[idx]
			targetPath, err := safeOutputPath(outputDir, entry.Filename)
			if err != nil {
				return err
			}

			dirToCreate := targetPath
			if entry.Type == File {
				dirToCreate = filepath.Dir(targetPath)
			}

			if !createdDirs[dirToCreate] {
				if err := os.MkdirAll(dirToCreate, 0755); err != nil {
					return err
				}
				createdDirs[dirToCreate] = true
			}

			if entry.Type == File {
				dst, err := os.Create(targetPath)
				if err != nil {
					return err
				}
				if len(entry.Spans) == 0 {
					if err := dst.Close(); err != nil {
						return err
					}
					continue
				}
				fileMap[entry.FileID] = dst
				var rem atomic.Int32
				rem.Store(int32(len(entry.Spans)))
				remainingMap[entry.FileID] = &rem
			}
		}

		// Map only the chunks touched by selected entries.
		targetsByChunk := make([][]SpanWriteTarget, len(reader.ChunksV2))
		for _, idx := range selected {
			entry := reader.FilesV2[idx]
			if entry.Type != File || len(entry.Spans) == 0 {
				continue
			}
			dstFile := fileMap[entry.FileID]
			rem := remainingMap[entry.FileID]
			var dstOffset int64

			for _, span := range entry.Spans {
				if int(span.ChunkID) >= len(reader.ChunksV2) {
					return fmt.Errorf("READER::invalid chunk ID %d for %s", span.ChunkID, entry.Filename)
				}
				targetsByChunk[span.ChunkID] = append(targetsByChunk[span.ChunkID], SpanWriteTarget{
					DstFile:       dstFile,
					DstOffset:     dstOffset,
					OffsetInChunk: span.OffsetInChunk,
					Length:        span.Length,
					Remaining:     rem,
				})

				dstOffset += int64(span.Length)
			}
		}

		jobs := make([]JobDecompressChunk, 0, len(reader.ChunksV2))
		for i, chunk := range reader.ChunksV2 {
			if len(targetsByChunk[i]) == 0 {
				continue
			}
			jobs = append(jobs, JobDecompressChunk{
				Chunk:   chunk,
				Targets: targetsByChunk[i],
			})
		}

		if err := StartChunkDecompressionPool(jobs, reader, numWorkers, reader.OutputFile); err != nil {
			return err
		}

		success = true

	default:
		return fmt.Errorf("READER::invalid reader version: %d", reader.Version)
	}

	return nil
}

func (reader *ArchiveReader) extractCompressed(
	entry FileEntry,
	dst *os.File) (err error) {

	sectionReader := io.NewSectionReader(reader.OutputFile, int64(entry.DataOffset), int64(entry.CompressedSize))
	flateReader := flate.NewReader(sectionReader)

	defer flateReader.Close()

	hasher := crc32.NewIEEE()

	multiWriter := io.MultiWriter(hasher, dst)
	n, err := io.Copy(multiWriter, flateReader)
	if err != nil || n != int64(entry.OriginalSize) {
		if err != nil {
			return
		}

		err = fmt.Errorf("READER::wrote %d bytes instead of %d", n, entry.OriginalSize)
		return
	}

	checksum := hasher.Sum32()
	if checksum != entry.Checksum {
		err = fmt.Errorf("READER::checksum invalid. Calculated: %d, Actual: %d", checksum, entry.Checksum)
		return
	}

	return nil
}

func (reader *ArchiveReader) Close() error {

	err := reader.OutputFile.Close()
	if err != nil {
		return fmt.Errorf("READER::%s", err)
	}
	reader.Status = Closed

	return nil
}
