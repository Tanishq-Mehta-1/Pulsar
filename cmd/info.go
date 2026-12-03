package main

import (
	"fmt"
	"os"
	"slices"
	"strings"

	archive "pulsar/internal"
)

type ArchiveInfo struct {
	Path               string
	Version            uint16
	ArchiveSize        int64
	OriginalSize       uint64
	CompressedSize     uint64
	FileCount          int
	DirectoryCount     int
	ChunkCount         int
	Codecs             []string
	CompressionMethods []string
}

func getArchiveInfo(path string) (info ArchiveInfo, err error) {
	reader := archive.ArchiveReader{}

	if err := reader.OpenArchive(path); err != nil {
		return info, fmt.Errorf("INFO::%w", err)
	}
	defer reader.Close()

	stat, err := os.Stat(path)
	if err != nil {
		return info, fmt.Errorf("INFO::%w", err)
	}

	info.Path = path
	info.Version = reader.Version
	info.ArchiveSize = stat.Size()

	methods := make(map[archive.CompressionMethod]bool)
	codecs := make(map[uint8]bool)

	switch reader.Version {
	case 1:
		for _, entry := range reader.Files {
			switch entry.Type {
			case archive.File:
				info.FileCount++
				info.OriginalSize += entry.OriginalSize
				info.CompressedSize += entry.CompressedSize
				methods[entry.CompressionMethod] = true
				codecs[entry.Codec] = true

			case archive.Directory:
				info.DirectoryCount++
			}
		}

	case 2:
		for _, entry := range reader.FilesV2 {
			switch entry.Type {
			case archive.File:
				info.FileCount++
				info.OriginalSize += entry.OriginalSize

			case archive.Directory:
				info.DirectoryCount++
			}
		}

		info.ChunkCount = len(reader.ChunksV2)
		for _, chunk := range reader.ChunksV2 {
			info.CompressedSize += chunk.CompressedSize
			methods[chunk.CompressionMethod] = true
			codecs[chunk.Codec] = true
		}

	default:
		return info, fmt.Errorf("INFO::unsupported archive version: %d", reader.Version)
	}

	for codec := range codecs {
		info.Codecs = append(info.Codecs, formatCodec(codec))
	}
	slices.Sort(info.Codecs)

	for method := range methods {
		info.CompressionMethods = append(
			info.CompressionMethods,
			formatMethod(method),
		)
	}
	slices.Sort(info.CompressionMethods)

	return info, nil
}

func formatCodec(codec uint8) string {
	switch codec {
	case archive.CodecStored:
		return "stored"
	case archive.CodecDeflate:
		return "deflate"
	case archive.CodecZstd:
		return "zstd"
	default:
		return fmt.Sprintf("unknown(%d)", codec)
	}
}

func formatMethod(method archive.CompressionMethod) string {
	switch method {
	case archive.Default:
		return "balanced"
	case archive.BestSpeed:
		return "fast"
	case archive.BestCompression:
		return "max"
	case archive.None:
		return "none"
	case archive.HuffmanOnly:
		return "huffman"
	default:
		return fmt.Sprint(method)
	}
}

func printArchiveInfo(info ArchiveInfo) {
	fmt.Println(styleBold(os.Stdout, "Pulsar Archive Information"))
	fmt.Println(styleDim(os.Stdout, strings.Repeat("─", 38)))

	fmt.Printf("%-20s %s\n", "Archive:", info.Path)
	fmt.Printf("%-20s v%d\n", "Format Version:", info.Version)
	fmt.Printf("%-20s %s\n", "Archive Size:", formatSize(uint64(info.ArchiveSize)))
	fmt.Printf("%-20s %s\n", "Original Size:", formatSize(info.OriginalSize))
	fmt.Printf("%-20s %s\n", "Compressed Size:", formatSize(info.CompressedSize))

	if info.OriginalSize > 0 {
		ratio := float64(info.CompressedSize) / float64(info.OriginalSize) * 100
		fmt.Printf("%-20s %.2f%% (%.2f%% saved)\n", "Compression Ratio:", ratio, 100-ratio)
	}

	fmt.Println("\n" + styleBold(os.Stdout, "Contents"))
	fmt.Println(styleDim(os.Stdout, strings.Repeat("─", 38)))

	fmt.Printf("%-20s %d\n", "Files:", info.FileCount)
	fmt.Printf("%-20s %d\n", "Directories:", info.DirectoryCount)
	fmt.Printf("%-20s %d\n", "Total Entries:", info.FileCount+info.DirectoryCount)
	if info.Version == 2 {
		fmt.Printf("%-20s %d\n", "Chunks:", info.ChunkCount)
	}

	fmt.Println("\n" + styleBold(os.Stdout, "Compression"))
	fmt.Println(styleDim(os.Stdout, strings.Repeat("─", 38)))

	fmt.Printf("%-20s %s\n", "Codecs:", strings.Join(info.Codecs, ", "))
	fmt.Printf("%-20s %s\n", "Presets:", strings.Join(info.CompressionMethods, ", "))
	fmt.Printf("%-20s %s\n", "Integrity:", "CRC32 (IEEE)")
}

func formatSize(size uint64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}

	div, exp := uint64(unit), 0
	for n := size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}

	return fmt.Sprintf("%.2f %ciB",
		float64(size)/float64(div),
		"KMGTPE"[exp],
	)
}
