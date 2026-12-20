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

Theory refresh: why caching the top levels makes lookups cheap, pinning, search cost O(log_t n),
the height bounds (A3), and split on overflow (A6).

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

### Task 9 [AUTHOR]: B-tree `Open`/`Close`, node access, `Get`

**Files:** Create `btree/options.go`, `tree.go`, `node.go`, `search.go`, `tree_test.go`.

**Interfaces:**
- Consumes: pool (Task 8), page codec (Tasks 4–5), `index` and `config` (Task 7).
- Produces:
  - `type TreeOptions struct { SplitTiming SplitTiming; SplitRatio SplitRatio; Overflow Overflow; Delete DeletePolicy;
    NodeSearch NodeSearch; MaxKeys int }`, with enums named as in SPEC §5.5 (`OnOverflow`, `SplitPreemptive`, `Even5050`, `Skewed9010`,
    `SplitNow`, `RedistributeFirst`, `FixUnderflow`, `DeletePreemptive`, `Lazy`, `Binary`, `Linear`). `MaxKeys` = 0 uses the formula;
    tests set 3 (t = 2) or 5 (t = 3).
  - `type Options struct { PageSize, KeySize, ValueSize, PoolFrames int; Tree TreeOptions }`.
  - `func Open(path string, opts Options) (*Tree, error)`. A new file writes the meta page (root 0 = empty, height 0).
    An existing file decodes the meta, returns `page.ErrBadMeta` (wrapped) on a page size, key or value size, or engine mismatch,
    and calls `pager.RestoreFreeList`.
  - `(*Tree) Get(key []byte) ([]byte, bool, error)` returns a **copy** (REQ-IDX-06). `(*Tree) Close() error` flushes first.
  - `init()` registers `"btree"` with `index.Register`, mapping `config.Run` → `Options`.
  - Cell layout (SPEC §5.0 Fig. 3): `child u64 (LE) | key | value`. `aux1` = rightmost child. Leaf ⇔ flags bit 0.
- **Spec update in this task (SPEC §0.2 rule 6):** in `research/SPEC.md`, REQ-TH-02, replace "page 512 B" with "`TreeOptions.MaxKeys`
  = 3 or 5 (page size stays ∈ {4096, 8192, 16384})". Commit it separately.

- [ ] **Step 1: Write the tests:**
  - `TestEmptyTreeGet`: `Get` on a new tree returns `found == false`.
  - `TestHandBuiltTwoLevelSearch` (T-BT-01): build a root [20] with leaves [10] and [30, 40] directly through the pool and codec,
    then point the meta's root at it. `Get(30)` finds it; `Get(25)` doesn't. A key in the root needs exactly **1 fetch** (`IO().Fetches` delta == 1),
    and a key in a leaf needs 2.
  - `TestReopenWrongConfig` (Review Focus 1): create with 4096/16/100, close, reopen with value size 500 → `errors.Is(err, page.ErrBadMeta)`.
  - `TestGetReturnsCopy` (Review Focus 4): mutating the returned slice and calling `Get` again gives the original value.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement `Get`** as the loop from SPEC §5.0 A5: fetch, search in the node (binary over slots), descend, unpin.
- [ ] **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit** `"btree: open, meta, search (REQ-BT-01, REQ-IDX-06)"`

### Task 10 [AUTHOR]: Invariant checker

**Files:** Create `btree/check.go`, `check_test.go`.

**Interfaces:**
- Produces: `(*Tree) Check() error`, verifying the 5 invariants of SPEC §5.5 plus `pool.PinnedFrames() == 0`.
  It relaxes invariant 2 for the rightmost node of each level when `SplitRatio == Skewed9010`, and to "≥ 1 key" when `Delete == Lazy`.
  Errors name the invariant and the page id (e.g. `ErrInvariant` wrapped as `"inv 4: leaf depth 3 != 2 at page 17"`).

- [ ] **Step 1: Write the tests** (T-CHK-04): on hand-built trees (as in Task 9), break one invariant each and expect `Check` to report it:
  unsorted keys; a non-root node below t − 1 keys; leaves at different depths; a child referenced twice. A valid tree → `nil`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** a recursive walk carrying (depth, lower bound, upper bound) and a visited set.
- [ ] **Step 4: Run.** Expected: PASS.
- [ ] **Step 5: Commit** `"btree: invariant checker (REQ-CHK-01,04,05)"`

### Task 11 [AUTHOR]: `Put` with split on overflow (50/50)

**Files:** Create `btree/insert.go`, `insert_test.go`.

**Interfaces:**
- Produces: `(*Tree) Put(key, value []byte) error` (overwrites an existing key in place); `Stats().Splits` counts splits;
  `Stats().Height` / meta height are updated when the root splits.
- **Decided here:** split on overflow builds the 2t entries in a **scratch slice of cells** in memory, not in the page,
  because when K is odd (e.g. K = 129 at 16 KB), 2t entries don't fit in one page. Which side gets the extra key in a 50/50 split is the author's
  choice; record it in a comment, because the small-tree shape tests depend on it.

- [ ] **Step 1: Write the tests:**
  - `TestInsertSmallTreeShapes` (T-BT-02/06): with `MaxKeys: 3` (t = 2), insert 10, 20, 30, 40, 50, 60 and assert the levels after each split
    (the shapes follow the author's choice), `Splits` count, and `Check() == nil` after every insert.
  - `TestInsertRandom100k`: 100,000 random keys (seeded) → all found; `Check() == nil`;
    `⌈log_{2t}(n+1)⌉ ≤ Height ≤ ⌊log_t((n+1)/2)⌋ + 1` (REQ-BT-05).
  - `TestOverwrite` (Review Focus 5): `Put` the same key twice → the second value is returned, and `Stats().Records` is unchanged.
  - `TestWrongSizes` (Review Focus 2): a 15-byte key → `index.ErrKeySize`; a wrong value length → `index.ErrValueSize`; `Records` unchanged.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** the default algorithm from SPEC §5.0 A6: descend recording a path stack `[]pathEntry{id, index}`,
  insert into the leaf, and split upward while a node overflows. A new root makes the tree one level taller.
- [ ] **Step 4: Run** `go test ./btree/`. Expected: PASS.
- [ ] **Step 5: Commit** `"btree: insert with split on overflow (REQ-BT-02,05,06)"`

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

Theory refresh: underflow, borrow vs merge, predecessor replacement (A7), in-order scan with a stack (A8).

### Task 13 [AUTHOR]: `Delete` with FixUnderflow

**Files:** Create `btree/delete.go`, `delete_test.go`.

**Interfaces:**
- Produces: `(*Tree) Delete(key []byte) (bool, error)`; `Stats().Merges`/`Borrows`; freed pages go to `pool.FreePage`;
  the height shrinks when the root empties (SPEC §5.0 A7).

- [ ] **Step 1: Write the tests** (T-BT-03a..e, with `MaxKeys: 3`), one per case, each asserting the shape after the delete and `Check() == nil`:
  delete from a leaf; delete from an internal node (predecessor replaces it); borrow from a sibling; merge two nodes (a page returns to the free
  list: `pager.FreeList()` count + 1); root shrink (the height drops by 1). Also `TestDeleteMissing` (Review Focus 5: `found == false`, tree unchanged),
  `TestTinyPool` (Review Focus 3: `PoolFrames: 8`, 20,000 mixed insert/delete ops, no error), and a differential run (Task 12):
  1M ops, mix Put 50 / Get 30 / Delete 20.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** the default algorithm from SPEC §5.0 A7 (delete, then fix the underflow upward along the path stack).
- [ ] **Step 4: Run** `go test ./btree/ ./tests/`. Expected: PASS.
- [ ] **Step 5: Commit** `"btree: delete with borrow/merge (REQ-BT-03)"`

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

Theory refresh: why 90/10 helps sequential keys (A9), one-pass vs two-pass insert and delete, why lazy delete breaks the A3 bound.
**Every variant task has the same shape:** (1) the variant's REQ test plus a differential run with that option (Task 12), (2) red, (3) implement behind the
option switch, (4) green with all earlier tests still passing, (5) commit `"btree: <variant> (REQ-BT-xx)"`. They're listed in the design's priority order.

### Task 17 [AUTHOR]: `SplitRatio = Skewed9010` (REQ-BT-11)
Test (T-BT-11): 1,000,000 ascending inserts give `FillFactor ≥ 0.85`, and `Check()` (relaxed) is clean. The rule: when the new key is greater than every key of the rightmost node
at that level, the left node keeps `⌈0.9 · 2t⌉` entries, capped at 2t − 1; otherwise the split is 50/50.

### Task 18 [AUTHOR]: `SplitTiming = SplitPreemptive` (REQ-BT-10)
Test (T-BT-10): with `MaxKeys: 3`, the insert sequence from SPEC §5.0 A6 gives exactly the page-numbered shapes shown there (p1, p2, p3, p4).
Each insert fetches each level at most once (`Fetches` delta ≤ Height + splits·2).

### Task 19 [AUTHOR]: `Delete = Lazy` (REQ-BT-14)
Test (T-BT-14): after 50% insert / 50% delete, the relaxed `Check()` is clean, all leaves are at the same depth, an empty node is removed from its parent, and its page is freed.

### Task 20 [AUTHOR]: `Delete = DeletePreemptive` (REQ-BT-13)
Test (T-BT-13): with `MaxKeys: 3`, every node visited during the descent has ≥ t keys before stepping into it (assert through a test hook counting
the borrows and merges done on the way down). Single pass: `Fetches` delta ≤ Height + 2·Height.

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
value 16/100/500 at N = 10⁶. **RQ2:** W1, W2, W3, W5, W7 × uniform/Zipf × one option changed at a time around the default, N = 10⁶, 3 reps; plus one config run 5× as the noise floor.
Test: expansion count and resume skip. Commit `"runall: matrix expansion, resume"`.

### Task 25 [CLAUDE]: REPL demo
**Files:** `cmd/repl/main.go`, `btree/dump.go`.
Produces `bin/repl -file demo.db [-page-size 4096] [-max-keys 3] [-value-size 16]` with the commands `put k v`, `get k`, `del k`, `scan a b`, `tree`, `stats`, `io`,
`fill n` (insert n random keys) and `quit`. After each command it prints the I/O delta (fetches, reads, writes). `tree` prints each level with its page ids,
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
Script: start `bin/repl -max-keys 3`; insert 10, 20, … 60 while showing the splits with page numbers; delete to show a borrow and a merge; then `fill 100000` with
`-max-keys 0` to show the real height and reads per lookup vs the bound. It must run end to end in under 5 minutes.
