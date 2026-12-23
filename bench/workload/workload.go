// Package workload generates deterministic key sets and operation streams
// (SPEC §6.1): the same seed always gives the same bytes (REQ-WL-01).
package workload

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/rand"
)

// Stride spaces the loaded keys apart (key value = id × Stride), so new
// keys for random inserts can land in the gaps between existing ones
// instead of always at the end.
const Stride = 1 << 16

// Key encodes v big-endian in the last 8 bytes of a keySize-byte key, with
// zeros in front, so bytes.Compare order equals numeric order (DEC-03).
func Key(v uint64, keySize int) []byte {
	k := make([]byte, keySize)
	if keySize >= 8 {
		binary.BigEndian.PutUint64(k[keySize-8:], v)
	} else {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], v)
		copy(k, b[8-keySize:])
	}
	return k
}

// Value returns valueSize random bytes from rng (REQ-WL-04).
func Value(rng *rand.Rand, valueSize int) []byte {
	v := make([]byte, valueSize)
	rng.Read(v)
	return v
}

// LoadOrder returns the ids 0..n−1 in the order they are inserted during
// loading: "sequential" (ascending keys) or "random" (a seeded shuffle).
func LoadOrder(order string, n int, seed int64) ([]uint32, error) {
	ids := make([]uint32, n)
	for i := range ids {
		ids[i] = uint32(i)
	}
	switch order {
	case "sequential":
	case "random":
		rng := rand.New(rand.NewSource(seed))
		rng.Shuffle(n, func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	default:
		return nil, fmt.Errorf("workload: load order %q (want sequential|random)", order)
	}
	return ids, nil
}

// OpKind is one kind of operation in a workload.
type OpKind uint8

const (
	OpGet OpKind = iota
	OpUpdate
	OpInsert
	OpDelete
	OpScan
)

func (k OpKind) String() string { return [...]string{"get", "update", "insert", "delete", "scan"}[k] }

// Op is one operation; Key is the key's integer value (see Key).
type Op struct {
	Kind    OpKind
	Key     uint64
	ScanLen int
}

// mix is the share (percent) of each op kind in a workload.
type mix struct{ get, update, insert, delete, scan int }

var mixes = map[string]mix{
	"W1": {insert: 100}, // sequential insert
	"W2": {insert: 100}, // random insert
	"W3": {get: 100},    // YCSB-C
	"W4": {get: 95, update: 5},
	"W5": {get: 50, update: 50}, // YCSB-A
	"W6": {scan: 95, insert: 5}, // YCSB-E
	"W7": {insert: 50, delete: 50},
}

// Generator produces the measured operations of one workload over a tree
// loaded with ids 0..n−1 (key values id × Stride).
type Generator struct {
	id   string
	m    mix
	rng  *rand.Rand
	zipf *Zipf // nil = uniform
	n    uint64
	next uint64   // next fresh id for sequential inserts (W1)
	live []uint64 // W7: key values currently present
	ops  int
}

// NewGenerator creates the op stream for workload id ("W1".."W7") with key
// popularity dist ("uniform" or "zipf", θ = theta).
func NewGenerator(id, dist string, theta float64, n uint64, seed int64) (*Generator, error) {
	m, ok := mixes[id]
	if !ok {
		return nil, fmt.Errorf("workload: unknown workload %q", id)
	}
	g := &Generator{id: id, m: m, rng: rand.New(rand.NewSource(seed ^ 0x5DEECE66D)), n: n, next: n}
	switch dist {
	case "uniform":
	case "zipf":
		if n == 0 {
			return nil, fmt.Errorf("workload: zipf needs n > 0")
		}
		g.zipf = NewZipf(n, theta, seed)
	default:
		return nil, fmt.Errorf("workload: distribution %q (want uniform|zipf)", dist)
	}
	if id == "W7" {
		g.live = make([]uint64, n)
		for i := range g.live {
			g.live[i] = uint64(i) * Stride
		}
	}
	return g, nil
}

// pick returns an index in [0, size) following the distribution.
func (g *Generator) pick(size uint64) uint64 {
	if g.zipf != nil {
		return g.zipf.Next(g.rng) % size
	}
	return uint64(g.rng.Int63n(int64(size)))
}

// gapKey returns a fresh key between two loaded keys (a random insert
// position); collisions are possible but rare and become overwrites.
func (g *Generator) gapKey() uint64 {
	return uint64(g.rng.Int63n(int64(g.n+1)))*Stride + 1 + uint64(g.rng.Int63n(Stride-1))
}

// Next returns the next operation.
func (g *Generator) Next() Op {
	g.ops++
	r := g.rng.Intn(100)
	switch {
	case r < g.m.get:
		return Op{Kind: OpGet, Key: g.pick(g.n) * Stride}
	case r < g.m.get+g.m.update:
		return Op{Kind: OpUpdate, Key: g.pick(g.n) * Stride}
	case r < g.m.get+g.m.update+g.m.insert:
		var k uint64
		if g.id == "W1" {
			k = g.next * Stride // ascending, past every existing key
			g.next++
		} else {
			k = g.gapKey()
		}
		if g.live != nil {
			g.live = append(g.live, k)
		}
		return Op{Kind: OpInsert, Key: k}
	case r < g.m.get+g.m.update+g.m.insert+g.m.delete:
		if len(g.live) == 0 {
			return Op{Kind: OpInsert, Key: g.gapKey()}
		}
		i := g.pick(uint64(len(g.live)))
		k := g.live[i]
		g.live[i] = g.live[len(g.live)-1] // swap-remove: only live keys are deleted
		g.live = g.live[:len(g.live)-1]
		return Op{Kind: OpDelete, Key: k}
	default:
		return Op{Kind: OpScan, Key: g.pick(g.n) * Stride, ScanLen: 1 + g.rng.Intn(100)}
	}
}

// Zipf draws item indexes in [0, n) with P(rank r) ∝ 1/r^θ, using YCSB's
// zipfian generator (Gray et al., "Quickly generating billion-record
// synthetic databases"). Ranks are scrambled with FNV-1a so the hot keys
// are spread over the key space instead of all being the smallest keys.
type Zipf struct {
	n                        uint64
	theta, alpha, zetan, eta float64
	zeta2                    float64
}

// NewZipf precomputes the constants (O(n) once).
func NewZipf(n uint64, theta float64, seed int64) *Zipf {
	z := &Zipf{n: n, theta: theta}
	for i := uint64(1); i <= n; i++ {
		z.zetan += 1 / math.Pow(float64(i), theta)
	}
	z.zeta2 = 1 + 1/math.Pow(2, theta)
	z.alpha = 1 / (1 - theta)
	z.eta = (1 - math.Pow(2/float64(n), 1-theta)) / (1 - z.zeta2/z.zetan)
	return z
}

// Rank returns a popularity rank in [0, n): 0 is the most popular.
func (z *Zipf) Rank(rng *rand.Rand) uint64 {
	u := rng.Float64()
	uz := u * z.zetan
	if uz < 1 {
		return 0
	}
	if uz < z.zeta2 {
		return 1
	}
	r := uint64(float64(z.n) * math.Pow(z.eta*u-z.eta+1, z.alpha))
	if r >= z.n {
		r = z.n - 1
	}
	return r
}

// Next returns a scrambled item index in [0, n).
func (z *Zipf) Next(rng *rand.Rand) uint64 { return fnv64(z.Rank(rng)) % z.n }

func fnv64(x uint64) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < 8; i++ {
		h ^= x & 0xff
		h *= 1099511628211
		x >>= 8
	}
	return h
}
