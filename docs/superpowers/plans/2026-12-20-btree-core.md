# B-tree Core (RQ1 + RQ2) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.
>
> **For this project specifically:** tasks marked **[AUTHOR]** are written by the author, with Claude
> coaching one step at a time (test first, red, then green). The author writes the test code from
> the assertions listed. Claude reviews and does not write these tasks unless the backstop applies.
> Tasks marked **[CLAUDE]** are written by Claude, who then walks the author through them. Each
> night follows the rhythm: about 15 min theory refresh → about 90 min of tasks → about 15 min of wonders
> (`research/wonders/<topic>.md`).

**Goal:** A disk-based B-tree (pager → slotted pages → buffer pool → B-tree with all `TreeOptions`)
plus a benchmark that answers RQ1 and RQ2 with page-I/O evidence, a REPL demo, charts and a report
skeleton, all ready before the exam on 2026-12-26.

**Lecture alignment (decided 2026-12-20):** the default insert and delete are the course lecture's one-pass algorithms
(Lecture 6 = CLRS ch. 18: `B-TREE-INSERT`/`SPLIT-CHILD`/`INSERT-NONFULL`, and `B-TREE-DELETE` cases 1, 2a–c, 3a–b). The spec's
bottom-up algorithms are RQ2 variants. A new tree starts as an empty root leaf (`B-TREE-CREATE`). The code reports height as
levels L; the report states the lecture's theorem in edges, h = L − 1.

**Architecture:** Layers, each importing only the layers below it (SPEC §4.1): `storage/pager` (file of fixed pages,
I/O counters, free list) → `storage/page` (byte-level codec: header, slotted cells, meta, checksum,
capacity) → `storage/bufferpool` (Clock, pin/unpin, dirty) → `btree` (implements `index.Index`).
The benchmark (`bench/*`, `cmd/bench`, `cmd/runall`) and REPL (`cmd/repl`) only use `index.Open(cfg)`.

**Tech Stack:** Go 1.27.5 (stdlib only, plus `github.com/HdrHistogram/hdrhistogram-go` in `bench/`);
Python 3.12+ via `uv` (pandas, matplotlib) for charts.

**Spec:** `docs/superpowers/specs/2026-12-20-dbbench-design.md` (design, approved) and
`research/SPEC.md` (requirements; REQ/DEC IDs below refer to it).

## Global Constraints

- Module `github.com/vodinhphuc/dbbench`, `go 1.27.5`; `gofmt` and `go vet ./...` clean (NFR-07).
- Page sizes allowed: exactly `4096`, `8192`, `16384` (REQ-PAGER-01); page `id` lives at byte `id × PageSize`.
- Page 0 is the meta page; `Alloc` never returns 0 (DEC-04, REQ-PAGER-02).
- Page header is 40 bytes, **little-endian** (SPEC §5.2); keys are compared with `bytes.Compare` and
  integer keys are encoded **big-endian** (DEC-03).
- Key and value sizes are fixed per file (DEC-02): key 16 B, value 16 / 100 / 500 B.
- B-tree capacity: `K = ⌊(P − 40) / (k + v + 10)⌋`, `t = ⌊(K + 1)/2⌋`, max keys used `2t − 1` (SPEC §5.5).
  For P = 4096, k = 16, v = 100: K = 32, t = 16.
- Errors are package-level sentinels checked with `errors.Is`.
- Durability only after `Flush()` (DEC-06); single writer, no locks (DEC-05); no crash recovery (DEC-07).
- Benchmark binaries are built without `-race` and without build tags (NFR-06).
- Page I/O counts are the primary evidence (DEC-10). Latency is secondary and labelled with the environment.

## Review Focus

1. **Reopening a file with a different configuration** (page size, key/value size, engine). Expected:
   `Open` fails with `ErrBadMeta`, never reads garbage. Test added to Task 9.
2. **Wrong key/value length on `Put`/`Get`/`Delete`.** Expected: `index.ErrKeySize` / `index.ErrValueSize`,
   with the tree unchanged (REQ-IDX-03). Test added to Task 11.
3. **A tiny buffer pool** (8 frames, REQ-TH-02) during splits and merges that pin a whole path. Expected:
   operations succeed, and the pool never runs out because of leaked pins. Test added to Task 13.
4. **Mutating the slice returned by `Get`.** Expected: the stored value doesn't change (REQ-IDX-06). Test added to Task 9.
5. **Inserting an existing key, or deleting a missing key.** Expected: overwrite in place with `Records` unchanged
   (REQ-BT-02); `found = false` with the tree unchanged. Tests added to Tasks 11 and 13.

---

## File structure

| Path | Owner | Responsibility |
|---|---|---|
| `storage/pager/pager.go`, `freelist.go`, `pager_test.go` | AUTHOR | File of fixed pages, Alloc/Free, I/O counters |
| `storage/page/header.go`, `slotted.go`, `meta.go`, `capacity.go` + tests | AUTHOR | Byte-level page codec |
| `storage/bufferpool/pool.go`, `clock.go`, `pool_test.go` | AUTHOR | Frames, Clock eviction, pins, dirty write-back, checksum on I/O |
| `index/index.go`, `registry.go` | CLAUDE | `Index` interface, `Stats`, `IOCounters`, errors, `Open(cfg)` |
| `btree/tree.go`, `options.go`, `node.go`, `search.go`, `insert.go`, `delete.go`, `scan.go`, `bulkload.go`, `check.go` + tests | AUTHOR | The B-tree and its invariant checker |
| `btree/dump.go` | CLAUDE | Level-by-level printing for the REPL |
| `internal/testutil/model.go`, `ops.go`, `differential.go` | CLAUDE | Model (`map` + sorted keys), seeded op sequences, differential runner |
| `bench/config/config.go` | CLAUDE | Run config (SPEC §7.1 subset), validation, `options_hash` |
| `bench/workload/keys.go`, `zipf.go`, `ycsb.go` | CLAUDE | Seeded keys, uniform/Zipf, W1–W7 op mixes |
| `bench/metrics/metrics.go`, `bench/runner/run.go`, `bench/runner/csv.go` | CLAUDE | Phases, counters, histogram, one CSV row per run |
| `cmd/bench`, `cmd/runall`, `cmd/repl` | CLAUDE | Binaries |
| `experiments/rq1.json`, `rq2.json` | CLAUDE | Experiment matrices |
| `analysis/` (`pyproject.toml` at repo root), `docs/report/` | CLAUDE | Charts, decision table, report skeleton, question bank |

---

## Night 1: storage foundations

Theory refresh: fixed-size pages and alignment (already in `research/wonders/page-size.md`), why page 0
holds metadata, and the slotted page layout (SPEC §5.0 Fig. 3).

### Task 1 [AUTHOR]: Pager `Open` with page-size validation

**Files:** Create `storage/pager/pager.go`. Test: `storage/pager/pager_test.go` (already started).

**Interfaces:**
- Produces: `type PageID uint64`; `type Options struct { PageSize int }`;
  `func Open(path string, opts Options) (*Pager, error)`; `func (p *Pager) Close() error`;
  `func (p *Pager) PageSize() int`; `var ErrInvalidPageSize = errors.New("pager: invalid page size")`.

- [ ] **Step 1: Finish `TestOpenRejectsBadPageSize`.** It's table-driven, with one row per reason from
  `research/wonders/page-size.md`:
  ```go
  // rows: zero 0, negative -4096, unaligned 4097, too_small 1024, not_allowed_12288 12288, too_large 32768
  p, err := Open(filepath.Join(t.TempDir(), "t.db"), Options{PageSize: tc.pageSize})
  if !errors.Is(err, ErrInvalidPageSize) { if p != nil { p.Close() }; t.Errorf("size %d: got %v", tc.pageSize, err) }
  ```
  Add `TestOpenAcceptsValidPageSize`: 4096, 8192 and 16384 open with `err == nil`, `p.PageSize() == size`, and `Close() == nil`.
- [ ] **Step 2: Run** `go test ./storage/pager/`. Expected: FAIL to compile, `undefined: Open`.
- [ ] **Step 3: Implement `Open`/`Close`/`PageSize`.** Validate first, then `os.OpenFile(path, O_RDWR|O_CREATE, 0o644)`.
  A **new (empty) file** is truncated to one page, so page 0 exists. An **existing file** whose size isn't a
  multiple of `PageSize` fails with `ErrCorruptFile` (declare it too).
- [ ] **Step 4: Run** `go test ./storage/pager/`. Expected: PASS.
- [ ] **Step 5: Commit** `git add storage/pager && git commit -m "pager: Open validates page size (REQ-PAGER-01)"`

### Task 2 [AUTHOR]: Read/write pages, range checks, I/O counters

**Files:** Modify `storage/pager/pager.go`, `pager_test.go`.

**Interfaces:**
- Produces: `ReadPage(id PageID, dst []byte) error`; `WritePage(id PageID, src []byte) error`;
  `NumPages() uint64`; `FileBytes() int64`; `Sync() error`; `IOStats() IOStats` with
  `type IOStats struct { Reads, Writes, Syncs, BytesRead, BytesWritten uint64 }`;
  `ErrPageOutOfRange`; `ErrBufferSize` (when `len(buf) != PageSize`).

- [ ] **Step 1: Write the tests:**
  - `TestWriteReadRoundTrip` (T-PAGER-01): a new file has `NumPages() == 1`. Write a pattern (`buf[i] = byte(i*7)`) to page 0,
    `Close`, reopen, and read it back: expect `bytes.Equal`. A 4095-byte buffer → `ErrBufferSize`.
  - `TestOutOfRange` (T-PAGER-07, second half): `ReadPage(NumPages())` and `WritePage(NumPages()+5)` return `ErrPageOutOfRange`.
  - `TestIOCounters` (T-PAGER-06): after k = 3 reads, m = 2 writes and 1 `Sync`, expect `Reads == 3`, `Writes == 2`,
    `Syncs == 1`, `BytesRead == 3*PageSize` and `BytesWritten == 2*PageSize`.
- [ ] **Step 2: Run.** Expected: FAIL (undefined methods).
- [ ] **Step 3: Implement.** Use `ReadAt` and `WriteAt` at `int64(id)*PageSize`. On `ReadAt`, an `io.EOF`
  or short read for a page past the file end but `< NumPages()` zero-fills the rest. Only successful calls are counted.
- [ ] **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit** `"pager: read/write pages with I/O counters (REQ-PAGER-01,04,05)"`

### Task 3 [AUTHOR]: `Alloc`, `Free` and the on-disk free list

**Files:** Create `storage/pager/freelist.go`. Modify `pager_test.go`.

**Interfaces:**
- Produces: `Alloc() (PageID, error)`; `Free(id PageID) error`; `FreeList() (head PageID, count uint64)`;
  `RestoreFreeList(head PageID, count uint64)`; `ErrFreeMeta` (when `Free(0)` is called).
- **Free-page format (decided here, owned by the pager):** a freed page is written with byte 0 = `10`
  (`page_type` freelist), and bytes 16–23 (the header's `aux1`) = the next free id, little-endian, 0 = end.
  The rest of the page is zero. The pager never writes page 0. **Persisting `head`/`count` into the meta page is
  the index's job** (Task 9 reads them with `RestoreFreeList` after `Open`, and writes them on `Flush`).

- [ ] **Step 1: Write the tests:**
  - `TestAllocNeverZeroNeverRepeats` (T-PAGER-03): 10,000 `Alloc`s; none returns 0, all are distinct (`map[PageID]bool`),
    and `NumPages() == 10001`.
  - `TestFreeThenAllocReuses` (T-PAGER-04): allocate 20, free 10 of them, then 10 `Alloc`s return exactly those 10 (as a set),
    with `NumPages()` unchanged.
  - `TestFreeListSurvivesReopen` (T-PAGER-05): free 5 pages, take `FreeList()`, `Close`, reopen,
    `RestoreFreeList(head, count)`, and 5 `Alloc`s return the same 5 ids.
  - `TestFreeMetaRejected`: `Free(0)` returns `ErrFreeMeta`.
  - `TestReadNeverWrittenIsZero` (T-PAGER-07, first half): `Alloc` a page and don't write it; `ReadPage` returns all zeros.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.** The free list is a LIFO stack threaded through the pages. `Alloc` pops one (reading the page
  to learn `next`, which counts as a read) or appends (`NumPages()++`). `Free` writes the free-page format and pushes.
- [ ] **Step 4: Run** `go test ./storage/pager/`. Expected: all PASS.
- [ ] **Step 5: Commit** `"pager: alloc and persistent free list (REQ-PAGER-02,03)"`

### Task 4 [AUTHOR]: Page header and slotted cells

**Files:** Create `storage/page/header.go`, `slotted.go`, `slotted_test.go`.

**Interfaces:**
- Produces, all operating on a page buffer `buf []byte`:
  - Constants: `HeaderSize = 40`; types `TypeFree=0, TypeMeta=1, TypeBTreeNode=2, TypeBPTInternal=3, TypeBPTLeaf=4,
    TypeHashDir=5, TypeHashBucket=6, TypeSSTData=7, TypeSSTIndex=8, TypeSSTBloom=9, TypeFreelist=10, TypeOverflow=11`.
  - `Init(buf []byte, typ uint8, id uint64)`: `cell_count=0`, `free_start=40`, `free_end=len(buf)`.
  - `Type`, `IsLeaf`/`SetLeaf`, `CellCount`, `ID`, `Aux1`/`SetAux1`, `Aux2`/`SetAux2`.
  - `Cell(buf []byte, i int) []byte`: a slice into `buf`, not a copy.
  - `InsertCell(buf []byte, i int, cell []byte) error`: shifts slots `i..n-1` right, writes the cell at the low end of the cell area.
  - `DeleteCell(buf []byte, i int)`; `Compact(buf []byte)`; `FreeSpace(buf []byte) int`; `ErrPageFull`.
- **Offsets (SPEC §5.2):** type @0 (u8), flags @1 (bit 0 = leaf), cell_count @2, free_start @4, free_end @6 (u16 each), page_id @8,
  aux1 @16, aux2 @24 (u64), checksum @32 (u32). **Decided here:** reserved bytes 36–37 hold `frag_bytes` (u16),
  the bytes freed by `DeleteCell` and not yet compacted. `FreeSpace = free_end − free_start + frag_bytes`.
  `InsertCell` needs `len(cell) + 2 ≤ FreeSpace`, and calls `Compact` first when the contiguous gap is too small.

- [ ] **Step 1: Write the tests:**
  - `TestInitHeader`: after `Init(buf, TypeBTreeNode, 57)` with a 4096-byte buffer, expect `Type == 2`, `ID == 57`, `CellCount == 0`,
    and `FreeSpace == 4056`.
  - `TestInsertKeepsSlotOrder` (T-PAGE-02): insert cells "b", "d" at 0 and 1, then "a" at 0 and "c" at 2. Reading `Cell(0..3)` gives a, b, c, d.
  - `TestDeleteAndCompact` (T-PAGE-03): delete the middle cell; the remaining order is intact. `Compact` leaves the contents unchanged
    and `free_end − free_start` equals `FreeSpace`.
  - `TestPageFull` (T-PAGE-04): 124-byte cells into a 4096-byte page: exactly 32 fit (4056 / 126), and the 33rd returns `ErrPageFull`.
  - `TestRandomInsertDeleteMatchesModel`: 1,000 random insert/delete ops against a `[][]byte` model; the slot order matches after each op.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** with `binary.LittleEndian` and `copy` for the slot shifts.
- [ ] **Step 4: Run** `go test ./storage/page/`. Expected: PASS.
- [ ] **Step 5: Commit** `"page: header and slotted cells (REQ-PAGE-01..03)"`

### Task 5 [AUTHOR]: Checksum, meta page, capacity formulas

**Files:** Create `storage/page/meta.go`, `capacity.go`, `meta_test.go`, `capacity_test.go`.

**Interfaces:**
- Produces:
  - `SetChecksum(buf []byte)` and `VerifyChecksum(buf []byte) error` (`ErrChecksum`): CRC32C (`crc32.MakeTable(crc32.Castagnoli)`)
    over the whole page with bytes 32–35 treated as zero.
  - `type Meta struct { Engine uint8; PageSize uint32; KeySize, ValueSize uint16; RootPage uint64; Height uint32;
    RecordCount, FreelistHead, FreelistCount uint64; OptionsHash [32]byte }`.
  - `EncodeMeta(buf []byte, m Meta)`: header type 1, page_id 0, `magic "BTDB"` @40, `format_version 1` @44,
    plus the offsets of SPEC §5.2. Then `SetChecksum`.
  - `DecodeMeta(buf []byte) (Meta, error)`: `ErrBadMeta` for a wrong magic or version; `ErrChecksum` is wrapped through.
  - `const EngineBTree = 1`.
  - `BTreeMaxKeys(pageSize, keySize, valueSize int) int`; `MinDegree(maxKeys int) int`;
    `BPlusInternalMaxKeys(pageSize, keySize int) int`; `BPlusLeafMaxKeys(pageSize, keySize, valueSize int) int`.

- [ ] **Step 1: Write the tests:**
  - `TestChecksumDetectsBitFlip` (T-PAGE-05): flipping any one bit in a page with a checksum makes `VerifyChecksum` return `ErrChecksum`.
    Test bits 0, 33 and 4095·8+7.
  - `TestMetaRoundTrip` (T-PAGE-07): encode, decode, and the result equals the input. Changing one byte of the magic then calling `SetChecksum` → `ErrBadMeta`.
  - `TestCapacity` (T-PAGE-06): for (4096, 16, 100), `BTreeMaxKeys == 32` and `MinDegree(32) == 16`;
    `BPlusInternalMaxKeys(4096, 16) == 156`; `BPlusLeafMaxKeys(4096, 16, 100) == 34`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./storage/...`. Expected: PASS.
- [ ] **Step 5: Commit** `"page: checksum, meta page, capacity (REQ-PAGE-04..06)"`

### Task 6 [CLAUDE]: Workload generator

**Files:** Create `bench/workload/keys.go`, `zipf.go`, `ycsb.go`, `workload_test.go`.

**Interfaces:**
- Produces: `Key(i uint64, keySize int) []byte` (the u64 big-endian in the last 8 bytes, zero-padded in front);
  `Value(rng *rand.Rand, valueSize int) []byte`; `type OpKind uint8` (`OpGet, OpUpdate, OpInsert, OpDelete, OpScan`);
  `type Op struct { Kind OpKind; Key []byte; Value []byte; ScanLen int }`;
  `NewGenerator(id string, dist string, theta float64, nExisting uint64, keySize, valueSize int, seed uint64) (*Generator, error)`;
  `(*Generator) Next() Op`; `LoadKeys(order string, n uint64, seed uint64) func() (uint64, bool)` (`order` is `sequential` or `random`).
- W1–W7 mixes as in SPEC §6.1. W7 deletes only live keys: the generator keeps a slice of live ids with swap-remove.
  Zipf uses YCSB's scrambled zipfian (θ = 0.99, ranks hashed with FNV-1a).

- [ ] **Step 1: Write the tests:** `TestDeterministic` (T-WL-01: same seed gives the same op sequence),
  `TestKeyOrderMatchesInt` (`bytes.Compare(Key(255), Key(256)) < 0`), `TestMixRatios` (T-WL-03: within ±0.5% over 10⁶ ops),
  `TestZipfSkew` (the top 1% of keys get ≥ 10× their uniform share), `TestW7DeletesLiveKeysOnly`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit** `"bench/workload: seeded keys, zipf, W1-W7 (REQ-WL-01..04)"`

### Task 7 [CLAUDE]: `index` interface and run config

**Files:** Create `index/index.go`, `index/registry.go`, `bench/config/config.go`, `bench/config/config_test.go`.

**Interfaces:**
- Produces:
  - `index.Index`: the SPEC §5.4 methods **plus `IO() IOCounters`**, with
    `type IOCounters struct { Reads, Writes, Syncs, BytesRead, BytesWritten, Fetches, Hits, Misses, Evictions, DirtyWritebacks uint64 }`.
  - `index.Stats` exactly as in SPEC §5.4. `ErrNotSupported`, `ErrKeySize`, `ErrValueSize`.
  - `index.Register(engine string, open func(path string, cfg config.Run) (Index, error))`;
    `index.Open(path string, cfg config.Run) (Index, error)`, which returns an error for an unknown engine (REQ-IDX-05).
  - `config.Run`: SPEC §7.1 without `env`, with `data.load_order` (`sequential|random`, default `random`) and
    `storage.max_keys` (tests and demo only; 0 = formula). `config.Load(path string) (Run, error)`; `(Run) Validate() error`
    (REQ-CFG-01, naming the bad field); `(Run) OptionsHash() [32]byte` (SHA-256 of the canonical JSON of `options`, REQ-CFG-02);
    `storage.pool_frames ≥ 8`.

- [ ] **Step 1: Write the tests:** `TestValidateRejects` (each invalid field is named in the error), `TestOptionsHashStable`
  (key order in the JSON doesn't change the hash), `TestOpenUnknownEngine`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit** `"index interface, registry, run config (REQ-IDX-05, REQ-CFG-01..02)"`

---

## Night 2: buffer pool, search, insert

Theory refresh: why caching the top levels makes lookups cheap, pinning, search cost Θ(h) pages and O(t·h) CPU (slide 18),
the height theorem (slides 13–14, A3), and the one-pass split (slides 20–28).

### Task 8 [AUTHOR]: Buffer pool with Clock

**Files:** Create `storage/bufferpool/pool.go`, `clock.go`, `pool_test.go`.

**Interfaces:**
- Consumes: `*pager.Pager` (Tasks 1–3); `page.SetChecksum`/`VerifyChecksum` (Task 5).
- Produces: `type Frame struct { ID pager.PageID; Data []byte /* unexported: pin, dirty, ref */ }`;
  `func New(p *pager.Pager, frames int) (*Pool, error)` (frames < 3 → error); `Fetch`, `NewPage`, `Unpin`, `FlushAll`,
  `FreePage` and `Stats() PoolStats` as in SPEC §5.3; `PinnedFrames() int`; `ErrNoFreeFrame`.
- **Decided here:** the pool calls `page.SetChecksum` before every write-back and `page.VerifyChecksum` after every miss read.
  `NewPage` returns a zeroed, pinned, dirty frame. `FreePage` drops the frame (it must be unpinned) and calls `pager.Free`.

- [ ] **Step 1: Write the tests:**
  - `TestHitDoesNotAllocate` (T-BP-01): `testing.AllocsPerRun(100, fetch+unpin of a cached page) == 0`.
  - `TestClockVictim` (T-BP-02): 3 frames; fetch 1, 2, 3 (unpin each), fetch 1 again, then fetch 4. The victim is page 2
    (page 1's reference bit protected it). Assert with `Misses`, and re-fetch 2 → miss.
  - `TestNeverEvictPinned` (T-BP-03): pin 3 of 3 frames; `Fetch(4)` returns `ErrNoFreeFrame`.
  - `TestDirtyWriteBack` (T-BP-04): modify a page, `Unpin(dirty=true)`, force eviction; `pager.ReadPage` shows the new bytes.
  - `TestStatsAddUp` (T-BP-05): `Hits + Misses == Fetches`, and `Misses` equals the increase in `pager.IOStats().Reads`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.** Allocate one arena `make([]byte, frames*pageSize)` and slice the frames from it. Use a `map[PageID]int` frame table
  and a clock hand that skips pinned frames and clears reference bits.
- [ ] **Step 4: Run** `go test ./storage/...`. Expected: PASS.
- [ ] **Step 5: Commit** `"bufferpool: clock, pins, dirty write-back (REQ-BP-01..05)"`

### Task 9 [AUTHOR]: B-tree `Open`/`Close` (B-TREE-CREATE), node access, `Get` (B-TREE-SEARCH)

**Files:** Create `btree/options.go`, `tree.go`, `node.go`, `search.go`, `tree_test.go`, `helpers_test.go`.

**Interfaces:**
- Consumes: pool (Task 8), page codec (Tasks 4–5), `index` and `config` (Task 7).
- Produces:
  - `type TreeOptions struct { SplitTiming SplitTiming; SplitRatio SplitRatio; Overflow Overflow; Delete DeletePolicy;
    NodeSearch NodeSearch; MaxKeys int }`. **The zero value of every enum is the lecture default**:
    `SplitPreemptive` (default) | `SplitOnOverflow`; `Even5050` | `Skewed9010`; `SplitNow` | `RedistributeFirst`;
    `DeletePreemptive` (default) | `DeleteFixUnderflow` | `DeleteLazy`; `Binary` | `Linear`. `MaxKeys` = 0 uses the formula;
    tests set 3 (t = 2) or 5 (t = 3, as in the lecture's examples).
  - `type Options struct { PageSize, KeySize, ValueSize, PoolFrames int; Tree TreeOptions }`.
  - `func Open(path string, opts Options) (*Tree, error)`. A **new file follows `B-TREE-CREATE`** (lecture slide 19): it allocates one page,
    initialises it as an empty **leaf root** (`n = 0`), writes it, then writes the meta page with `root_page` = that page and `height` = 1.
    An existing file decodes the meta, returns `page.ErrBadMeta` (wrapped) on a page size, key or value size, or engine mismatch,
    and calls `pager.RestoreFreeList`.
  - `(*Tree) Get(key []byte) ([]byte, bool, error)` returns a **copy** (REQ-IDX-06). `(*Tree) Close() error` flushes first.
  - `init()` registers `"btree"` with `index.Register`, mapping `config.Run` → `Options`.
  - Cell layout (SPEC §5.0 Fig. 3): `child u64 (LE) | key | value`. `aux1` = rightmost child. Leaf ⇔ flags bit 0.
  - Test helpers (`helpers_test.go`), used by Tasks 10, 11, 13 and 18–20:
    `letterKey(s string) []byte` (the letters, then zero padding up to `KeySize`, so byte order = alphabetical order);
    `buildTree(t *testing.T, tr *Tree, levels [][]string)`, which writes a tree given level by level, each node as a space-separated string
    (e.g. `{{"G M P X"}, {"A C D E", "J K", "N O", "R S T U V", "Y Z"}}`), and points the meta at its root;
    `levels(t *testing.T, tr *Tree) [][]string`, which reads the tree back in the same format.

- [ ] **Step 1: Write the tests:**
  - `TestCreateEmptyRootLeaf`: a new tree has `Stats().Height == 1`, its root page is a leaf with 0 keys, and `Get` returns `found == false`.
  - `TestHelpersRoundTrip`: `levels(buildTree(x)) == x` for the lecture's slide 30 tree (t = 3).
  - `TestSearchStopsEarly` (T-BT-01, lecture slide 17): on the slide 30 tree, `Get(M)` (in the root) needs exactly **1 fetch**
    (`IO().Fetches` delta), `Get(K)` needs 2, and `Get(H)` returns not found after 2 fetches.
  - `TestReopenWrongConfig` (Review Focus 1): create with 4096/16/100, close, reopen with value size 500 → `errors.Is(err, page.ErrBadMeta)`.
  - `TestGetReturnsCopy` (Review Focus 4): mutating the returned slice and calling `Get` again gives the original value.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement `Get`** following `B-TREE-SEARCH` (slide 17), as a loop instead of recursion: fetch, search in the node
  (binary over slots by default), return on a hit, return not found at a leaf, otherwise descend into `c_i` and unpin the parent.
- [ ] **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit** `"btree: create, meta, search (REQ-BT-01, REQ-IDX-06)"`

### Task 10 [AUTHOR]: Invariant checker

**Files:** Create `btree/check.go`, `check_test.go`.

**Interfaces:**
- Produces: `(*Tree) Check() error`, verifying the 5 invariants of SPEC §5.5 plus `pool.PinnedFrames() == 0`.
  It relaxes invariant 2 for the rightmost node of each level when `SplitRatio == Skewed9010`, and to "≥ 1 key" when `Delete == DeleteLazy`.
  Errors name the invariant and the page id (e.g. `ErrInvariant` wrapped as `"inv 4: leaf depth 3 != 2 at page 17"`).

- [ ] **Step 1: Write the tests** (T-CHK-04): on trees built with `buildTree` (Task 9), break one invariant each and expect `Check` to report it:
  unsorted keys; a non-root node below t − 1 keys; leaves at different depths; a child referenced twice. A valid tree → `nil`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** a recursive walk carrying (depth, lower bound, upper bound) and a visited set.
- [ ] **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit** `"btree: invariant checker (REQ-CHK-01,04,05)"`

### Task 11 [AUTHOR]: `Put`, the lecture's one-pass insert (B-TREE-INSERT, SPLIT-CHILD, INSERT-NONFULL)

**Files:** Create `btree/insert.go`, `insert_test.go`.

**Interfaces:**
- Produces: `(*Tree) Put(key, value []byte) error` (an existing key gets its value overwritten in place); `Stats().Splits` counts splits;
  `Stats().Height` and the meta height go up by 1 when the root splits.
- The algorithm is lecture slides 20–28. A node is **full** at 2t − 1 keys. Its **median** is key t. `SPLIT-CHILD` leaves t − 1 keys in y,
  moves keys t+1..2t−1 (and children t+1..2t) to the new node z, and lifts key t into the parent x. `INSERT` splits a full root first:
  a new root s, `c₁[s] = r`, `SPLIT-CHILD(s, 1)`. `INSERT-NONFULL` splits any full child **before** descending into it. A split always works
  on a node of exactly 2t − 1 keys, which always fits in its page, so no scratch buffer is needed.
- Overwrite check: before any split, a lookup decides whether the key exists (REQ-BT-02). If it does, its value is overwritten
  in place and no split happens.

- [ ] **Step 1: Write the tests:**
  - `TestInsertLectureExample` (T-BT-02/06, lecture slides 30–33, `MaxKeys: 5` so t = 3): `buildTree` the slide 30 tree
    `{{"G M P X"}, {"A C D E", "J K", "N O", "R S T U V", "Y Z"}}`, then insert and assert `levels` after each step:
    - `B` → `{{"G M P X"}, {"A B C D E", "J K", "N O", "R S T U V", "Y Z"}}` (no split)
    - `Q` → `{{"G M P T X"}, {"A B C D E", "J K", "N O", "Q R S", "U V", "Y Z"}}` (leaf split, T goes up)
    - `L` → `{{"P"}, {"G M", "T X"}, {"A B C D E", "J K L", "N O", "Q R S", "U V", "Y Z"}}` (root split, the height grows to 3)
    - `F` → `{{"P"}, {"C G M", "T X"}, {"A B", "D E F", "J K L", "N O", "Q R S", "U V", "Y Z"}}`

    Also check the cumulative `Splits` = 0, 1, 2, 3 (the root split counts once), `Height` = 2, 2, 3, 3, and `Check() == nil` after each step.
  - `TestInsertSpecPageNumbers` (SPEC §5.0 A6, `MaxKeys: 3`, t = 2): inserting 10, 20, 30, 40, 50, 60 into an empty tree gives the
    page-numbered shapes shown there (root p2 [20 40] over p1 [10], p3 [30], p4 [50 60]).
  - `TestInsertRandom100k`: 100,000 random keys (seeded) → all found; `Check() == nil`; with L = `Height`,
    `⌈log_{2t}(n+1)⌉ ≤ L ≤ ⌊log_t((n+1)/2)⌋ + 1`. That is the lecture's theorem h ≤ log_t((n+1)/2) with h = L − 1 (REQ-BT-05).
  - `TestOverwrite` (Review Focus 5): `Put` the same key twice → the second value is returned, and `Stats().Records` is unchanged.
  - `TestWrongSizes` (Review Focus 2): a 15-byte key → `index.ErrKeySize`; a wrong value length → `index.ErrValueSize`; `Records` unchanged.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** `splitChild(parent, i)`, `insertNonFull(node, k, v)` and `Put`, following slides 22–28. The recursion
  becomes a loop: the current node is pinned, its child is fetched, it is split if full, and the parent is unpinned.
- [ ] **Step 4: Run** `go test ./btree/`. Expected: PASS.
- [ ] **Step 5: Commit** `"btree: one-pass insert with split-child (REQ-BT-02,05,06)"`

### Task 12 [CLAUDE]: Differential test harness

**Files:** Create `internal/testutil/model.go`, `ops.go`, `differential.go`, `differential_test.go`; `tests/differential_test.go`.

**Interfaces:**
- Produces: `RunDifferential(t *testing.T, open func(t *testing.T) index.Index, seed uint64, nOps int, mix Mix)`, which applies seeded
  Put/Get/Delete/Scan to the index and to the model, and compares every result. It calls `Check()` every 1,000 ops. On a mismatch it prints
  the seed, op number and a shortened sequence (REQ-TH-05). `type Mix struct{ Put, Get, Delete, Scan int }`.
- Self-test: the harness passes against a trivial `map`-backed `index.Index`.
- Steps: test (red) → implement → green → commit `"testutil: differential harness (REQ-TH-01,05)"`.

---

## Night 3: delete, scan, durability

Theory refresh: why the lecture keeps ≥ t keys on the way down (slide 34), the delete cases 1, 2a–c and 3a–b (slides 35–43), in-order scan with a stack (A8).

### Task 13 [AUTHOR]: `Delete`, the lecture's one-pass delete (B-TREE-DELETE)

**Files:** Create `btree/delete.go`, `delete_test.go`.

**Interfaces:**
- Produces: `(*Tree) Delete(key []byte) (bool, error)`; `Stats().Merges` and `Borrows` are counted; a merged-away node's page goes to
  `pool.FreePage`; when the root ends up with 0 keys and one child, that child becomes the root and the height drops by 1.
- The algorithm is lecture slides 34–43. Every recursive call lands on a node with ≥ t keys (except the root):
  - **case 1:** the key is in a leaf, so remove it;
  - **case 2a:** the key is in an internal node and the child before it has ≥ t keys, so the **predecessor** replaces it, then delete the predecessor;
  - **case 2b:** otherwise, if the child after it has ≥ t keys, use the **successor**;
  - **case 2c:** both children have t − 1 keys, so merge child + key + child, free the right page, and recurse into the merged node;
  - **case 3a:** the child to descend into has t − 1 keys but a sibling has ≥ t, so borrow through the parent;
  - **case 3b:** the child and its siblings all have t − 1 keys, so merge with a sibling.

- [ ] **Step 1: Write the tests:**
  - `TestDeleteLectureExample` (T-BT-03a..e, lecture slides 45–49, `MaxKeys: 5` so t = 3): start from the final tree of
    `TestInsertLectureExample` (`buildTree` it), then delete and assert `levels` and `Check() == nil` after each step:
    - `F` (case 1) → `{{"P"}, {"C G M", "T X"}, {"A B", "D E", "J K L", "N O", "Q R S", "U V", "Y Z"}}`
    - `M` (case 2a) → `{{"P"}, {"C G L", "T X"}, {"A B", "D E", "J K", "N O", "Q R S", "U V", "Y Z"}}`
    - `G` (case 2c) → `{{"P"}, {"C L", "T X"}, {"A B", "D E J K", "N O", "Q R S", "U V", "Y Z"}}`, and the free-list count goes up by 1
    - `D` (case 3b, the root shrinks) → `{{"C L P T X"}, {"A B", "E J K", "N O", "Q R S", "U V", "Y Z"}}`, with `Height` down to 2
    - `B` (case 3a) → `{{"E L P T X"}, {"A C", "J K", "N O", "Q R S", "U V", "Y Z"}}`
  - `TestDeleteSuccessorCase2b`: on `{{"C L"}, {"A B", "D E F", "M N"}}` with t = 3, deleting `C` (the left child has t − 1 keys, the right
    has t) puts the successor `D` in its place: `{{"D L"}, {"A B", "E F", "M N"}}`.
  - `TestDeleteMissing` (Review Focus 5): `found == false` and `levels` are unchanged.
  - `TestTinyPool` (Review Focus 3): `PoolFrames: 8`, 20,000 mixed insert/delete ops, no error, `Check() == nil`.
  - A differential run (Task 12): 1M ops, mix Put 50 / Get 30 / Delete 20.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** `deleteFrom(node, k)` plus the helpers `borrowFromLeft`, `borrowFromRight` and `merge(parent, i)`.
  The root-shrink check runs after every merge at the root.
- [ ] **Step 4: Run** `go test ./btree/ ./tests/`. Expected: PASS.
- [ ] **Step 5: Commit** `"btree: one-pass delete, cases 1/2a-c/3a-b (REQ-BT-03)"`

### Task 14 [AUTHOR]: `Scan`

**Files:** Create `btree/scan.go`, `scan_test.go`.

**Interfaces:**
- Produces: `(*Tree) Scan(start, end []byte, fn func(k, v []byte) bool) error` over `[start, end)`, ascending; `end == nil` means to the end;
  `fn` returning false stops it. It uses an explicit stack, no recursion.

- [ ] **Step 1: Write the tests** (T-BT-04): the scan matches the sorted model over random ranges; early stop works;
  the peak pinned frames during the scan is ≤ Height + 1 (track `PinnedFrames()` inside `fn`). Enable Scan in the differential mix.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit** `"btree: in-order scan (REQ-BT-04)"`

### Task 15 [AUTHOR]: `Flush`, `Stats`, `IO`, and reopen

**Files:** Modify `btree/tree.go`. Test: `tests/reopen_test.go`.

**Interfaces:**
- Produces: `Flush()` = `pool.FlushAll` → write the meta (root, height, record count, free list head/count, options hash) → `pager.Sync`.
  `Stats()` fills `index.Stats`. **Decided here:** `FillFactor = Records / (DataPages × (2t − 1))`, the key-slot fill that SPEC §5.0 A9 compares against.
  This differs from §5.4's byte definition by a constant factor; the report notes it. `Pages`/`DataPages` = `NumPages − 1 − freelist count`.
  `IO()` merges the pager and pool counters.

- [ ] **Step 1: Write the test** (T-TH-04): load 100,000 records, Flush, Close, reopen, and everything equals the model; then insert more after reopening
  and `Check() == nil`. Also `TestFillFactorSequential`: 100,000 ascending inserts give `FillFactor` in [0.45, 0.60].
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `"btree: flush, stats, reopen (REQ-IDX-04)"`

### Task 16 [CLAUDE]: `cmd/bench` and CSV output

**Files:** Create `bench/metrics/metrics.go`, `bench/runner/run.go`, `bench/runner/csv.go`, `cmd/bench/main.go` + tests.

**Interfaces:**
- Consumes: `index.Open`, `config.Run`, `workload`.
- Produces: `bin/bench -config runs/<id>.json -out results/`. The phases follow REQ-BENCH-06: load (in `load_order`, or W1/W2 insert N keys as the measured phase)
  → Flush → Close → optional `-drop-caches` (`sudo -n tee /proc/sys/vm/drop_caches`; on failure it records `sanity_notes=os_cache_not_dropped`) → reopen
  → measure → Flush. Counters are snapshotted before and after (REQ-BENCH-01), latency goes into HdrHistogram (REQ-BENCH-03), and
  `Flush()` runs every `batch_ops` writes (REQ-BENCH-07). It appends **one row with the full SPEC §7.2 header**; deferred columns are left empty, and the row is written to a temp file then appended (REQ-BENCH-04).
  Sanity (REQ-BENCH-05): for W3 cold runs, `page_reads/op ≤ height`, and `hits + misses == fetches`.
- Steps: test with a 10,000-record run (T-BENCH-01, 05: known counts, valid CSV) → implement → green → commit `"bench: single-run harness and CSV"`.

---

## Night 4: RQ2 variants

Theory refresh: why 90/10 helps sequential keys (A9), the lecture's one-pass algorithms vs the bottom-up ones (and why many databases split bottom-up), why lazy delete breaks the A3 bound.
**Every variant task has the same shape:** (1) the variant's REQ test plus a differential run with that option (Task 12), (2) red, (3) implement behind the
option switch, (4) green with all earlier tests still passing, (5) commit `"btree: <variant> (REQ-BT-xx)"`. They're listed in the design's priority order.

### Task 17 [AUTHOR]: `SplitRatio = Skewed9010` (REQ-BT-11)
Test (T-BT-11): 1,000,000 ascending inserts give `FillFactor ≥ 0.85`, and `Check()` (relaxed) is clean. The rule: when the new key is greater than every key of the rightmost node
at that level, the left node keeps `⌈0.9 · 2t⌉` entries, capped at 2t − 1; otherwise the split is 50/50.

### Task 18 [AUTHOR]: `SplitTiming = SplitOnOverflow`, bottom-up insert (REQ-BT-10)
The algorithm (SPEC §5.0 A6): descend while recording a path stack `[]pathEntry{id, index}`, insert into the leaf, and split upward while a node
has more than 2t − 1 keys. **Decided here:** the 2t entries of an overflowing node are gathered in a **scratch slice of cells** in memory, not in the page,
because when K is odd (e.g. K = 129 at 16 KB), 2t entries don't fit in one page. Which side gets the extra key is the author's choice; record it in a comment.
Test (T-BT-10): with `MaxKeys: 3`, insert 10…60 and assert the shapes for the author's choice. On the same 100,000-key random sequence,
`Splits(SplitOnOverflow) ≤ Splits(SplitPreemptive)`, because the bottom-up version never splits a node that didn't need it.

### Task 19 [AUTHOR]: `Delete = DeleteLazy` (REQ-BT-14)
Test (T-BT-14): after 50% insert / 50% delete, the relaxed `Check()` is clean, all leaves are at the same depth, an empty node is removed from its parent, and its page is freed.

### Task 20 [AUTHOR]: `Delete = DeleteFixUnderflow`, bottom-up delete (REQ-BT-13)
The algorithm (SPEC §5.0 A7): find the key, replace it with its predecessor if it's in an internal node, remove it from the leaf, then walk back up the path stack
fixing underflow (fewer than t − 1 keys) by borrowing from a sibling or merging; the root shrinks when it empties.
Test (T-BT-13): the SPEC §5.0 A7 example with `MaxKeys: 3` (delete 30 → borrow, writes p3, p4, p2; delete 10 → merge, p3 freed) gives exactly those shapes.
On the same mixed sequence, `Merges + Borrows` for this variant ≤ the lecture default's, because it only fixes nodes that actually underflow.

### Task 21 [AUTHOR]: Bulk-load (REQ-BT-07)
Produces `(*Tree) BulkLoad(next func() (k, v []byte, ok bool), fill float64) error`, which requires an empty tree; unsorted input → `ErrNotSorted`.
Test (T-BT-07): 1M sorted keys at fill 0.9 give a clean `Check()` and `FillFactor` in [0.88, 0.92].

### Task 22 [AUTHOR, or CLAUDE as backstop]: `Overflow = RedistributeFirst` (REQ-BT-12)
Test (T-BT-12): 200,000 random inserts give `Redistributions > 0` and `FillFactor` above the default run with the same seed.

### Task 23 [AUTHOR, or CLAUDE as backstop]: `NodeSearch = Linear` (REQ-BT-15)
Test (T-BT-15): a differential run between Binary and Linear on the same sequence gives identical results. Also run the T-TH-05 matrix: a differential run for every
valid `TreeOptions` combination at 20,000 ops each (REQ-BT-16).

### Task 24 [CLAUDE]: `cmd/runall` and experiment matrices
**Files:** `cmd/runall/main.go`, `experiments/rq1.json`, `experiments/rq2.json`.
Produces `bin/runall -spec experiments/rq1.json -results results/`, which expands the matrix (REQ-ENV-01: a 4 × 7 × 2 × 5 spec yields 280 configs with deterministic names),
shuffles the run order by the batch seed (REQ-ENV-02), skips run_ids already in `runs.csv` (REQ-ENV-03), and runs each config as its own `bin/bench` process (REQ-ENV-04).
Matrices follow design §7. **RQ1:** N ∈ {10⁴, 10⁵, 10⁶, 10⁷} × page ∈ {4096, 8192, 16384} × W1/W2 (insert order) plus W3 × load order, 3 reps;
value 16/100/500 and key 8/16/64 at N = 10⁶ (key size tests lecture slide 6). **RQ2:** W1, W2, W3, W5, W7 × uniform/Zipf × one option changed at a time around the default, N = 10⁶, 3 reps; plus one config run 5× as the noise floor.
Test: expansion count and resume skip. Commit `"runall: matrix expansion, resume"`.

### Task 25 [CLAUDE]: REPL demo
**Files:** `cmd/repl/main.go`, `btree/dump.go`.
Produces `bin/repl -file demo.db [-page-size 4096] [-max-keys 3] [-value-size 16]` with the commands `put k v`, `get k`, `del k`, `scan a b`, `tree`, `stats`, `io`,
`fill n` (insert n random keys), `lecture` (load the lecture's slide 30 tree with t = 3) and `quit`. After each command it prints the I/O delta (fetches, reads, writes). `tree` prints each level with its page ids,
keys (with t = 2) or key count, and fill. Test: a scripted session through stdin gives the expected output. Commit `"repl: interactive demo"`.

### Task 26 [CLAUDE]: Charts and decision table
**Files:** `pyproject.toml`, `analysis/load.py`, `analysis/theory.py`, `analysis/plots.py`, `analysis/decision_table.py`, `analysis/tests/`.
Produces figures in `docs/report/figures/`:
- height vs N, with the A3 bounds;
- reads per cold lookup vs N, against L;
- fill by insert order and split ratio, against 50% / 69% / 90%;
- splits per insert, against 1/(t − 1);
- RQ2 bars per workload, with the median and a 95% bootstrap CI (seed fixed, REQ-ANA-01).

`decision_table.py` applies the SPEC §6.4 rule (lowest median (reads + writes)/op, throughput as the tie-break if the gap is under 5%) and writes `docs/report/decision-table.md`.
Tests: `theory.py` values equal the Task 5 capacities, and selection on a synthetic CSV gives the known winner (T-ANA-02, 06). Commit `"analysis: charts and decision table"`.

---

## Night 5: run, write, rehearse

### Task 27 [AUTHOR runs, CLAUDE watches]: Run the experiments
- [ ] `go build -o bin/ ./cmd/...`. Run `bin/runall` on `rq1.json` first, then `rq2.json`, on AC power with heavy Windows apps closed.
  If the 10⁷ rows take more than about 10 minutes each, stop them and record the cap in the report.
- [ ] `uv run python -m analysis.plots && uv run python -m analysis.decision_table`. Expected: all figures plus `decision-table.md`.
- [ ] Every row has `sanity_ok == true`, or its note is explained.
- [ ] Fill in the Result column of P1–P3 in `research/wonders/page-size.md`.
- [ ] Commit the figures, the decision table and the wonder update. `results/` stays ignored, but `results/runs.csv` is copied to `docs/report/data/runs.csv` for reproducibility.

### Task 28 [CLAUDE skeleton, AUTHOR content]: Report
**Files:** `docs/report/bao-cao.md` (Vietnamese).
The skeleton follows design §9 (parts I–IV with every sub-heading of the teacher's template) with the figures embedded. The author writes the analysis paragraphs.
Export to PDF: `pandoc docs/report/bao-cao.md -o docs/report/bao-cao.pdf` (or VS Code's Markdown PDF). Expected: a printable PDF with every figure.

### Task 29 [CLAUDE]: Question bank
**Files:** `docs/report/question-bank.md`. 25–40 likely exam questions (theory, design choices, results, limitations), each linked to the file/function
and the wonder note that answers it. The author self-quizzes and records the weak spots as new wonders.

### Task 30 [AUTHOR]: Demo rehearsal
Script: start `bin/repl -max-keys 5` and run `lecture`. Then replay the lecture's examples: insert B, Q, L, F (slides 30–33: leaf split, root split),
and delete F, M, G, D, B (slides 45–49: every delete case, including the root shrink), showing the page numbers and I/O after each step. Finally run `fill 100000`
with `-max-keys 0` to show the real height and reads per lookup vs the bound. It must run end to end in under 5 minutes.
