package archive

type ChunkJob struct {
	ChunkID  uint32
	Filename string
	Data     []byte
	Codec    uint8
	Method   CompressionMethod
}

type ChunkResult struct {
	ChunkID           uint32
	OriginalSize      uint64
	CompressedSize    uint64
	CompressionMethod CompressionMethod
	Codec             uint8
	Checksum          uint32
	Data              []byte
}
