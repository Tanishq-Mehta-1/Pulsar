package archive

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const FileChunkSpanLength int = 12
const ChunkEntryLength int = 34
const FileEntryChunkLength int = 18

type FileChunkSpan struct {
	ChunkID       uint32
	OffsetInChunk uint32
	Length        uint32
}

type ChunkEntry struct {
	ChunkID           uint32            //4 bytes
	DataOffset        uint64            //8 bytes
	OriginalSize      uint64            //8 bytes
	CompressedSize    uint64            //8 bytes
	CompressionMethod CompressionMethod //1 byte
	Codec             uint8             //1 byte
	Checksum          uint32            //4 bytes
}

type FileEntryChunk struct {
	FilenameLength uint8           //1 byte
	Filename       string          //variable
	FileID         uint32          //4 bytes
	OriginalSize   uint64          //8 bytes
	Type           EntryType       //1 byte
	SpanCount      uint32          //4 bytes
	Spans          []FileChunkSpan //variable
}

func (fc *FileChunkSpan) toBytes() []byte {

	buffer := make([]byte, 12)
	binary.BigEndian.PutUint32(buffer[0:4], fc.ChunkID)
	binary.BigEndian.PutUint32(buffer[4:8], fc.OffsetInChunk)
	binary.BigEndian.PutUint32(buffer[8:12], fc.Length)

	return buffer
}

func fromBytes(data []byte) *FileChunkSpan {
	chunkId := binary.BigEndian.Uint32(data[0:4])
	offset := binary.BigEndian.Uint32(data[4:8])
	length := binary.BigEndian.Uint32(data[8:12])

	return &FileChunkSpan{
		ChunkID:       chunkId,
		OffsetInChunk: offset,
		Length:        length,
	}
}

func SerializeFileEntryChunk(entry *FileEntryChunk) ([]byte, error) {

	if entry == nil {
		return nil, errors.New("CHUNK::empty FileEntryChunk")
	}

	//validate fileName
	filenameLen := len(entry.Filename)
	// fmt.Printf("CHUNK details: length %d (type=%d, fileID=%d, name=%q)\n", filenameLen, entry.Type, entry.FileID, entry.Filename)
	if filenameLen == 0 || filenameLen > 255 {
		return nil, fmt.Errorf("CHUNK::invalid filename length %d (type=%d, fileID=%d, name=%q)", filenameLen, entry.Type, entry.FileID, entry.Filename)
	}
	if len(entry.Filename) != int(entry.FilenameLength) {
		return nil, errors.New("CHUNK::filename length does not match")
	}

	//validate fileType
	switch entry.Type {
	case File, Directory:
	default:
		return nil, fmt.Errorf("CHUNK::invalid fileEntry type")
	}

	spanCount := uint32(len(entry.Spans))

	spanBytes := len(entry.Spans) * FileChunkSpanLength

	buffer := make([]byte, FileEntryChunkLength+filenameLen+spanBytes)

	copy(buffer[0:1], []byte{(byte(entry.FilenameLength))})
	copy(buffer[1:1+filenameLen], entry.Filename)
	binary.BigEndian.PutUint32(buffer[1+filenameLen:5+filenameLen], entry.FileID)
	binary.BigEndian.PutUint64(buffer[5+filenameLen:13+filenameLen], entry.OriginalSize)
	copy(buffer[13+filenameLen:14+filenameLen], []byte{(byte(entry.Type))})
	binary.BigEndian.PutUint32(buffer[14+filenameLen:18+filenameLen], spanCount)

	for i, fcSpan := range entry.Spans {
		copy(buffer[18+filenameLen+FileChunkSpanLength*i:18+filenameLen+FileChunkSpanLength*(i+1)], fcSpan.toBytes())
	}

	return buffer, nil
}

func DeserializeFileEntryChunk(data []byte) (*FileEntryChunk, int, error) {

	if len(data) < FileEntryChunkLength {
		return nil, 0, errors.New("CHUNK::file entry too small")
	}

	filenameLen := int(data[0])

	if len(data) < FileEntryChunkLength+filenameLen {
		return nil, 0, errors.New("CHUNK::file entry too small")
	}

	filename := string(data[1 : 1+filenameLen])
	fileID := binary.BigEndian.Uint32(data[1+filenameLen : 5+filenameLen])
	originalSize := binary.BigEndian.Uint64(data[5+filenameLen : 13+filenameLen])
	fileType := EntryType(data[13+filenameLen : 14+filenameLen][0])
	spanCount := binary.BigEndian.Uint32(data[14+filenameLen : 18+filenameLen])

	totalBytes := FileEntryChunkLength + filenameLen + int(spanCount)*FileChunkSpanLength
	if len(data) < totalBytes {
		return nil, 0, fmt.Errorf("CHUNK::size :%d, doesn't match the needed: %d", len(data), totalBytes)
	}

	var spans []FileChunkSpan

	for i := 18 + filenameLen; i < totalBytes; i += FileChunkSpanLength {
		spans = append(spans, *fromBytes(data[i : i+FileChunkSpanLength]))
	}

	switch fileType {
	case Directory, File:
	default:
		return nil, 0, fmt.Errorf("CHUNK::invalid fileEntry type")
	}

	return &FileEntryChunk{
		FilenameLength: byte(filenameLen),
		Filename:       filename,
		FileID:         fileID,
		OriginalSize:   originalSize,
		SpanCount:      spanCount,
		Spans:          spans,
		Type:           fileType,
	}, totalBytes, nil
}

func SerializeChunkEntry(entry *ChunkEntry) ([]byte, error) {

	if entry == nil {
		return nil, errors.New("CHUNK::empty ChunkEntry")
	}

	buffer := make([]byte, ChunkEntryLength)

	binary.BigEndian.PutUint32(buffer[0:4], entry.ChunkID)
	binary.BigEndian.PutUint64(buffer[4:12], entry.DataOffset)
	binary.BigEndian.PutUint64(buffer[12:20], entry.OriginalSize)
	binary.BigEndian.PutUint64(buffer[20:28], entry.CompressedSize)
	copy(buffer[28:29], []byte{(byte(entry.CompressionMethod))})
	copy(buffer[29:30], []byte{(byte(entry.Codec))})
	binary.BigEndian.PutUint32(buffer[30:34], entry.Checksum)

	return buffer, nil
}

func DeserializeChunkEntry(data []byte) (*ChunkEntry, int, error) {
	if len(data) < ChunkEntryLength {
		return nil, 0, fmt.Errorf("CHUNK::mismatching size. Given data: %d, ChunkEntry: %d", len(data), ChunkEntryLength)
	}

	chunkID := binary.BigEndian.Uint32(data[0:4])
	dataOffset := binary.BigEndian.Uint64(data[4:12])
	originalSize := binary.BigEndian.Uint64(data[12:20])
	compressedSize := binary.BigEndian.Uint64(data[20:28])
	compressionMethod := CompressionMethod(data[28:29][0])
	codec := uint8(data[29:30][0])
	checksum := binary.BigEndian.Uint32(data[30:ChunkEntryLength])

	//validate compressionMethod
	switch compressionMethod {
	case None, Default, HuffmanOnly, BestSpeed, BestCompression:
	default:
		return nil, 0, errors.New("CHUNK::invalid compression method")
	}

	//get codec
	if codec > 2 {
		return nil, 0, fmt.Errorf("CHUNK::invalid codec: %d", codec)
	}

	return &ChunkEntry{
		ChunkID:           chunkID,
		DataOffset:        dataOffset,
		OriginalSize:      originalSize,
		CompressedSize:    compressedSize,
		CompressionMethod: compressionMethod,
		Codec:             codec,
		Checksum:          checksum,
	}, ChunkEntryLength, nil
}
