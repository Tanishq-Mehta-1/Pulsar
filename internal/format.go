package archive

import (
	"encoding/binary"
	"errors"
	"fmt"
)

type CompressionMethod int8
type EntryType uint8

const (
	File EntryType = iota
	Directory
)

const (
	Default         CompressionMethod = -1
	None            CompressionMethod = 0
	BestSpeed       CompressionMethod = 1
	BestCompression CompressionMethod = 9
	HuffmanOnly     CompressionMethod = -2
)

const FileEntryLength int = 32

// FileEntryLength + variable bytes
type FileEntry struct {
	FilenameLength    uint8             //1 bytes
	Filename          string            //variable
	DataOffset        uint64            //8 bytes
	OriginalSize      uint64            //8 bytes
	CompressedSize    uint64            //8 bytes
	CompressionMethod CompressionMethod //1 bytes
	Checksum          uint32            //4 bytes
	Type              EntryType         //1 byte
	Codec             uint8             //1 byte
}

func SerializeFileEntry(entry *FileEntry) ([]byte, error) {

	if entry == nil {
		return nil, errors.New("FILE_ENTRY::empty FileEntry")
	}

	filenameLen := len(entry.Filename)
	if filenameLen > 255 {
		return nil, errors.New("FILE_ENTRY::filename too long")
	}

	//prechecks
	if len(entry.Filename) != int(entry.FilenameLength) {
		return nil, errors.New("FILE_ENTRY::filename length does not match")
	}

	buffer := make([]byte, FileEntryLength+filenameLen)

	copy(buffer[0:1], []byte{(byte(entry.FilenameLength))})
	copy(buffer[1:1+filenameLen], entry.Filename)
	binary.BigEndian.PutUint64(buffer[1+filenameLen:9+filenameLen], entry.DataOffset)
	binary.BigEndian.PutUint64(buffer[9+filenameLen:17+filenameLen], entry.OriginalSize)
	binary.BigEndian.PutUint64(buffer[17+filenameLen:25+filenameLen], entry.CompressedSize)
	copy(buffer[25+filenameLen:26+filenameLen], []byte{(byte(entry.CompressionMethod))})
	binary.BigEndian.PutUint32(buffer[26+filenameLen:30+filenameLen], entry.Checksum)
	copy(buffer[30+filenameLen:31+filenameLen], []byte{(byte(entry.Type))})
	copy(buffer[31+filenameLen:32+filenameLen], []byte{(byte(entry.Codec))})

	return buffer, nil
}

func DeserializeFileEntry(data []byte) (*FileEntry, int, error) {

	if len(data) < FileEntryLength {
		return nil, 0, errors.New("FILE_ENTRY::invalid size: file entry too small")
	}

	filenameLen := int(data[0])

	if len(data) < FileEntryLength+filenameLen {
		return nil, 0, errors.New("FILE_ENTRY::invalid size: file entry too small")
	}

	//validate size
	if len(data) < int(filenameLen)+FileEntryLength {
		return nil, 0, errors.New("FILE_ENTRY::invalid size: file entry doesn't match size")
	}

	filename := string(data[1 : 1+filenameLen])
	dataOffset := binary.BigEndian.Uint64(data[1+filenameLen : 9+filenameLen])
	originalSize := binary.BigEndian.Uint64(data[9+filenameLen : 17+filenameLen])
	compressedSize := binary.BigEndian.Uint64(data[17+filenameLen : 25+filenameLen])
	compressionMethod := CompressionMethod(data[25+filenameLen : 26+filenameLen][0])
	checksum := binary.BigEndian.Uint32(data[26+filenameLen : 30+filenameLen])
	entryType := EntryType(data[30+filenameLen : FileEntryLength+int(filenameLen)][0])
	codec := uint8(data[31+filenameLen : FileEntryLength+int(filenameLen)][0])

	//validate compressionMethod
	switch compressionMethod {
	case None, Default, HuffmanOnly, BestSpeed, BestCompression:
	default:
		return nil, 0, fmt.Errorf("FILE_ENTRY::invalid compression method: %d", compressionMethod)
	}

	switch codec {
	case CodecDeflate, CodecStored, CodecZstd:
	default:
		return nil, 0, fmt.Errorf("FILE_ENTRY::invalid codec: %d", codec)
	}

	//validate type
	switch entryType {
	case Directory, File:
	default:
		return nil, 0, errors.New("FILE_ENTRY::invalid entry type")
	}

	return &FileEntry{
		FilenameLength:    byte(filenameLen),
		Filename:          filename,
		DataOffset:        dataOffset,
		OriginalSize:      originalSize,
		CompressedSize:    compressedSize,
		CompressionMethod: compressionMethod,
		Checksum:          checksum,
		Type:              entryType,
		Codec:             codec,
	}, FileEntryLength + int(filenameLen), nil
}
