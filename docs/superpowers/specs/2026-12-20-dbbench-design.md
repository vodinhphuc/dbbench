# dbbench: design for the 5-night core (B-tree, RQ1 + RQ2) and the course report

| | |
|---|---|
| Date | 2026-12-20 |
| Status | Draft for approval |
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

- **Time:** about 10 hours, as 5 nights × 2 hours, starting 2026-12-20. Solo, so the 5-person,
  9-week plan in SPEC §10 does not apply.
- **Machine:** WSL2 on Ubuntu 26.04, Go 1.27.5, VS Code with the Go extension. DEC-12 (official runs on
  bare-metal Linux) can't be met. The report states the environment honestly, and the main
  evidence is page I/O counts, which don't depend on the machine (DEC-10).
- **Page cache:** dropping it (REQ-ENV-06) needs root. Page counts come from the pager and buffer
  pool counters, so they're exact either way. Only latency numbers are affected, and they're
  secondary evidence.
- **Working model:** the author writes the code, with Claude coaching step by step.
  **Takeover rule:** if a night ends without reaching its goal, Claude writes the
  *infrastructure* (benchmark harness, workload generator, CSV output, charts, REPL printing) and
  explains it. The author keeps writing the *B-tree algorithms and the storage logic*, because
  those are what the exam will probe.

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
2. `SplitTiming = Preemptive` (REQ-BT-10): the textbook one-pass insert vs split-on-overflow.
3. `Delete = Lazy` (REQ-BT-14) and `Delete = Preemptive` (REQ-BT-13), vs the default FixUnderflow.
4. Bulk-load (REQ-BT-07) as the "load method" axis.
5. `Overflow = RedistributeFirst` (REQ-BT-12).
6. `NodeSearch = Linear` (REQ-BT-15).

Items 5–6 are the spec's own first cuts for RQ2 (SPEC §10).

**Deferred (Claude's call; they don't serve RQ1/RQ2 on this machine):** fuzzing (REQ-TH-03),
the time-series file (REQ-BENCH-02), env preflight / env.json / A/A (REQ-ENV-05..10), O_DIRECT, and
the inspector (§5.11). Correctness comes from the differential test and the checker.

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
- × page size (4 / 8 / 16 KB) × insert order (sequential, random). Value size 16 / 100 / 500 B at N = 10⁶ only.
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

| Night | Goal | Done when |
|---|---|---|
| 1 | Pager + page codec | Pager tests green (open checks, read/write round trip, Alloc never 0 / never repeats, out-of-range, counters, free list across reopen). Slotted-page insert/search/delete in one page, meta round trip |
| 2 | Buffer pool + B-tree search + insert (split on overflow, 50/50) | Pool tests green (hit/miss, eviction, dirty write-back, pins). 100k random inserts: every key found, `Check()` clean, L within the A3 bounds |
| 3 | Delete (FixUnderflow), scan, differential test, reopen | 1M mixed ops differential test clean; T-BT-03a..e tree-shape tests on small trees |
| 4 | RQ2 variants (priority order, section 5) + workload generator + `cmd/bench` + `runall` | Every implemented variant passes the differential test; one full RQ1 run produces correct CSV rows |
| 5 | Run experiments, REPL, charts, report | Report sections I–IV drafted with real numbers; REPL demo rehearsed |

Realistically, nights 4–5 will trigger the takeover rule for the harness, runner, charts and REPL
printing. If B-tree work slips, RQ2 items 5–6 are dropped first, then 4, as SPEC §10 orders them.

## 9. Report outline (teacher's template)

Written in Vietnamese as Markdown in `docs/report/`, exported to PDF for printing (Claude's call:
pandoc or VS Code's Markdown PDF; either works).

- **I. Bài toán:** the problem framing from section 1; input (index setup + workload) and output
  (measured costs, compared with theory and between setups); assumptions (DEC-02 fixed sizes,
  DEC-05 single writer, DEC-07 no crash recovery); constraints (section 3); a worked example (the
  t = 2 insert/delete sequences in SPEC §5.0 A6–A7, with page numbers and I/O).
- **II. Giải pháp:** B-tree theory (§5.0 A1–A3, A9); disk layout (pager, slotted page, meta,
  buffer pool); the algorithms (search, insert/split, delete/borrow/merge) and their variants.
- **III. Chương trình và đánh giá:** program structure (layer diagram, SPEC §4.1); RQ1 results vs
  theory; RQ2 results; the decision table (workload properties → best setup); threats to validity
  (WSL, page cache, N range).
- **IV. Tính sáng tạo:** disk-based implementation measured by real page I/O rather than only analysed;
  RQ2 variants as real database knobs (90/10 split ≈ what InnoDB/PostgreSQL do for sequential
  keys); the extensible benchmark design and the roadmap to RQ3–RQ6.

## 10. Open spec issue found while designing

**REQ-TH-02 vs REQ-PAGER-01:** the test harness wants 512-byte pages to force frequent split and
merge, but the pager only accepts 4096/8192/16384. Claude's call: keep the pager strict, and add a
test-only capacity override (e.g. `TreeOptions.MaxKeysForTest`) so tree tests can run with t = 2 or 3
(as T-BT-03 needs). Per SPEC §0.2 rule 6, update the spec when the B-tree work starts.

## 11. Left to the builder

- Exact Go APIs not fixed by the spec (constructor and option names), as long as they stay
  behind `index.Index`.
- The order of tests within a night, and how the REQ IDs are split into commits.
- Chart styling and the exact export tool for the report.
