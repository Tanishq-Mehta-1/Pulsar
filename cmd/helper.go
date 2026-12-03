package main

import (
	"fmt"
	"slices"
)

var commandDocs = map[string]string{
	"create": `
Usage:
  plsr create <archive> <input...> [-o <directory>] [--workers N] [-v <1|2>] [--chunk-size <KB>] [--codec <zstd|deflate|stored>] [--preset <fast|balanced|max>]

Description:
  Create a new lossless archive from files and directories.
  Supports multiple input files and directories, preserving directory structure.
  Format v2 packs small files into shared chunks while splitting large files across chunks for parallel compression and random access.

Options:
  -o            Directory in which to create the archive (default: current directory)
  -v            Archive format version: 1 (file-level) or 2 (multi-file chunked) (default: 2)
  --workers     Number of compression workers (default: 0, auto-tuned per codec)
  --chunk-size  Target chunk size in KB for v2 archives (default: 4096; 0 for dynamic sizing)
  --codec       Compression codec: zstd, deflate, or stored (default: zstd)
  --preset      Compression level preset for zstd and deflate: fast, balanced, or max (default: balanced)

Examples:
  plsr create backup.plsr ./project
  plsr create backup.plsr ./project -v 2 --codec zstd --chunk-size 8192 --workers 12
  plsr create backup.plsr ./project -v 2 --codec deflate --chunk-size 4096 --workers 6
  plsr create backup.plsr ./project -v 1 --codec zstd --preset fast
  plsr create backup.plsr file1.txt file2.txt -o ./archives --preset max
`,

	"extract": `
Usage:
  plsr extract <archive> [paths...] [-o <directory>] [--workers N]

Description:
  Extract all or selected files and directories from an archive (auto-detects v1/v2 format and per-chunk/entry codecs).
  When [paths...] are provided, only matching files and directory subtrees are extracted (v2 only decompresses touched chunks).
  Preserves nested directory structures and empty directories.

Options:
  -o          Extraction destination (default: current directory)
  --workers   Number of decompression workers (default: 0, auto-assigned based on CPU cores)

Examples:
  plsr extract backup.plsr
  plsr extract backup.plsr -o ./output
  plsr extract backup.plsr src/main.go docs/ -o ./output --workers 8
`,

	"list": `
Usage:
  plsr list <archive>

Description:
  Display the contents of an archive in a hierarchical tree structure.
  Shows files, nested directories, and empty directories.

Example:
  plsr list backup.plsr
`,

	"info": `
Usage:
  plsr info <archive>

Description:
  Display metadata and statistics about an archive.
  Shows format version, archive/original/compressed sizes, compression ratio, entry/chunk counts, compression presets, and CRC32 integrity status.

Example:
  plsr info backup.plsr
`,
}

func handle_invalid(command string) {
	if command == "" || command == "help" {
		fmt.Println("Pulsar - Lossless Archive Utility")
		fmt.Println("\nUsage: plsr <command> [arguments]")
		fmt.Println("\nAvailable commands:")

		names := make([]string, 0, len(commandDocs))
		for name := range commandDocs {
			names = append(names, name)
		}
		slices.Sort(names)

		for _, name := range names {
			fmt.Printf("  %-10s\n", name)
		}

		fmt.Println("\nUse 'plsr help <command>' for more information.")
		return
	}

	doc, exists := commandDocs[command]
	if !exists {
		fmt.Printf("Unknown command: %s\n", command)
		handle_invalid("")
		return
	}

	fmt.Println(doc)
}
