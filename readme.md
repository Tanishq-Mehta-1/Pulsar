# Pulsar (`plsr`)

<p align="center">
  <strong>A fast, concurrent lossless file archiver written in Go.</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go Version" />
  <img src="https://img.shields.io/badge/License-MIT-blue?style=flat-square" alt="MIT License" />
  <img src="https://img.shields.io/badge/Format-V1%20%7C%20V2%20Multi--File%20Chunked-blueviolet?style=flat-square" alt="Archive Format" />
</p>

---

**Pulsar** (`plsr`) is a command-line archiving utility built around a custom binary archive format. It supports both **file-level (V1)** and **multi-file chunked (V2)** parallel compression and extraction, packing small files into shared chunks while splitting large files across chunks for high cold-disk throughput, low metadata overhead, and $O(1)$ random-access extraction.

## Features

- **Dual-Version Binary Format**
  - **V1 (File-Level):** Parallel per-file compression and extraction with a central directory.
  - **V2 (Multi-File Chunked — Default):** Packs small files (`< chunkSize / 2`) into shared chunks to eliminate per-file compression and header overhead, while splitting large files across chunks for multi-core scaling and indexed random access.
- **Parallel Cold-Disk I/O Pipeline:** Concurrent directory/file scanning with a bounded worker pool (`ReadAt` for large files and parallel small-file staging) saturates NVMe queue depth on cold-cache workloads.
- **Adaptive & Fixed Chunking:** Supports fixed chunk sizes (`4096 KB` default, `8192 KB`, etc.) or dynamic chunk sizing (`--chunk-size 0`) that scales automatically based on total archive size and worker count.
- **Multiple Codecs & Presets:** Supports **Zstandard (`zstd`)**, **DEFLATE (`deflate`)**, and uncompressed **Stored (`stored`)** modes with `fast`, `balanced`, and `max` compression presets.
- **Low-Overhead Memory Pooling:** Power-of-2 `sync.Pool` buffer buckets minimize GC pressure and peak heap allocations during chunked I/O.
- **Codec-Aware Auto Concurrency:** Defaults `--workers 0` to auto-tuned worker counts per codec and phase.
- **Full Directory Support:** Preserves nested directory hierarchies and empty directories.
- **Integrity Verification:** Per-file (V1) and per-chunk (V2) CRC32 (IEEE) checksums verified during extraction.
- **Archive Inspection:** Built-in `list` and `info` commands to inspect archive contents and metadata without extracting payloads.

---

## Installation

### Build from Source

```bash
git clone https://github.com/Tanishq-Mehta-1/Pulsar.git
cd Pulsar
go build -o ./plsr ./cmd
```

### System-Wide Install (Optional)

```bash
sudo install plsr /usr/local/bin/plsr
```

---

## Usage

### Commands

| Command | Description |
| :--- | :--- |
| `plsr create <archive> <inputs...> [flags]` | Create a new `.plsr` archive from files and/or directories |
| `plsr extract <archive> [paths...] [flags]` | Extract all or selected files/directories from an archive (auto-detects V1/V2 and per-chunk codecs) |
| `plsr list <archive>` | List all files and directories in an archive as a tree |
| `plsr info <archive>` | Display archive metadata (version, sizes, ratio, entry/chunk counts, presets) |
| `plsr help [command]` | Show general or command-specific help |

### Flags

| Flag | Commands | Default | Description |
| :--- | :--- | :--- | :--- |
| `-o <dir>` | `create`, `extract` | Current dir | Output directory for the archive or extracted files |
| `-v <1\|2>` | `create` | `2` | Archive format version (`1` = file-level, `2` = multi-file chunked) |
| `--workers <n>` | `create`, `extract` | `0` (Auto) | Number of concurrent worker goroutines (`0` = auto-tuned) |
| `--chunk-size <KB>` | `create` (V2) | `4096` (`4 MB`) | Target chunk size in KB (`0` enables dynamic chunk sizing) |
| `--codec <name>` | `create` | `zstd` | Compression codec: `zstd`, `deflate`, or `stored` |
| `--preset <level>` | `create` | `balanced` | Compression level for `zstd`/`deflate`: `fast`, `balanced`, or `max` |

### Examples

```bash
# Create a V2 Zstd archive with default 4 MB chunks and auto-tuned workers
plsr create backup.plsr ./project

# Create a V2 Zstd archive with 8 MB chunks for maximum multi-file throughput
plsr create backup.plsr ./project --codec zstd --chunk-size 8192

# Create a V2 DEFLATE archive
plsr create backup.plsr ./project --codec deflate --chunk-size 4096 --preset balanced

# Create a V2 archive with dynamic chunk sizing
plsr create backup.plsr ./project --chunk-size 0

# Create a V1 file-level archive
plsr create backup.plsr ./project -v 1 --codec zstd --preset fast

# Archive multiple inputs into a specific output directory
plsr create backup.plsr ./project ./notes.txt -o ./archives --preset max

# Extract an archive (auto-detects V1/V2 and codecs)
plsr extract backup.plsr -o ./output

# Extract specific files and directory subtrees (V2 only decompresses touched chunks)
plsr extract backup.plsr project/src/main.go project/docs/ -o ./output --workers 8

# List archive contents
plsr list backup.plsr

# Inspect archive metadata
plsr info backup.plsr
```

---

## Benchmarks

Evaluated via `benchmarks/bench.go` over **5-run medians** with **cold OS page caches** (`drop_caches` / `POSIX_FADV_DONTNEED` before every compression and extraction pass) and **SHA-256 verification** across four standard workloads:

* **`linux-src` (`1.41 GB`, 86,618 files):** Linux kernel source tree (high-inode small-file workload).
* **`enwik9` (`953.67 MB`, 1 file):** Standard Large Text Compression Benchmark XML corpus (monolithic file splitting).
* **`silesia_10x` (`2.22 GB`, 132 files):** 10× Silesia Corpus (mixed binaries, databases, text, and medical imagery).
* **`coco-val2017` (`776.96 MB`, 5,000 files):** COCO validation JPEGs (pre-compressed high-entropy media).

### Overall Throughput Across All 17 Configurations

<p align="center">
  <img src="benchmarks/docs/throughput_comparison.png" alt="Cold-Cache Compression and Extraction Throughput Across All 17 Configurations" width="100%" />
</p>

### Head-to-Head Summary (5-Run Cold-Cache Medians)

| Dataset | Archiver | Config | Ratio | Comp MB/s | Extract MB/s | Max RAM |
| :--- | :--- | :--- | :---: | :---: | :---: | :---: |
| **`linux-src`** *(86,618 files)* | **`PulsarV2-zstd`** | Auto, 8 MB | 15.43% | **299.83** | **800.93** | 756.1 MB |
| | **`PulsarV2-deflate`** | Auto, 4 MB | 17.50% | **342.12** | 595.32 | 613.9 MB |
| | `SquashFS-zstd` | Auto, 1 MB | 15.53% | 254.31 | 795.27 | 777.8 MB |
| | `tar + zstd` | `-T0 -3` | **15.16%** | 85.44 | 765.07 | **94.1 MB** |
| | `tar + pigz` | `-6` | 16.92% | 87.37 | 518.54 | 36.6 MB |
| **`enwik9`** *(1 XML file)* | **`PulsarV2-zstd`** | Auto, 4 MB | 31.76% | 501.82 | **1,634.39** | 1,037.2 MB |
| | `SquashFS-zstd` | Auto, 1 MB | 31.80% | **758.68** | 1,397.64 | 274.4 MB |
| | `tar + zstd` | `-T0 -3` | **31.21%** | 643.25 | 902.90 | **120.9 MB** |
| **`silesia_10x`** *(132 files)* | **`PulsarV2-zstd`** | Auto, 4 MB | 32.00% | **708.35** | **733.52** | 849.3 MB |
| | `tar + zstd` | `-T0 -3` | **31.25%** | 598.43 | 588.48 | **137.5 MB** |
| | `tar + pigz` | `-6` | 32.20% | 218.36 | 336.03 | **17.9 MB** |
| **`coco-val2017`** *(5,000 JPEGs)* | **`PulsarV2-zstd`** | Auto, 8 MB | 99.09% | **480.96** | **855.31** | 432.5 MB |
| | **`PulsarV2-stored`** | Auto, 4 MB | 100.04% | **493.53** | 792.79 | 134.0 MB |
| | `SquashFS-zstd` | Auto, 1 MB | 99.23% | 465.22 | 646.03 | 500.5 MB |
| | `tar + zstd` | `-T0 -3` | **98.94%** | 168.82 | 621.12 | **99.6 MB** |

*(Note: `SquashFS-zstd` is omitted from the `silesia_10x` table because `mksquashfs` performs cross-file block deduplication across the 10 identical copies by default. Full raw logs across all 17 configurations—including `7z LZMA2`, `7z Deflate`, `tar + xz`, `Info-ZIP`, `Go archive/zip`, `tar`, and `zip -0`—are available in [`benchmark_results.txt`](benchmark_results.txt).)*

### Speed vs. Compression Ratio Tradeoff by Workload

| Small-File Source Tree (`linux-src`) | Monolithic XML (`enwik9`) |
| :---: | :---: |
| <img src="benchmarks/docs/tradeoff_linux_src.png" alt="linux-src Speed vs Ratio Tradeoff" width="100%" /> | <img src="benchmarks/docs/tradeoff_enwik9.png" alt="enwik9 Speed vs Ratio Tradeoff" width="100%" /> |

| Mixed Corpus (`silesia_10x`) | Pre-Compressed Media (`coco-val2017`) |
| :---: | :---: |
| <img src="benchmarks/docs/tradeoff_silesia_10x.png" alt="silesia_10x Speed vs Ratio Tradeoff" width="100%" /> | <img src="benchmarks/docs/tradeoff_coco_val2017.png" alt="coco-val2017 Speed vs Ratio Tradeoff" width="100%" /> |

### Key Takeaways

* **Multi-file cold-disk dominance:** Parallel file reads and multi-file chunk packing eliminate the per-file `open()`/`read()` bottleneck that stalls serial-walking archivers (`tar`, `zip`, `7z`). On `linux-src` (86,618 files), `PulsarV2-zstd` (8 MB) compresses **3.5× faster** than `tar + zstd` (**299.83 vs. 85.44 MB/s**) and **18% faster** than C-based `SquashFS-zstd` (**254.31 MB/s**) while achieving a smaller archive (**15.43% vs. 15.53%**) and lower peak RAM (**756.1 MB vs. 777.8 MB**).
* **Deflate architecture advantage:** Using the same underlying DEFLATE algorithm, `PulsarV2-deflate` (4 MB) hits **342.12 MB/s** compression on `linux-src`—**3.9× faster** than `tar + pigz` (**87.37 MB/s**) and **4.4× faster** than multi-threaded `7z Deflate` (**77.15 MB/s**) with a tighter compression ratio (**17.50% vs. 19.87%**).
* **Peak extraction speed & minimal container overhead:** `PulsarV2-zstd` leads extraction on `linux-src` (**810.79 MB/s**), `enwik9` (**1,634.39 MB/s**), and `coco-val2017` (**855.31 MB/s**), while `PulsarV2-stored` adds only **0.00%–0.56%** container metadata overhead (versus `4.75%` for `tar` on `linux-src`).

### Reproducing Benchmarks

```bash
go build -o ./plsr ./cmd
go build -o ./bench ./benchmarks

mkdir -p /var/tmp/pulsar-bench
sudo TMPDIR=/var/tmp/pulsar-bench ./bench \
  -plsr ./plsr \
  -input datasets/linux-src,datasets/enwik9,datasets/silesia_10x,datasets/coco-val2017 \
  -versions 2 \
  -codecs zstd,deflate,stored \
  -chunk-sizes 4096,8192 \
  -workers 0 \
  -baselines all \
  -runs 5
rm -rf /var/tmp/pulsar-bench
```

---

## Archive Format

### V1 (File-Level)

```text
+----------+-------------+-------------------+----------+
|  Header  |  File Data  | Central Directory |  Footer  |
+----------+-------------+-------------------+----------+
```

### V2 (Multi-File Chunked)

```text
+----------+--------------+--------------------------+----------+
|  Header  |  Chunk Data  | File Table + Chunk Index |  Footer  |
+----------+--------------+--------------------------+----------+
```

In **V2**, small files (`< chunkSize / 2`) are packed sequentially into shared chunks while large files are split across chunk boundaries and read in parallel via `ReadAt`. The central file table maps each file entry to its ordered list of `ChunkID`s alongside byte offsets, original/compressed sizes, codecs, and CRC32 checksums—enabling metadata inspection without scanning payloads, parallel chunk-level decompression, and $O(1)$ random access to individual files.

---

## Project Structure

```text
Pulsar/
├── cmd/            # CLI entry point and subcommands (create, extract, list, info)
├── internal/       # Core archiver: V1/V2 writers, reader, chunker, sync.Pool, Zstd/DEFLATE, CRC32
├── benchmarks/     # Comparative cold-cache benchmark harness
├── docs/           # Benchmark charts and documentation assets
├── go.mod          # Go module definition (Go 1.27.1)
└── LICENSE         # MIT License
```

---

## Development Roadmap

- [x] Implement chunk-based parallel compression and extraction (V2).
- [x] Implement multi-file small-file chunk packing and parallel cold-disk file reads.
- [x] Implement adaptive/dynamic chunking and power-of-2 `sync.Pool` buffer recycling.
- [x] Add Zstandard (`zstd`), DEFLATE (`deflate`), and uncompressed (`stored`) codecs with presets.
- [ ] Add single-file and multi-file selective random-access extraction (`plsr extract <archive> [paths...]`).
- [ ] Polish CLI flags, Windows cross-platform support, and automated GitHub Releases.

---

## License

Licensed under the [MIT License](LICENSE).