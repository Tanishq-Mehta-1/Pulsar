package archive

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
)

type readTask struct {
	fileID      uint32
	path        string
	archivePath string
	method      CompressionMethod
}

type readResult struct {
	fileID      uint32
	archivePath string
	method      CompressionMethod
	fileSize    int64
	smallData   []byte
	largeChunks [][]byte
	err         error
}

type ArchiveWriterV2 struct {
	OutputFile *os.File
	Files      []FileEntryChunk
	Chunks     []ChunkEntry
	ChunkSize  uint32
	NextFileID uint32
	Status     ObjStatus
	Progress   *atomic.Int64
}

const MAXUINT32 uint32 = 4294967295
const MAXCHUNKSIZE uint32 = 64000 * KB

func (writer *ArchiveWriterV2) CreateArchive(
	fileName string,
	outputDir string,
	chunkSize uint32) error {

	if writer.Status != Created {
		return fmt.Errorf("WRITERV2::invalid ArchiveWriterV2 status %d", writer.Status)
	}

	if !checkFilename(fileName) {
		return errors.New("WRITERV2::invalid filename")
	}

	if fileName == "" {
		fileName = "output"
	}

	if chunkSize > MAXCHUNKSIZE {
		return fmt.Errorf("WRITERV2::chunk size of %d not in the valid range: [0, %d]", chunkSize, MAXCHUNKSIZE)
	}

	writer.ChunkSize = chunkSize

	fileName += extension

	if outputDir != "" {
		if err := os.MkdirAll(outputDir, 0755); err != nil {
			return err
		}

		fileName = filepath.Join(outputDir, fileName)
	}

	ok := false

	file, err := os.Create(fileName)
	if err != nil {
		return err
	}

	defer func() {
		if !ok {
			file.Close()
			writer.OutputFile = nil
		}
	}()

	// assign output file to ArchiveWriterV2
	writer.OutputFile = file

	archiveHeader := Header{
		Signature: fzHeaderSignature,
		Version:   2,
		Flags:     0,
		Reserved:  0,
	}

	// write header to file
	byte_stream := SerializeHeader(&archiveHeader)

	n, err := file.Write(byte_stream[:])
	if err != nil || n != len(byte_stream) {

		writer.Status = Failed

		if err != nil {
			return err
		}
		return fmt.Errorf("WRITERV2::wrote %d bytes instead of %d. Error: %s", n, len(byte_stream), err)
	}

	writer.Status = Active
	ok = true

	return nil
}

func (writer *ArchiveWriterV2) AddFilesConcurrent(
	files []FileStruct,
	numWorkers int,
	codec uint8) error {

	if writer.Status != Active {
		return fmt.Errorf("WRITERV2::invalid ArchiveWriterV2 status %d", writer.Status)
	}

	if numWorkers <= 0 {
		return fmt.Errorf("WRITERV2::worker count must be positive")
	}

	if len(files) <= 0 {
		return nil
	}

	var wg sync.WaitGroup
	errors := make(chan error, len(files))

	res, fileEntries := StartChunkCompressionPool(files, numWorkers, writer, codec, errors)

	wg.Add(1)
	go WriteArchiveV2(writer, res, &wg, errors)

	var wg_err sync.WaitGroup
	var firstErr error
	wg_err.Add(1)

	go func() {
		for err := range errors {
			if err != nil && firstErr == nil {
				fmt.Println(err)
				firstErr = err
			}
		}

		wg_err.Done()
	}()

	wg.Wait()
	close(errors)
	wg_err.Wait()

	if firstErr != nil {
		writer.Status = Failed
		return firstErr
	}

	for _, file := range <-fileEntries {
		writer.Files = append(writer.Files, file)
	}

	return nil
}

func (writer *ArchiveWriterV2) AddDirectory(
	dirPath string,
	numWorkers int,
	codec uint8,
	mode CompressionMethod) error {

	if !dirExists(dirPath) {
		return fmt.Errorf("WRITERV2::error opening the directory")
	}

	if numWorkers <= 0 {
		return fmt.Errorf("WRITERV2::numWorkers must be positive")
	}

	var files []FileStruct
	var directories []FileEntryChunk

	if err := filepath.WalkDir(dirPath, func(path string, d fs.DirEntry, err error) error {

		if err != nil {
			return fmt.Errorf("WRITERV2::error accessing path %q: %w", path, err)
		}

		relPath, err := filepath.Rel(dirPath, path)
		if err != nil {

			return err
		}

		root := filepath.Base(filepath.Clean(dirPath))
		relPath = filepath.ToSlash(filepath.Join(root, relPath))

		if d.IsDir() {

			directories = append(directories, FileEntryChunk{
				Filename:       relPath + "/",
				FilenameLength: uint8(len(relPath + "/")),
				Type:           Directory})
			return nil
		}

		files = append(files, FileStruct{
			Path:        path,
			ArchivePath: relPath,
			Method:      mode})

		return nil

	}); err != nil {
		return err
	}

	if err := writer.AddFilesConcurrent(files, numWorkers, codec); err != nil {
		return err
	}

	writer.Files = append(writer.Files, directories...)
	return nil
}

func (writer *ArchiveWriterV2) generateChunks(
	files []FileStruct,
	jobs chan<- ChunkJob,
	metadata chan<- []FileEntryChunk,
	errors chan<- error,
	codec uint8,
	wg *sync.WaitGroup,
	numWorkers int,
) {
	defer wg.Done()

	var res []FileEntryChunk
	var nextChunkID uint32

	var stagingBuf []byte
	var stagingUsed int
	var stagingChunkID uint32
	var stagingCodec uint8
	var stagingMethod CompressionMethod

	flushStaging := func() {
		if stagingUsed == 0 {
			return
		}
		jobs <- ChunkJob{
			ChunkID: stagingChunkID,
			Data:    stagingBuf[:stagingUsed],
			Codec:   stagingCodec,
			Method:  stagingMethod,
		}
		stagingBuf = nil
		stagingUsed = 0
	}

	chunkSize := writer.ChunkSize
	if chunkSize == 0 {
		var totalSize int64
		for _, f := range files {
			if info, err := os.Stat(f.Path); err == nil {
				totalSize += info.Size()
			}
		}

		var err error
		err, chunkSize = calculateChunkSize(totalSize, numWorkers)
		if err != nil {
			errors <- fmt.Errorf("WRITERV2::%v", err)
			close(jobs)
			metadata <- nil
			return
		}
	}

	readerCount := min(numWorkers, 8)
	if readerCount < 1 {
		readerCount = 1
	}

	tasks := make(chan readTask, readerCount*4)
	results := make(chan readResult, readerCount*4)

	var readerWG sync.WaitGroup
	for range readerCount {
		readerWG.Add(1)
		go func() {
			defer readerWG.Done()
			for task := range tasks {
				f, err := os.Open(task.path)
				if err != nil {
					results <- readResult{fileID: task.fileID, err: err}
					continue
				}

				info, err := f.Stat()
				if err != nil {
					f.Close()
					results <- readResult{fileID: task.fileID, err: err}
					continue
				}
				fileSize := info.Size()

				if fileSize == 0 {
					_ = f.Close()
					results <- readResult{
						fileID:      task.fileID,
						archivePath: task.archivePath,
						method:      task.method,
						fileSize:    0,
					}
					continue
				}

				// Small file (< chunkSize/2): read into pooled buffer for staging
				if fileSize < int64(chunkSize)/2 {
					fSize := int(fileSize)
					buf := getChunkBuffer(fSize)
					if _, err := io.ReadFull(f, buf[:fSize]); err != nil {
						putChunkBuffer(buf)
						f.Close()
						results <- readResult{fileID: task.fileID, err: err}
						continue
					}
					if err := f.Close(); err != nil {
						putChunkBuffer(buf)
						results <- readResult{fileID: task.fileID, err: err}
						continue
					}
					results <- readResult{
						fileID:      task.fileID,
						archivePath: task.archivePath,
						method:      task.method,
						fileSize:    fileSize,
						smallData:   buf[:fSize],
					}
					continue
				}

				// Large file (>= chunkSize/2): read directly into chunkSize buffers
				numParts := int((fileSize + int64(chunkSize) - 1) / int64(chunkSize))
				parts := make([][]byte, 0, numParts)
				var readErr error
				for offset := int64(0); offset < fileSize; offset += int64(chunkSize) {
					bufSize := int(min(int64(chunkSize), fileSize-offset))
					buffer := getChunkBuffer(bufSize)

					n, err := f.ReadAt(buffer, offset)
					if err != nil || n != bufSize {
						putChunkBuffer(buffer)
						if err != nil {
							readErr = err
						} else {
							readErr = fmt.Errorf("WRITERV2::wrote %d bytes to chunk instead of %d", n, bufSize)
						}
						break
					}
					parts = append(parts, buffer)
				}
				closeErr := f.Close()

				if readErr != nil || closeErr != nil {
					for _, p := range parts {
						putChunkBuffer(p)
					}
					if readErr != nil {
						results <- readResult{fileID: task.fileID, err: readErr}
					} else {
						results <- readResult{fileID: task.fileID, err: closeErr}
					}
					continue
				}

				results <- readResult{
					fileID:      task.fileID,
					archivePath: task.archivePath,
					method:      task.method,
					fileSize:    fileSize,
					largeChunks: parts,
				}
			}
		}()
	}

	// Dispatch validated file read tasks concurrently
	go func() {
		defer close(tasks)
		for _, file := range files {
			writer.NextFileID++
			fileID := writer.NextFileID

			if file.Path == "" {
				errors <- fmt.Errorf("WRITERV2::empty file path for fileID %d", fileID)
				continue
			}

			archivePath := file.ArchivePath
			if archivePath == "" {
				archivePath = filepath.Base(file.Path)
			}
			archivePath = filepath.ToSlash(archivePath)

			if len(archivePath) > 255 {
				errors <- fmt.Errorf("WRITERV2::archive filename too long")
				continue
			}

			switch file.Method {
			case None, BestCompression, BestSpeed, Default, HuffmanOnly:
			default:
				errors <- fmt.Errorf("WRITERV2::incorrect compression method: %d", file.Method)
				continue
			}

			tasks <- readTask{
				fileID:      fileID,
				path:        file.Path,
				archivePath: archivePath,
				method:      file.Method,
			}
		}
	}()

	go func() {
		readerWG.Wait()
		close(results)
	}()

	// Pack completed reads into shared staging chunks or emit dedicated large chunks
	for item := range results {
		if item.err != nil {
			errors <- item.err
			continue
		}

		if item.fileSize == 0 {
			res = append(res, FileEntryChunk{
				FilenameLength: uint8(len(item.archivePath)),
				Filename:       item.archivePath,
				FileID:         item.fileID,
				OriginalSize:   0,
				Type:           File,
			})
			continue
		}

		effectiveCodec := codec
		if item.method == None {
			effectiveCodec = CodecStored
		}

		var spans []FileChunkSpan

		if item.smallData != nil {
			fSize := len(item.smallData)

			if stagingUsed > 0 && (stagingUsed+fSize > int(chunkSize) || stagingCodec != effectiveCodec || stagingMethod != item.method) {
				flushStaging()
			}

			if stagingBuf == nil {
				stagingBuf = getChunkBuffer(int(chunkSize))
				stagingUsed = 0
				stagingChunkID = nextChunkID
				stagingCodec = effectiveCodec
				stagingMethod = item.method
				nextChunkID++
			}

			copy(stagingBuf[stagingUsed:stagingUsed+fSize], item.smallData)
			putChunkBuffer(item.smallData)

			spans = append(spans, FileChunkSpan{
				ChunkID:       stagingChunkID,
				OffsetInChunk: uint32(stagingUsed),
				Length:        uint32(fSize),
			})
			stagingUsed += fSize
		} else {
			for _, buffer := range item.largeChunks {
				chunkID := nextChunkID
				nextChunkID++

				spans = append(spans, FileChunkSpan{
					ChunkID:       chunkID,
					OffsetInChunk: 0,
					Length:        uint32(len(buffer)),
				})

				jobs <- ChunkJob{
					ChunkID:  chunkID,
					Filename: item.archivePath,
					Data:     buffer,
					Codec:    effectiveCodec,
					Method:   item.method,
				}
			}
		}

		res = append(res, FileEntryChunk{
			FilenameLength: uint8(len(item.archivePath)),
			Filename:       item.archivePath,
			FileID:         item.fileID,
			OriginalSize:   uint64(item.fileSize),
			Type:           File,
			SpanCount:      uint32(len(spans)),
			Spans:          spans,
		})
	}

	flushStaging()
	close(jobs)
	metadata <- res
}

func (writer *ArchiveWriterV2) Close() error {

	if writer.Status != Active {
		return fmt.Errorf("WRITERV2::invalid ArchiveWriterV2 status %d", writer.Status)
	}

	if len(writer.Files) > int(MAXUINT32) {
		return fmt.Errorf("WRITERV2::file count %d exceeds limit", len(writer.Files))
	}

	if len(writer.Chunks) > int(MAXUINT32) {
		return fmt.Errorf("WRITERV2::file count %d exceeds limit", len(writer.Chunks))
	}

	outputInfo, err := writer.OutputFile.Stat()
	if err != nil {
		return fmt.Errorf("WRITERV2::error reading output file stats: %v", err)
	}

	directoryOffset := uint64(outputInfo.Size())

	entryCount := uint32(len(writer.Files))
	chunkCount := uint32(len(writer.Chunks))

	success := false
	defer func() {
		if !success {
			writer.Status = Failed
		}
	}()

	//write the FileEntryChunks to file
	for _, fileEntry := range writer.Files {

		buffer, err := SerializeFileEntryChunk(&fileEntry)
		if err != nil {
			return err
		}

		n, err := writer.OutputFile.Write(buffer)
		if err != nil || n != len(buffer) {
			return fmt.Errorf("WRITERV2::wrote %d bytes instead of %d bytes. Error: %s", n, len(buffer), err)
		}
	}

	slices.SortFunc(writer.Chunks, func(a, b ChunkEntry) int {
		return cmp.Compare(a.ChunkID, b.ChunkID)
	})

	//write the ChunkEntries to file
	for _, chunkEntry := range writer.Chunks {

		buffer, err := SerializeChunkEntry(&chunkEntry)
		if err != nil {
			return err
		}

		n, err := writer.OutputFile.Write(buffer)
		if err != nil || n != len(buffer) {
			return fmt.Errorf("WRITERV2::wrote %d bytes instead of %d bytes. Error: %s", n, len(buffer), err)
		}
	}

	outputInfo, err = writer.OutputFile.Stat()
	if err != nil {
		return fmt.Errorf("WRITERV2::error reading output file stats: %v", err)
	}

	directorySize := uint64(outputInfo.Size()) - directoryOffset

	//write the Footer to file
	archiveFooter := FooterV2{
		Signature:       fzFooterSignature,
		DirectoryOffset: directoryOffset,
		DirectorySize:   directorySize,
		EntryCount:      entryCount,
		ChunkCount:      chunkCount,
	}

	buffer := SerializeFooterV2(&archiveFooter)

	outputInfo, err = writer.OutputFile.Stat()
	if err != nil {
		return fmt.Errorf("WRITERV2::error reading output file stats: %v", err)
	}

	//validate footer
	if directoryOffset+directorySize != uint64(outputInfo.Size()) {
		return errors.New("WRITERV2::invalid directory offset or size")
	}

	n, err := writer.OutputFile.Write(buffer[:])
	if err != nil || n != len(buffer) {
		return fmt.Errorf("WRITERV2::wrote %d bytes instead of %d. Error: %s", n, len(buffer), err)
	}

	if err := writer.OutputFile.Close(); err != nil {
		return err
	}

	writer.Status = Closed
	success = true

	return nil
}
