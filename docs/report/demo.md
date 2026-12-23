# Live demo script (≈ 5 minutes)

Build once before the exam (no network needed afterwards):

```bash
cd ~/learn/dbbench
go build -o bin/ ./cmd/...
go test ./...            # ~1 min: every test green, including the lecture replays
```

## 1. The lecture's insert example (slides 30–33), t = 3

```
./bin/repl -max-keys 5
> lecture          ← slide 30 tree: [G M P X] over [A C D E] [J K] [N O] [R S T U V] [Y Z]
> put B            ← leaf has room, no split
> put Q            ← R S T U V is full: split BEFORE going down, T goes up
> tree
> put L            ← root is full: split the root, height 2 → 3 (the only way height grows)
> put F            ← A B C D E full: C goes up
> tree
```
Point at: page numbers `pN`, and the I/O line after each command, e.g. `disk reads 1` on `put Q`
(the new node reuses page 1 from the free list: reading it to learn the next free page).

## 2. The lecture's delete example (slides 45–49)

```
> del F            ← case 1: in a leaf
> del M            ← case 2a: predecessor L replaces M
> del G            ← case 2c: merge D E + G + J K, one page freed
> del D            ← case 3b: merge C L + P + T X, root empties, height 3 → 2
> del B            ← case 3a: borrow C through the parent, E goes up
> tree
> stats            ← height vs the theorem's bound
> quit
```

## 3. Real capacity: the height theorem on a big tree

```
./bin/repl -pool 256
> fill 200000      ← 200k random keys (REPL uses key 16 B, value 16 B → K = 96, t = 48)
> shape            ← nodes and keys per level: 3 levels for 200,000 keys
> stats            ← L inside ⌈log_2t(n+1)⌉..⌊log_t((n+1)/2)⌋+1, fill ≈ 69% = ln 2
> get 12345        ← "not found" is fine (keys are random): look at the I/O line, 3 page reads = L
> quit
```

## 4. One benchmark run (if asked "how did you measure?")

```bash
./bin/bench -n 1000000 -ops 100000 -workload W3 -out /tmp/demo.csv
```
Prints: load time, height L, fill factor, then cold lookups: reads/op ≤ L, hit rate, sanity=true.

## 5. Variants (RQ2), if time allows

```
./bin/repl -max-keys 5 -options split_ratio=skewed_90_10
> fill 300
> stats            ← compare fill with the default
./bin/repl -max-keys 5 -options delete=lazy
```

## If something goes wrong

- `go: command not found` → `export PATH=$PATH:/usr/local/go/bin`
- The demo never needs the network or root. Every DB file goes in a temp dir and is deleted on exit.
