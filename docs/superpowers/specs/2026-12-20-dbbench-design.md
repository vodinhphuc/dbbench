# dbbench: design for the 5-night core (B-tree, RQ1 + RQ2) and the course report

| | |
|---|---|
| Date | 2026-12-20 |
| Status | Approved 2026-12-20 |
| Source of truth for requirements | `research/SPEC.md` (REQ/DEC/NFR IDs below refer to it) |
| Branch | `plan/btree-core-design` |

## 1. Intent and why

**The problem (the author's own framing, and section I of the report):** when setting up a database
for a real project, the right choice depends on the data's properties and the workload: are keys
sequential or random, are reads or writes dominant, are there many deletes or hot keys? Textbook
complexity (everything is O(log n)) does not say which setup wins. The author wants a **system that
benchmarks the data structures databases use**, so their strengths and weaknesses are seen through
measurement, and a database setup can then be chosen to match the demand.

**Why it is being built this way:** the author learns by implementing. The priority is to
**understand B-tree theory and how a real database stores data on disk**, not to finish every
requirement in the spec. Understanding matters more than completeness. An honest result on a
correct system beats a broad system with no measurements.

**Deliverable:** the final exam of a DSA course. The author brings a **printed report**, a laptop
and the **running program**, so a live demo is expected. The report follows the teacher's
4-part template (section 9).

## 2. Goals, non-goals, anti-goals

**Goals (the core, which must be finished):**
- A disk-based storage layer as in the spec: pager on a real file, slotted-page codec, full meta
  page, buffer pool.
- A B-tree with search, insert/split, delete (borrow, merge, root shrink), scan, and the
  `TreeOptions` variants for RQ2.
- A benchmark that runs the RQ1 and RQ2 experiments over several data sizes with repeated runs,
  and writes results to CSV.
- A REPL for the live demo: insert/get/delete by hand, print the tree with page numbers and I/O counts.
- The report (Vietnamese, printed), including charts and a **decision table**: workload properties
  → best B-tree setup.

**Non-goals for the 5 nights (roadmap, in this order, only if time allows):**
B+tree (RQ3) → extendible hash (RQ4) → LSM-tree (RQ5) → the RQ6 synthesis (the RUM triangle).
The RQ6 conclusion is the author's long-term goal, so the core must not block it (section 6).

**Also out:** everything in SPEC §1.3, the Streamlit UI (§11), the inspector (§5.11) beyond what
the REPL prints, env preflight and A/A testing (§6.3 REQ-ENV-07/09), O_DIRECT (REQ-PAGER-06).

**Anti-goals (these would make it a failure even if it "works"):**
- Code the author can't explain at the exam. Every B-tree algorithm must be one the author wrote,
  or one Claude wrote and walked through line by line.
- Measurements that lie: I/O counters that miss real reads/writes, or "cold" numbers served from cache.
- Conclusions not backed by the data (e.g. a decision-table row with no run behind it).

## 3. Constraints

- **Time:** about 10 hours, as 5 nights × 2 hours, starting 2026-12-20. **Hard limit: the exam is on
  2026-12-26**, and the report and program must be ready then. There is no slack after the 5 nights,
  because the author has 3 other subjects in the same week. Solo, so the 5-person, 9-week plan in
  SPEC §10 does not apply.
- **The author has researched the B-tree theory, but the harder parts may have faded.** The goal is to
  be confident enough to answer the teacher's questions. Each night therefore keeps time for
  questions about the algorithm being implemented that night (the "wonder" time, recorded in
  `research/wonders/`). Implementing it is how the author re-learns the theory.
- **Machine:** WSL2 (WSL 3.0.5, kernel 6.18) on Ubuntu 26.04, Go 1.27.5, VS Code with the Go extension.
  Data lives on the Linux ext4 disk (never under `/mnt/c`).
- **The test environment is not a variable of the study (the author's decision).** Real projects
  run on many storage stacks: cloud VMs with network block storage, virtual disks, local NVMe,
  containers. WSL2 is one of them: a VM whose ext4 disk is a `.vhdx` file on Windows NTFS, with two
  cache layers (Linux page cache + Windows file cache), a CPU shared with Windows, and no CPU
  governor control. This is close to what a cloud VM looks like. So the study does not try to
  remove the environment. Instead it:
  - makes **machine-independent metrics the main evidence**: page reads/writes per op, height,
    fill, splits/merges and hit rate are counted in our own code and are identical on any
    stack (DEC-10, NFR-01);
  - treats **latency and throughput as environment-specific**: reported as secondary, always
    labelled with the environment, never used alone to pick a winner;
  - **measures the noise instead of guessing it**: 3 reps per config in random run order
    (REQ-ENV-02), median + 95% CI, plus one config run 5× back to back as the noise floor; a
    latency gap smaller than the floor is reported as "no difference";
  - keeps runs clean where it's cheap: heavy Windows apps closed, laptop on AC power, Windows
    "Best performance" power mode.
- **Page cache:** the Linux cache can be dropped only with root (REQ-ENV-06; sudo currently needs a
  password, and an optional sudoers rule for `tee /proc/sys/vm/drop_caches` would allow it). The
  Windows cache below it can't be dropped from Linux at all, so "cold" latency is optimistic. Page
  counts are exact either way.
- **Working model (approved split):** from night 1 the work is split by what the exam will probe.
  - **The author writes:** pager, slotted page + meta page, buffer pool, all B-tree algorithms
    (search, insert/split, delete/borrow/merge, scan), the RQ2 variants, and the B-tree checker.
  - **Claude writes from the start, and explains:** workload generator, `cmd/bench`, `cmd/runall`,
    CSV output, the differential-test harness, REPL commands and tree printing, charts, and the report
    skeleton.
  - **Backstop:** if the author's part slips, Claude takes over the lowest-priority RQ2 variants
    (RedistributeFirst, Linear search) and walks the author through them.
- **Nightly rhythm (approved):** ~15 min theory refresh on that night's algorithm → ~90 min
  implementation (quick answers inline, deeper questions parked) → ~15 min wonders, where the parked
  questions are answered and written to `research/wonders/<topic>.md`. Night 5 adds an exam
  **question bank**: likely teacher questions, each linked to the code and wonder note that answers it.

## 4. Approaches considered

| | Approach | Trade-off | Decision |
|---|---|---|---|
| A | B-tree in memory; nodes are Go structs; a fake pager counts logical page I/O | Fastest, and the theory metrics are exact. But no real database storage: no encoding, no file, no timing | Rejected |
| **B** | **Real 4096-byte pages in a file** (pread/pwrite), as in the spec | Teaches how a real database stores data. Costs extra hours for encoding and file I/O | **Chosen**: the author wants to understand real database implementation too |
| C | A first, then move to disk if time is left | In practice the move never happens in 10 hours | Rejected |

The author also **rejected the proposed simplifications**: no buffer pool, a fixed-array node layout
instead of slotted pages, a reduced meta page, N capped at 1M, a single RQ2 axis, and delete as a
stretch goal. All of these stay in scope.

## 5. What gets built (scope with spec references)

| Component | Package | Requirements | Notes |
|---|---|---|---|
| Pager | `storage/pager` | REQ-PAGER-01..05 | `Open(path, Options{PageSize})`, sentinel errors (`ErrInvalidPageSize`, `ErrPageOutOfRange`). Free list persisted as a chain of free pages (REQ-PAGER-03) |
| Page codec | `storage/page` | REQ-PAGE-01..06 | Slotted page (SPEC §5.0 Fig. 3, §5.2); meta page at the offsets in §5.2 (`magic "BTDB"`, `root_page`, `height`, `freelist_head`, …); capacity formula (REQ-PAGE-05) |
| Buffer pool | `storage/bufferpool` | REQ-BP-* | Clock eviction, pin/unpin, dirty flag, hit/miss counters |
| Index interface | `index` | REQ-IDX-01..06 | The benchmark only talks to `index.Index` via `index.Open(cfg)` |
| B-tree | `btree` | REQ-BT-01..07, REQ-BT-10..16 | Search, insert, delete, scan, bulk-load, stats, all `TreeOptions` |
| Invariant checker | `check` | REQ-CHK-01, 04, 05 | B-tree invariants (with the relaxed flags for Skewed9010 and Lazy), plus pool pin counts |
| Test harness | `internal/testutil`, `tests` | REQ-TH-01, 02, 04, 05 | Differential test against `map` + sorted keys; small-capacity trees to force split/merge; reopen test |
| Workload + bench | `bench/...`, `cmd/bench` | REQ-WL-01..04, REQ-BENCH-01, 03..07 | One run per config file; one row per run in `results/runs.csv` (§7.2) |
| Runner | `cmd/runall` | REQ-ENV-01..04 | Expand an experiment spec into run configs; run them in random order; resumable |
| REPL demo | `cmd/repl` | (SPEC §4.2) | `put/get/del/scan/tree/stats/io`; `tree` prints levels with page ids and fill |
| Charts | `analysis/` | REQ-ANA-01, 04, 06 (subset) | Python + pandas + matplotlib: median + 95% CI over reps; theory curves |

**RQ2 variants, in implementation priority order** (all in scope; the order only decides what goes
first if time runs short):
1. `SplitRatio = Skewed9010` (REQ-BT-11): tests the 50% / 69% / 90% fill theory directly.
2. `SplitTiming = OnOverflow` (REQ-BT-10): bottom-up insert vs the lecture's one-pass default.
3. `Delete = Lazy` (REQ-BT-14) and `Delete = FixUnderflow` (REQ-BT-13), vs the lecture's one-pass default.
4. Bulk-load (REQ-BT-07) as the "load method" axis.
5. `Overflow = RedistributeFirst` (REQ-BT-12).
6. `NodeSearch = Linear` (REQ-BT-15).

Items 5–6 are the spec's own first cuts for RQ2 (SPEC §10).

**Deferred (Claude's call; they don't serve RQ1/RQ2 on this machine):** fuzzing (REQ-TH-03),
the time-series file (REQ-BENCH-02), env preflight / env.json / A/A (REQ-ENV-05..10), O_DIRECT, and
the inspector (§5.11). Correctness comes from the differential test and the checker.

### 5.1 Alignment with the course lecture (decided 2026-12-20)

The course's Lecture 6 (`docs/refers/Lecture 6 -B-Tree.pptx`) follows Cormen et al. (CLRS), ch. 18. The structure already matched:
a node is one disk page, the branching factor comes from the page size and key size (slide 6), the fields are `n[x]`, `leaf[x]`, keys and children,
the invariants are t − 1 … 2t − 1 keys with all leaves at the same depth, and cost is counted in DISK-READ/DISK-WRITE. Four changes make the code match the lecture:

1. **The default insert is the lecture's one-pass algorithm** (`B-TREE-INSERT`, `SPLIT-CHILD`, `INSERT-NONFULL`, slides 20–28), which splits
   full nodes on the way down. The spec's bottom-up "split on overflow" becomes the RQ2 variant. A split always works on exactly 2t − 1
   keys, so it fits in a page.
2. **The default delete is the lecture's one-pass `B-TREE-DELETE`** (cases 1, 2a/b/c, 3a/b, slides 34–43), which keeps ≥ t keys on the way down
   and uses the successor in case 2b. The spec's bottom-up "fix underflow" becomes the RQ2 variant.
3. **A new tree is an empty root leaf** (`B-TREE-CREATE`, slide 19), not `root = 0`.
4. **Height:** the code reports levels L (a cold lookup reads L pages). The report states the lecture's theorem h ≤ log_t((n+1)/2) in
   edges, with h = L − 1 written once.

The lecture's worked examples (t = 3: insert B, Q, L, F on slides 30–33; delete F, M, G, D, B on slides 45–49) are the main tree-shape
tests and the REPL demo script. One difference remains, by design: the lecture allows duplicate keys (`key₁ ≤ key₂`), while this
key-value store keeps keys unique and overwrites the value (REQ-BT-02). The report says so.

## 6. Rules that keep the roadmap open (B+tree, hash, LSM, RQ6)

- The benchmark and REPL never import `btree` directly. They only use `index.Open(cfg)`
  (REQ-IDX-05). A new structure is a new package plus one registry entry.
- Pager, page codec and buffer pool are structure-agnostic. Page types 3–9 are reserved in the codec
  (SPEC §5.0 Fig. 3 table), even though only meta and `btree_node` are written now.
- Experiments are config files (DEC-01, NFR-03). RQ3–RQ5 become new configs, not new benchmark code.
- `Stats` keeps the full struct from SPEC §5.4. Fields of other engines stay zero.

## 7. Experiments

Standard config (SPEC §6.4): page 4 KB, key 16 B, value 100 B, buffer pool 5% of data,
`batch_ops = 1000`. Each config runs **3 times** with different seeds. The report shows the median
and a 95% CI.

**RQ1 (behaviour vs theory), which is exactly the teacher's "several data sizes, repeated runs,
compared with theory":**
- N sweep: 10⁴, 10⁵, 10⁶, 10⁷ (10⁷ only if a run finishes within about 10 minutes on this machine).
- × page size (4 / 8 / 16 KB) × insert order (sequential, random). Value size 16 / 100 / 500 B and **key size 8 / 16 / 64 B** at
  N = 10⁶ only. Key size directly tests lecture slide 6 ("the branching factor depends on the ratio of key size to page size"):
  at 4 KB pages with 100 B values, K = 37 / 32 / 23.
- Height is reported both as levels L (measured) and as the lecture's h = L − 1 (for the theorem).
- Measured: height L, page reads per cold lookup, fill factor, splits per insert.
- Compared with: the L bounds (§5.0 A3), reads/lookup ≤ L, fill ≈ 50% sequential / 69% random
  (§5.0 A9), splits/insert < 1/(t − 1).
- Also resolves the open predictions P1–P3 in `research/wonders/page-size.md`.

**RQ2 (variants of the same B-tree), which feeds the decision table:**
- Workloads that separate the variants: W1 sequential insert, W2 random insert, W3 100% get,
  W5 50/50 get/update, W7 50/50 insert/delete (SPEC §6.1). Uniform and Zipf (θ = 0.99).
- Change one option at a time around the default (SPEC §6.4).
- Pick the best per workload with the spec's rule: lowest median (page reads + page writes)/op,
  and throughput as the tie-break if the gap is under 5%.
- N = 10⁶ for the matrix, and the winners are re-checked at the largest N that fits in time.

**Output:** `results/runs.csv` (SPEC §7.2 columns, minus the deferred ones), plus charts in
`docs/report/figures/`.

## 8. Night-by-night plan

Theory for each night: 1 fixed-size pages, slotted layout, meta page · 2 caching, pinning, search
cost O(log_t n) · 3 height bounds (A3), split, fill factor (A9) · 4 borrow vs merge, underflow, lazy
delete, the RQ2 variants · 5 reading results against theory, plus the question bank.

| Night | Author's goal | Claude's parallel work | Done when |
|---|---|---|---|
| 1 | Pager + page codec | Workload generator (REQ-WL-01..04) | Pager tests green (open checks, read/write round trip, Alloc never 0 / never repeats, out-of-range, counters, free list across reopen). Slotted-page insert/search/delete in one page, meta round trip |
| 2 | Buffer pool + B-tree search + insert (lecture one-pass, split-child) | Differential-test harness against `map` (REQ-TH-01, 05) | Pool tests green (hit/miss, eviction, dirty write-back, pins). 100k random inserts: every key found, `Check()` clean, L within the A3 bounds |
| 3 | Delete (lecture one-pass, cases 1/2a–c/3a–b), scan, reopen | `cmd/bench` + CSV (REQ-BENCH-01, 03..07) | 1M mixed ops differential test clean; T-BT-03a..e tree-shape tests on small trees |
| 4 | RQ2 variants (priority order, section 5) | `cmd/runall`, REPL, chart scripts | Every implemented variant passes the differential test; one full RQ1 run produces correct CSV rows |
| 5 | Run experiments, write report, rehearse demo | Report skeleton filled with charts; question bank | Report sections I–IV drafted with real numbers; REPL demo rehearsed |

If B-tree work slips, Claude takes over RQ2 items 6 then 5 (backstop above); if it slips further,
item 4 is dropped, as SPEC §10 orders the cuts.

## 9. Report outline (teacher's template)

Written in Vietnamese as Markdown in `docs/report/`, exported to PDF for printing (Claude's call:
pandoc or VS Code's Markdown PDF; either works).

- **I. Bài toán:** the problem framing from section 1; input (index setup + workload) and output
  (measured costs, compared with theory and between setups); assumptions (DEC-02 fixed sizes,
  DEC-05 single writer, DEC-07 no crash recovery); **constraints and conditions ("Ràng buộc và
  điều kiện")**: data limits (N up to 10⁷, key 16 B, value 16–500 B, about 1–2 GB of index file),
  time (each run within minutes; the whole matrix within the night-5 budget), memory (buffer pool
  sized as a fraction of the data, 5% by default, so the index never fits in RAM by accident), and
  real-world conditions: the storage stack varies between deployments (cloud VM, virtual disk,
  NVMe), so the environment is out of scope as a variable, page I/O is the portable evidence, and
  WSL2 is presented as one realistic VM-style stack (section 3); a worked example (the
  t = 2 insert/delete sequences in SPEC §5.0 A6–A7, with page numbers and I/O).
- **II. Giải pháp:** B-tree theory (§5.0 A1–A3, A9); disk layout (pager, slotted page, meta,
  buffer pool); the algorithms (search, insert/split, delete/borrow/merge) and their variants.
- **III. Chương trình và đánh giá:** program structure (layer diagram, SPEC §4.1); RQ1 results vs
  theory; RQ2 results; the decision table (workload properties → best setup); threats to validity
  (two cache layers, shared CPU, noise floor, N range) and why the page-count conclusions still hold.
- **IV. Tính sáng tạo:** disk-based implementation measured by real page I/O rather than only analysed;
  RQ2 variants as real database knobs (90/10 split ≈ what InnoDB/PostgreSQL do for sequential
  keys); the extensible benchmark design and the roadmap to RQ3–RQ6.

## 10. Open spec issue found while designing

**REQ-TH-02 vs REQ-PAGER-01:** the test harness wants 512-byte pages to force frequent split and
merge, but the pager only accepts 4096/8192/16384. Claude's call: keep the pager strict, and add a
test-only capacity override (e.g. `TreeOptions.MaxKeysForTest`) so tree tests can run with t = 2 or 3
(as T-BT-03 needs). Per SPEC §0.2 rule 6, update the spec when the B-tree work starts.

**Spec defaults changed** (§5.1 of this design): `TreeOptions.SplitTiming` now defaults to `Preemptive` and `Delete` to `Preemptive`.
REQ-BT-10 and REQ-BT-13 now describe the bottom-up variants, and REQ-TH-02 uses `TreeOptions.MaxKeys` instead of 512-byte pages.
These are applied to `research/SPEC.md` in a separate commit.

## 11. Left to the builder

- Exact Go APIs not fixed by the spec (constructor and option names), as long as they stay
  behind `index.Index`.
- The order of tests within a night, and how the REQ IDs are split into commits.
- Chart styling and the exact export tool for the report.
