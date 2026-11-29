import os
import matplotlib.pyplot as plt
import numpy as np

os.makedirs("docs/benchmarks", exist_ok=True)

plt.rcParams.update({
    "font.sans-serif": "DejaVu Sans",
    "axes.edgecolor": "#CBD5E1",
    "axes.linewidth": 0.9,
})

# ==========================================
# Complete Benchmark Dataset (All 17 Formats)
# ==========================================
formats = [
    ("PulsarV2-zstd (8MB)",    "#4F46E5", "o", 115),
    ("PulsarV2-zstd (4MB)",    "#6366F1", "o", 95),
    ("PulsarV2-deflate (4MB)", "#8B5CF6", "D", 105),
    ("PulsarV2-deflate (8MB)", "#A78BFA", "D", 90),
    ("PulsarV2-stored (8MB)",  "#0284C7", "p", 95),
    ("PulsarV2-stored (4MB)",  "#38BDF8", "p", 85),
    ("SquashFS-zstd",          "#10B981", "s", 100),
    ("tar + zstd",             "#F59E0B", "s", 100),
    ("tar + pigz",             "#64748B", "^", 90),
    ("tar (stored)",           "#334155", ">", 85),
    ("Go archive/zip",         "#06B6D4", "P", 85),
    ("7z Deflate",             "#94A3B8", "v", 85),
    ("zip -0 (stored)",        "#94A3B8", "<", 85),
    ("tar + gzip",             "#78716C", "^", 80),
    ("Info-ZIP",               "#A8A29E", "v", 80),
    ("tar + xz",               "#EC4899", "X", 85),
    ("7z LZMA2",               "#EF4444", "X", 85),
]

comp_speeds = {
    "PulsarV2-zstd (8MB)":    [299.83, 499.21, 688.71, 480.96],
    "PulsarV2-zstd (4MB)":    [284.57, 501.82, 708.35, 468.68],
    "PulsarV2-deflate (4MB)": [342.12, 390.05, 523.19, 441.46],
    "PulsarV2-deflate (8MB)": [321.53, 385.54, 501.74, 445.34],
    "PulsarV2-stored (8MB)":  [268.68, 729.94, 617.29, 478.93],
    "PulsarV2-stored (4MB)":  [257.01, 732.07, 629.32, 493.53],
    "SquashFS-zstd":          [254.31, 758.68, 759.76, 465.22],
    "tar + zstd":             [85.44,  643.25, 598.43, 168.82],
    "tar + pigz":             [87.37,  206.34, 218.36, 163.39],
    "tar (stored)":           [82.15,  1020.38, 461.05, 162.57],
    "Go archive/zip":         [62.22,  93.88,  106.72, 194.02],
    "7z Deflate":             [77.15,  11.63,  75.04,  184.74],
    "zip -0 (stored)":        [68.79,  369.45, 279.93, 160.48],
    "tar + gzip":             [53.45,  30.97,  33.83,  47.60],
    "Info-ZIP":               [37.37,  29.83,  32.39,  42.82],
    "tar + xz":               [22.33,  10.88,  16.47,  16.78],
    "7z LZMA2":               [15.98,  7.57,   16.22,  20.70],
}

ext_speeds = {
    "PulsarV2-zstd (8MB)":    [800.93, 1568.28, 725.71,  855.31],
    "PulsarV2-zstd (4MB)":    [810.79, 1634.39, 733.52,  638.56],
    "PulsarV2-deflate (4MB)": [595.32, 808.18,  510.21,  548.26],
    "PulsarV2-deflate (8MB)": [602.75, 814.38,  528.12,  589.49],
    "PulsarV2-stored (8MB)":  [740.72, 1632.49, 610.00,  593.63],
    "PulsarV2-stored (4MB)":  [739.70, 1821.76, 572.51,  792.79],
    "SquashFS-zstd":          [795.27, 1397.64, 1820.90, 646.03],
    "tar + zstd":             [765.07, 902.90,  588.48,  621.12],
    "tar + pigz":             [518.54, 334.46,  336.03,  522.00],
    "tar (stored)":           [780.57, 1692.04, 526.46,  516.70],
    "Go archive/zip":         [201.42, 185.49,  202.29,  573.91],
    "7z Deflate":             [214.78, 229.60,  236.42,  489.94],
    "zip -0 (stored)":        [184.28, 263.63,  230.16,  235.69],
    "tar + gzip":             [505.00, 312.46,  287.43,  329.08],
    "Info-ZIP":               [162.19, 179.63,  187.34,  205.04],
    "tar + xz":               [584.07, 678.31,  599.78,  511.29],
    "7z LZMA2":               [406.36, 513.81,  661.70,  536.94],
}

ratios = {
    "PulsarV2-zstd (8MB)":    [15.43,  31.68,  31.90,  99.09],
    "PulsarV2-zstd (4MB)":    [15.58,  31.76,  32.00,  99.15],
    "PulsarV2-deflate (4MB)": [17.50,  33.31,  33.25,  99.71],
    "PulsarV2-deflate (8MB)": [17.50,  33.29,  33.23,  99.72],
    "PulsarV2-stored (8MB)":  [100.56, 100.00, 100.00, 100.04],
    "PulsarV2-stored (4MB)":  [100.56, 100.00, 100.00, 100.04],
    "SquashFS-zstd":          [15.53,  31.80,  2.89,   99.23],
    "tar + zstd":             [15.16,  31.21,  31.25,  98.94],
    "tar + pigz":             [16.92,  32.41,  32.20,  99.41],
    "tar (stored)":           [104.75, 100.00, 100.00, 100.47],
    "Go archive/zip":         [21.15,  33.58,  33.67,  99.73],
    "7z Deflate":             [19.87,  31.27,  30.97,  99.45],
    "zip -0 (stored)":        [101.56, 100.00, 100.00, 100.12],
    "tar + gzip":             [16.93,  32.37,  32.20,  99.39],
    "Info-ZIP":               [20.35,  32.37,  32.19,  99.43],
    "tar + xz":               [10.35,  23.34,  23.37,  98.94],
    "7z LZMA2":               [10.07,  22.46,  23.43,  98.74],
}

# ==========================================
# Chart 1: Throughput Comparison (All 17 Formats)
# ==========================================
fig, (ax1, ax2) = plt.subplots(1, 2, figsize=(16, 11), dpi=160, sharey=True)
fig.patch.set_facecolor("white")

y = np.arange(len(formats))
height = 0.20
ds_colors = ["#4F46E5", "#10B981", "#F59E0B", "#EC4899"]
ds_labels = ["linux-src (86.6k files)", "enwik9 (1 XML)", "silesia_10x (132 files)", "coco-val2017 (5k JPEGs)"]

for d_idx in range(4):
    offset = (1.5 - d_idx) * height
    c_vals = [comp_speeds[f[0]][d_idx] for f in formats]
    e_vals = [ext_speeds[f[0]][d_idx] for f in formats]

    bars1 = ax1.barh(y + offset, c_vals, height, label=ds_labels[d_idx], color=ds_colors[d_idx])
    bars2 = ax2.barh(y + offset, e_vals, height, label=ds_labels[d_idx], color=ds_colors[d_idx])

    for bar in bars1:
        w = bar.get_width()
        ax1.annotate(f"{w:.0f}", xy=(w, bar.get_y() + bar.get_height() / 2),
                     xytext=(3, 0), textcoords="offset points", ha="left", va="center", fontsize=6.5)
    for bar in bars2:
        w = bar.get_width()
        ax2.annotate(f"{w:.0f}", xy=(w, bar.get_y() + bar.get_height() / 2),
                     xytext=(3, 0), textcoords="offset points", ha="left", va="center", fontsize=6.5)

ax1.set_yticks(y)
ax1.set_yticklabels([f[0] for f in formats], fontsize=9)
ax1.invert_yaxis()
ax1.set_title("Cold-Cache Compression Throughput (MB/s)", fontsize=12, fontweight="bold", pad=12)
ax1.set_xlabel("Throughput (MB/s — Higher is Better)", fontsize=10)
ax1.set_xlim(0, 1150)
ax1.grid(axis="x", linestyle="--", alpha=0.4)
ax1.spines["top"].set_visible(False)
ax1.spines["right"].set_visible(False)

ax2.set_title("Cold-Cache Extraction Throughput (MB/s)", fontsize=12, fontweight="bold", pad=12)
ax2.set_xlabel("Throughput (MB/s — Higher is Better)", fontsize=10)
ax2.set_xlim(0, 2050)
ax2.grid(axis="x", linestyle="--", alpha=0.4)
ax2.spines["top"].set_visible(False)
ax2.spines["right"].set_visible(False)

handles, labels = ax1.get_legend_handles_labels()
fig.legend(handles, labels, loc="upper center", bbox_to_anchor=(0.5, 0.985), ncol=4, frameon=False, fontsize=9.5)
plt.tight_layout(rect=[0, 0, 1, 0.945])
plt.savefig("docs/benchmarks/throughput_comparison.png", dpi=160)
plt.close()

# ==========================================
# Charts 2–5: Individual Speed vs Ratio Tradeoff per Dataset
# Hand-tuned non-overlapping callout offsets (dx, dy) in points per dataset
# ==========================================
callout_offsets = [
    # 0: linux-src
    {
        "PulsarV2-deflate (4MB)": (12, 18),
        "PulsarV2-deflate (8MB)": (16, -6),
        "PulsarV2-zstd (8MB)":    (12, -24),
        "PulsarV2-zstd (4MB)":    (-15, -32),
        "SquashFS-zstd":          (-55, 22),
        "PulsarV2-stored (8MB)":  (14, 12),
        "PulsarV2-stored (4MB)":  (-15, -26),
        "tar (stored)":           (14, 10),
        "zip -0 (stored)":        (-15, -24),
        "tar + pigz":             (18, 12),
        "tar + zstd":             (18, -14),
        "7z Deflate":             (18, 28),
        "Go archive/zip":         (-10, 44),
        "Info-ZIP":               (-32, 24),
        "tar + gzip":             (-28, -28),
        "tar + xz":               (18, -16),
        "7z LZMA2":               (-10, -34),
    },
    # 1: enwik9
    {
        "tar (stored)":           (-65, -26),
        "SquashFS-zstd":          (14, 16),
        "PulsarV2-stored (4MB)":  (14, 12),
        "PulsarV2-stored (8MB)":  (14, -22),
        "tar + zstd":             (16, -12),
        "PulsarV2-zstd (4MB)":    (16, 18),
        "PulsarV2-zstd (8MB)":    (16, -18),
        "PulsarV2-deflate (4MB)": (-30, 26),
        "PulsarV2-deflate (8MB)": (-30, -28),
        "zip -0 (stored)":        (14, -10),
        "tar + pigz":             (14, 10),
        "Go archive/zip":         (16, 28),
        "tar + gzip":             (22, 14),
        "Info-ZIP":               (22, -4),
        "7z Deflate":             (22, -22),
        "tar + xz":               (22, -38),
        "7z LZMA2":               (22, -54),
    },
    # 2: silesia_10x
    {
        "SquashFS-zstd":          (-45, 18),
        "PulsarV2-zstd (4MB)":    (14, 16),
        "PulsarV2-zstd (8MB)":    (14, -18),
        "PulsarV2-stored (4MB)":  (14, 12),
        "PulsarV2-stored (8MB)":  (14, -22),
        "tar + zstd":             (-35, -30),
        "PulsarV2-deflate (4MB)": (-30, 24),
        "PulsarV2-deflate (8MB)": (-30, -28),
        "tar (stored)":           (14, -10),
        "zip -0 (stored)":        (14, -10),
        "tar + pigz":             (14, 10),
        "Go archive/zip":         (18, 28),
        "7z Deflate":             (20, 12),
        "tar + gzip":             (22, -6),
        "Info-ZIP":               (22, -24),
        "tar + xz":               (22, -40),
        "7z LZMA2":               (22, -56),
    },
    # 3: coco-val2017 (all ratios cluster around 98.7%–100.5%, so fan vertically & horizontally)
    {
        "PulsarV2-stored (4MB)":  (14, 24),
        "PulsarV2-stored (8MB)":  (14, 6),
        "PulsarV2-zstd (8MB)":    (14, -36),
        "PulsarV2-zstd (4MB)":    (14, -16),
        "SquashFS-zstd":          (-75, -32),
        "PulsarV2-deflate (8MB)": (-85, 28),
        "PulsarV2-deflate (4MB)": (-85, 10),
        "Go archive/zip":         (18, 22),
        "7z Deflate":             (18, 4),
        "tar + zstd":             (18, -32),
        "tar + pigz":             (18, -14),
        "tar (stored)":           (-65, 28),
        "zip -0 (stored)":        (-65, 10),
        "tar + gzip":             (18, 12),
        "Info-ZIP":               (18, -12),
        "7z LZMA2":               (18, -32),
        "tar + xz":               (18, -50),
    },
]

dataset_configs = [
    ("tradeoff_linux_src.png",    "linux-src (86,618 Small Files): Compression Speed vs. Archive Size Ratio", 0, (430, 114)),
    ("tradeoff_enwik9.png",       "enwik9 (953.7 MB XML File): Compression Speed vs. Archive Size Ratio", 1, (1180, 114)),
    ("tradeoff_silesia_10x.png",  "silesia_10x (132 Mixed Files): Compression Speed vs. Archive Size Ratio", 2, (900, 114)),
    ("tradeoff_coco_val2017.png", "coco-val2017 (5,000 JPEGs): Compression Speed vs. Archive Size Ratio", 3, (610, 103.5)),
]

for filename, title, d_idx, (xlim_max, ylim_max) in dataset_configs:
    fig, ax = plt.subplots(figsize=(13.5, 7.8), dpi=160)
    fig.patch.set_facecolor("white")

    for label, color, marker, size in formats:
        speed = comp_speeds[label][d_idx]
        ratio = ratios[label][d_idx]
        ax.scatter(speed, ratio, color=color, marker=marker, s=size, zorder=4,
                   edgecolors="white", linewidth=0.9, label=label)

        dx, dy = callout_offsets[d_idx][label]
        ax.annotate(
            f"{label}\n({speed:.1f} MB/s, {ratio:.2f}%)",
            xy=(speed, ratio),
            xytext=(dx, dy),
            textcoords="offset points",
            fontsize=7.3,
            color="#0F172A",
            zorder=5,
            bbox=dict(boxstyle="round,pad=0.22", facecolor="white", edgecolor="#CBD5E1", alpha=0.92, linewidth=0.7),
            arrowprops=dict(arrowstyle="-", color="#94A3B8", lw=0.75, shrinkA=0, shrinkB=3),
        )

    ax.set_title(title, fontsize=12.5, fontweight="bold", pad=14, color="#0F172A")
    ax.set_xlabel("Compression Throughput (MB/s — Higher is Better)", fontsize=10, color="#1E293B")
    ax.set_ylabel("Compressed Size Ratio (% of Original — Lower is Better)", fontsize=10, color="#1E293B")
    ax.set_xlim(left=-25, right=xlim_max)
    ax.set_ylim(bottom=95.5 if d_idx == 3 else 0, top=ylim_max)
    ax.grid(True, linestyle="--", alpha=0.45, zorder=0)
    ax.spines["top"].set_visible(False)
    ax.spines["right"].set_visible(False)

    ax.legend(loc="center left", bbox_to_anchor=(1.01, 0.5), frameon=False, fontsize=8.5)
    plt.tight_layout()
    plt.savefig(f"docs/benchmarks/{filename}", dpi=160, bbox_inches="tight")
    plt.close()

print("Saved clean, non-overlapping charts in docs/benchmarks/")