<h1 align="center">P U L S ✦ R</h1>

<p align="center">
  <strong>A fast, concurrent lossless file archiver written in Go.</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go Version" />
  <img src="https://img.shields.io/badge/Platform-Linux%20%7C%20macOS%20%7C%20Windows-lightgrey?style=flat-square" alt="Platforms" />
  <img src="https://img.shields.io/badge/License-MIT-blue?style=flat-square" alt="MIT License" />
  <img src="https://img.shields.io/badge/Format-V1%20%7C%20V2%20Multi--File%20Chunked-blueviolet?style=flat-square" alt="Archive Format" />
</p>

**Pulsar** (`plsr`) is a concurrent command-line archiver built around a custom binary format. It packs small files into shared chunks while splitting large files across chunk boundaries for high cold-disk throughput, low container overhead, and indexed selective extraction.

## Features

- **V1 & V2 Formats:** File-level parallel archiving (`v1`) and multi-file chunked archiving (`v2`, default) with $O(1)$ selective file/directory extraction.
- **Parallel Cold-Disk I/O:** Concurrent file reads (`ReadAt` for large files, parallel staging for small files) and bounded worker pools with codec-aware auto concurrency.
- **Codecs & Presets:** Supports **Zstandard (`zstd`)**, **DEFLATE (`deflate`)**, and **Stored (`stored`)** with `fast`, `balanced`, and `max` presets, plus fixed or dynamic (`--chunk-size 0`) chunking.
- **Cross-Platform & Verified:** Runs natively on **Linux**, **macOS**, and **Windows** with per-file (V1) and per-chunk (V2) IEEE CRC32 integrity checks and `sync.Pool` buffer recycling.

---

## Installation

### Build from Source (Linux / macOS / Windows)

```bash
git clone https://github.com/Tanishq-Mehta-1/Pulsar.git
cd Pulsar

# Linux / macOS
go build -o ./plsr ./cmd
sudo install -m 755 plsr /usr/local/bin/plsr

# Windows (PowerShell)
go build -o .\plsr.exe .\cmd
```

### Arch Linux (`PKGBUILD`)

```bash
cd packaging/aur && makepkg -si
```

---

## Usage

### Commands

| Command | Description |
| :--- | :--- |
| `plsr create <archive> <inputs...> [flags]` | Create a `.plsr` archive from files and/or directories |
| `plsr extract <archive> [paths...] [flags]` | Extract all or selected files/directories (auto-detects V1/V2 and codecs) |
| `plsr list <archive>` | Display archive contents as a hierarchical tree |
| `plsr info <archive>` | Display archive metadata, savings, entry/chunk counts, and integrity status |
| `plsr completion <bash\|zsh\|fish>` | Generate shell completion scripts |
| `plsr version` | Print version information (`-V`, `--version`) |

### Flags

| Flag | Commands | Default | Description |
| :--- | :--- | :--- | :--- |
| `-o <dir>` | `create`, `extract` | Current dir | Output directory for the archive or extracted files |
| `-v <1\|2>` | `create` | `2` | Archive format version (`1` = file-level, `2` = chunked) |
| `--workers <n>` | `create`, `extract` | `0` (Auto) | Number of concurrent worker goroutines (`0` = auto-tuned) |
| `--chunk-size <KB>` | `create` (V2) | `4096` (`4 MB`) | Target chunk size in KB (`0` enables dynamic chunk sizing) |
| `--codec <name>` | `create` | `zstd` | Compression codec: `zstd`, `deflate`, or `stored` |
| `--preset <level>` | `create` | `balanced` | Compression level for `zstd`/`deflate`: `fast`, `balanced`, or `max` |
| `-q, --quiet` | `create`, `extract` | `false` | Suppress progress bar and summary output |
| `-h, --help` | All | — | Show general or command-specific help |

### Examples

```bash
# Create a V2 Zstd archive (4 MB chunks, auto-tuned workers)
plsr create backup.plsr ./project

# Create a V2 Zstd archive with 8 MB chunks
plsr create backup.plsr ./project --codec=zstd --chunk-size=8192

# Create a V1 archive with fast preset
plsr create backup.plsr ./project -v 1 --codec zstd --preset fast

# Extract an entire archive
plsr extract backup.plsr -o ./output

# Extract specific files and directory subtrees (V2 only decompresses touched chunks)
plsr extract backup.plsr project/src/main.go project/docs/ -o ./output --workers 8

# Inspect archive contents and metadata
plsr list backup.plsr
plsr info backup.plsr
```

---

## Benchmarks

Evaluated via `benchmarks/bench.go` over **5-run medians** with **cold OS page caches** (`drop_caches` / `POSIX_FADV_DONTNEED` before every pass) and **SHA-256 verification** across four standard workloads:

- **`linux-src`** (`1.41 GB`, 86,618 files) — Linux kernel source tree (high-inode small files)
- **`enwik9`** (`953.67 MB`, 1 file) — Large Text Compression Benchmark XML corpus
- **`silesia_10x`** (`2.22 GB`, 132 files) — 10× Silesia Corpus (mixed binaries, text, imagery)
- **`coco-val2017`** (`776.96 MB`, 5,000 files) — COCO validation JPEGs (pre-compressed media)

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

*(Full raw logs across all 17 configurations are in [`benchmark_results.txt`](benchmarks/benchmark_results.txt).)*

- **Multi-file cold-disk throughput:** On `linux-src` (86,618 files), `PulsarV2-zstd` (8 MB) compresses **3.5× faster** than `tar + zstd` (**299.83 vs. 85.44 MB/s**) and **18% faster** than `SquashFS-zstd` (**254.31 MB/s**) with lower peak RAM (**756.1 vs. 777.8 MB**).
- **DEFLATE advantage:** `PulsarV2-deflate` (4 MB) hits **342.12 MB/s** on `linux-src`—**3.9× faster** than `tar + pigz` (**87.37 MB/s**) and **4.4× faster** than `7z Deflate` (**77.15 MB/s**) with a tighter ratio (**17.50% vs. 19.87%**).
- **Peak extraction & low overhead:** `PulsarV2-zstd` leads extraction on `linux-src` (**800.93 MB/s**), `enwik9` (**1,634.39 MB/s**), and `coco-val2017` (**855.31 MB/s**), while `PulsarV2-stored` adds **0.00%–0.56%** container metadata overhead (vs. `4.75%` for `tar` on `linux-src`).

### Speed vs. Ratio Trade-Offs

<summary>View per-workload speed vs. archive size ratio charts</summary>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="benchmarks/docs/tradeoff_linux_src.png" alt="linux-src Speed vs. Ratio" width="100%" /><br />
      <sub><code>linux-src</code> (86,618 Small Files)</sub>
    </td>
    <td width="50%" align="center">
      <img src="benchmarks/docs/tradeoff_enwik9.png" alt="enwik9 Speed vs. Ratio" width="100%" /><br />
      <sub><code>enwik9</code> (953.7 MB XML)</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="benchmarks/docs/tradeoff_silesia_10x.png" alt="silesia_10x Speed vs. Ratio" width="100%" /><br />
      <sub><code>silesia_10x</code> (132 Mixed Files)</sub>
    </td>
    <td width="50%" align="center">
      <img src="benchmarks/docs/tradeoff_coco_val2017.png" alt="coco-val2017 Speed vs. Ratio" width="100%" /><br />
      <sub><code>coco-val2017</code> (5,000 JPEGs)</sub>
    </td>
  </tr>
</table>

### Reproducing Benchmarks

```bash
go build -o ./plsr ./cmd && go build -o ./bench ./benchmarks
mkdir -p /var/tmp/pulsar-bench
sudo TMPDIR=/var/tmp/pulsar-bench ./bench -plsr ./plsr -input datasets/linux-src,datasets/enwik9,datasets/silesia_10x,datasets/coco-val2017 -versions 2 -codecs zstd,deflate,stored -chunk-sizes 4096,8192 -workers 0 -baselines all -runs 5
rm -rf /var/tmp/pulsar-bench
```

---

## Archive Format

```text
V1 (File-Level):          +--------+-----------+-------------------+--------+
                          | Header | File Data | Central Directory | Footer |
                          +--------+-----------+-------------------+--------+

V2 (Multi-File Chunked):  +--------+------------+--------------------------+--------+
                          | Header | Chunk Data | File Table + Chunk Index | Footer |
                          +--------+------------+--------------------------+--------+
```

In **V2**, small files (`< chunkSize / 2`) are packed sequentially into shared chunks while large files are split across chunk boundaries. The file table maps each entry to its ordered `ChunkID` spans, enabling metadata inspection without payload scans, parallel chunk decompression, and $O(1)$ selective extraction.

---

## License

Licensed under the [MIT License](LICENSE).
