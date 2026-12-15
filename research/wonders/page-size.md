# Why must the page size be 4096, 8192 or 16384?

| | |
|---|---|
| Asked | 2026-12-15, before writing the first pager test (REQ-PAGER-01, T-PAGER-02) |
| Related | DEC-04, DEC-06, DEC-10, DEC-12, REQ-PAGER-01, REQ-PAGER-06, REQ-ENV-06, SPEC 5.0 A1 and A10 |
| Status | Understood. Predictions below are **open**, waiting for benchmark data |

## The question

Why does REQ-PAGER-01 allow only 4096, 8192 or 16384? And how does a page written by the
pager actually end up on the SSD?

## What I learned

### Measured on my dev machine (WSL, Ubuntu 26.04)

```
filesystem block size : 4096   (stat -f .)
memory page size      : 4096   (getconf PAGESIZE)
disk physical sector  : 4096   (lsblk PHY-SEC; logical sector LOG-SEC = 512)
```

### A page passes through four layers, each with its own block size

```
 pager             page 5 = 4096 bytes at offset 5 × 4096 = 20480   <- I choose PageSize
      | pwrite()
      v
 OS page cache     RAM, 4096-byte memory pages                     <- fixed by CPU/kernel
      | writeback / fsync
      v
 filesystem (ext4) file offset -> disk block, 4096-byte blocks     <- set at mkfs time
      | block I/O
      v
 SSD controller    sectors 512 B logical / 4096 B physical;
                   NAND pages ~4-16 KB, erased in blocks of MBs
```

- **Page cache:** a write lands in RAM first and reaches the disk later or on `fsync`.
  That's why data is durable only after `Flush()` (DEC-06), and why cold runs must drop
  the page cache (REQ-ENV-06): otherwise "disk reads" are really RAM reads.
- **Filesystem:** a file is a list of blocks mapped by ext4, not a contiguous region of the disk.
- **SSD:** it cannot overwrite in place. Its firmware (FTL) writes to fresh NAND and erases
  whole blocks later, hiding this behind numbered sectors.

### Why the size must be a multiple of 4096: alignment

If `PageSize` is a multiple of 4096, then `id × PageSize` is a multiple of 4096 for **every** id.
Every DB page then covers whole fs blocks and whole memory pages, never part of one.

```
DB pages (8192):  | page 0  | page 1  | page 2  | page 3  |
fs blocks (4096): | 0  | 1  | 2  | 3  | 4  | 5  | 6  | 7  |
                                                 '-page 3-'   3 × 8192 = 24576 = 6 × 4096
```

Counter-example: with `PageSize = 6144` (1.5 × 4096), page 1 starts at 6144, inside fs block 1.

With an unaligned or smaller page (e.g. 1024), one `WritePage` changes part of a 4096-byte
block, so the kernel must do **read-modify-write**:

| | Pager counts | Disk really does |
|---|---|---|
| Warm cache (block already in RAM) | 1 write, 1024 B | 1 write, 4096 B |
| Cold cache | 1 write, 1024 B | **1 hidden read** + 1 write, 4096 B each |

The pager's I/O counters would lie, and DEC-10 makes page I/O counts the **main evidence** of
this project. O_DIRECT (REQ-PAGER-06) is stricter still: unaligned offsets or sizes fail with `EINVAL`.

Each layer is efficient only if the layer above writes whole units of its size. The SSD has
its own read-modify-write inside NAND pages, and the 512 B "logical sector" exists only for
backward compatibility (the disk read-modify-writes its 4096 B physical sectors internally).

### Bad sizes and why each one is bad

| Size | Problem |
|---|---|
| `0` | `offset = id × 0 = 0`: every page overwrites page 0, the meta page (DEC-04) |
| negative | Negative offsets: `WriteAt` errors, or the value wraps around if converted to unsigned |
| not a multiple of 4096 (e.g. 4097, 6144) | Unaligned: read-modify-write, counters lie, O_DIRECT fails |
| 1024 (aligned below, but smaller than a block) | Several DB pages share one fs block: read-modify-write again; also a tiny node (K = 7, 8 levels) |
| 32768 and up | Allowed physically, but outside the spec's matrix; huge write amplification |
| 12288 (3 × 4096) | Physically aligned and fine. Rejected only to keep the benchmark matrix small and match real systems |

### Within the allowed sizes: a B-tree trade-off

Node capacity from SPEC 5.0 A10: `K = ⌊(P − 40) / 126⌋` (key 16 B, value 100 B), n = 10⁷.

| PageSize | Keys per node K | Children (≈ 2t) | Min levels L | Bytes per cold lookup (L × P) | Write amplification P / (k + v) |
|---|---|---|---|---|---|
| 1024 (rejected) | 7 | 8 | 8 | 8 KB | 9 |
| **4096** | 32 | 32 | 5 | 20 KB | 35 |
| **8192** | 64 | 64 | 4 | 32 KB | 71 |
| **16384** | 129 | 130 | 4 | 64 KB | 141 |

- Bigger page -> wider node -> shorter tree -> fewer reads per lookup (cost ≈ log_B N, SPEC 5.0 A1).
- Bigger page -> more bytes rewritten for each small change (write amplification, RQ5).
- Bigger page -> fewer pages fit in the same buffer-pool RAM -> lower hit rate.
- 8192 -> 16384 removes **no** level at n = 10⁷, but doubles bytes per lookup and write amplification.

Real databases chose the same three: **SQLite 4096, PostgreSQL 8192, MySQL InnoDB 16384**.

### Side note: WSL hides the hardware

`lsblk` shows `ROTA=1` (rotational) for my disk even though it's an SSD, because under WSL
Linux sees a virtual disk provided by Windows. One concrete reason DEC-12 requires official
benchmarks on real Linux.

## My answers to the check questions

1. *Does page 3 start on a block boundary with PageSize = 8192?* I first said **no**. Wrong: it
   starts at 24576 = 6 × 4096, so it does. I was right that it covers 2 fs blocks (6 and 7).
   Lesson: with a multiple-of-4096 page size, **every** page is aligned, not just page 0.
2. *What does the disk do for a 1024-byte write?* Read the whole 4096-byte block, modify it,
   write it back. Refinement: the kernel does this in the page cache, and the read is hidden
   from the pager's counters only when the block isn't cached.
3. See predictions below.

## Predictions (to check against real benchmark results)

| # | Prediction | Reasoning | How to test | Result |
|---|---|---|---|---|
| P1 | For 95% random lookups / 5% updates, a **bigger page wins**. My first guess was 16384; after the table above I expect **8192 to tie or beat 16384** | 8192 and 16384 both give 4 levels at n = 10⁷, so 16384 reads twice the bytes for the same page count and fits half as many pages in the pool | Same B-tree, lookup-heavy workload, page_size = 4096 / 8192 / 16384, same pool RAM: compare page_reads/op, hit rate, p99 | open |
| P2 | For 95% small updates, **4096 wins** | Lowest write amplification (35 vs 141) | Update-heavy workload over the three sizes: compare write amplification, bytes written/op, throughput | open |
| P3 | With **Zipf-skewed** updates, the gap between page sizes in P2 **shrinks** | Hot keys share pages, so one `Flush()` batch writes each hot page once for many updates | Repeat P2 with uniform vs Zipf distribution | open |

Note: page size is a config knob (`storage.page_size`), not an explicit axis of RQ1–RQ6.
Testing P1–P3 means either adding page size to a sweep or running it as a side experiment.
