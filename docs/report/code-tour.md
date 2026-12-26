# Code tour: understand dbbench in about an hour

Read the files in this order. Each step names one file, what it shows, and one experiment to try.

## 1. Bytes on disk (15 min): what you already know

| Read | What it teaches | Try |
|---|---|---|
| `storage/pager/pager.go` (yours) | page id × PageSize, counters | — |
| `storage/pager/freelist.go` (yours) | LIFO stack threaded through free pages | — |
| `storage/page/slotted.go` (mostly yours) | slots sorted by key, cells anywhere, `Compact` | `go test -v -run PageFull ./storage/page/` shows K = 32 measured |
| `storage/page/capacity.go` | K = ⌊(P−40)/(k+v+10)⌋, t = ⌊(K+1)/2⌋ | change the key size in `TestCapacity`'s table and watch K |
| `storage/page/meta.go` | page 0 layout, CRC32C | — |

## 2. The cache (10 min)

`storage/bufferpool/pool.go`, in this order:
1. `Fetch`: hit = map lookup + pin. Miss = `victim()` + `ReadPage` + `VerifyChecksum`.
2. `victim`: the Clock. Skip pinned frames; a set ref bit gets a "second chance" (cleared, skipped).
3. `writeBack`: `SetChecksum` then `WritePage`. This is the only place pages are written, except page 0.

**Why it matters for the report:** `Fetches` = logical I/O (nodes touched), the pager's `Reads` =
physical I/O (pool misses). Every chart uses these two.

## 3. One node = one page (5 min)

`btree/node.go`: the cell layout `child | key | value`, `child(buf, i)` (i == n means `aux1`), and
`search` (binary search: the first slot ≥ key). Everything else is built from these helpers.

## 4. The lecture's algorithms (20 min): the exam core

| Read | Lecture | Watch for |
|---|---|---|
| `btree/tree.go` `Get` | B-TREE-SEARCH, slide 17 | a loop, one page pinned at a time, a copy returned |
| `btree/insert.go` `insertPreemptive` | B-TREE-INSERT + INSERT-NONFULL, slides 25–28 | root split first, then "split a full child before descending" |
| `btree/insert.go` `splitChild` | SPLIT-CHILD, slides 22–24 | z takes the keys after the median, the median goes up, then `setChild(x, i+1, z)` |
| `btree/delete.go` `deletePreemptive` | B-TREE-DELETE, slides 34–43 | each `case 1 / 2a / 2b / 2c` comment; `fillChild` = cases 3a/3b |
| `btree/delete.go` `merge`, `shrinkOrUnpin` | 2c / 3b, root shrink | `DeleteCell(x, i)` then `setChild(x, i, y)`; the height drops only here |

Then run the lecture replay and read it next to the slides:

```bash
go test -v -run 'Lecture|Case2b' ./btree/
```

`btree/lecture_test.go` asserts the exact tree after every step of slides 30–33 and 45–49.

## 5. Variants (10 min, RQ2)

- All in `btree/variants.go`. `insertBottomUp`: descend remembering `path`, insert into the leaf, split upward only on
  overflow. It decodes nodes into memory (`mnode`) because 2t keys may not fit in one page.
- `insertTuned` + `splitIndex`: 90/10 = `⌈0.9·m⌉ − 1` keys stay left, only on the rightmost path.
- `redistribute` + `rotateLeft`/`rotateRight`: push one key to a sibling with room instead of splitting.
- `deleteBottomUp(key, min)`: the **same code** for fix-underflow (min = t−1) and lazy (min = 1).

## 6. Trust: how we know it's correct (5 min)

- `btree/check.go`: the 5 invariants + no pinned frames + no leaked pages.
- `btree/random_test.go` `differential`: random ops on the tree and on a Go `map`, compared after every
  op, for all 36 valid option combinations (`TestDifferentialAllOptions`).

## 7. Measuring (5 min)

`bench/runner/run.go` `Run`: load N → Flush → Close → reopen (cold pool) → M ops → Flush; snapshots of
`IO()` before and after each phase; the sanity checks at the end. `cmd/runall` only expands the JSON
matrices in `experiments/` and calls `bin/bench` once per configuration.

## Experiments to build intuition

```bash
./bin/bench -n 1000000 -ops 100000 -load-order sequential -out /tmp/x.csv   # fill ≈ 0.5
./bin/bench -n 1000000 -ops 100000 -load-order random     -out /tmp/x.csv   # fill ≈ 0.69
./bin/bench -n 1000000 -ops 100000 -load-order sequential -options split_ratio=skewed_90_10 -out /tmp/x.csv
./bin/bench -n 1000000 -ops 100000 -page-size 16384 -out /tmp/x.csv          # lower tree, fewer reads
```
