package workload

import (
	"bytes"
	"math"
	"math/rand"
	"sort"
	"testing"
)

// TestDeterministic (T-WL-01): same seed, same stream.
func TestDeterministic(t *testing.T) {
	a, _ := NewGenerator("W5", "zipf", 0.99, 10000, 42)
	b, _ := NewGenerator("W5", "zipf", 0.99, 10000, 42)
	for i := 0; i < 10000; i++ {
		if x, y := a.Next(), b.Next(); x != y {
			t.Fatalf("op %d differs: %+v vs %+v", i, x, y)
		}
	}
}

func TestKeyOrderMatchesInt(t *testing.T) {
	for _, ks := range []int{8, 16, 64} {
		if bytes.Compare(Key(255, ks), Key(256, ks)) >= 0 || len(Key(1, ks)) != ks {
			t.Errorf("key size %d: byte order must equal numeric order", ks)
		}
	}
}

// TestMixRatios (T-WL-03): within ±0.5% over 10⁶ ops.
func TestMixRatios(t *testing.T) {
	g, _ := NewGenerator("W4", "uniform", 0, 100000, 1)
	counts := map[OpKind]int{}
	const n = 1000000
	for i := 0; i < n; i++ {
		counts[g.Next().Kind]++
	}
	if d := math.Abs(float64(counts[OpUpdate])/n - 0.05); d > 0.005 {
		t.Errorf("W4 update share %.4f, want 0.05", float64(counts[OpUpdate])/n)
	}
}

// TestZipfSkew: with θ = 0.99 the hottest 1% of keys get far more than 1%
// of the accesses (uniform would give 1%).
func TestZipfSkew(t *testing.T) {
	const n = 100000
	z := NewZipf(n, 0.99, 1)
	rng := rand.New(rand.NewSource(2))
	hits := make([]int, n)
	for i := 0; i < 1000000; i++ {
		hits[z.Next(rng)]++
	}
	sort.Sort(sort.Reverse(sort.IntSlice(hits)))
	top := 0
	for _, h := range hits[:n/100] {
		top += h
	}
	if share := float64(top) / 1e6; share < 0.10 {
		t.Errorf("top 1%% of keys got %.1f%% of accesses, want ≥ 10%%", 100*share)
	} else {
		t.Logf("top 1%% of keys get %.1f%% of accesses", 100*share)
	}
}

// TestW7DeletesLiveKeysOnly: every delete targets a key that exists.
func TestW7DeletesLiveKeysOnly(t *testing.T) {
	const n = 1000
	g, _ := NewGenerator("W7", "uniform", 0, n, 3)
	live := map[uint64]bool{}
	for i := uint64(0); i < n; i++ {
		live[i*Stride] = true
	}
	for i := 0; i < 20000; i++ {
		op := g.Next()
		switch op.Kind {
		case OpInsert:
			live[op.Key] = true
		case OpDelete:
			if !live[op.Key] {
				t.Fatalf("op %d deletes absent key %d", i, op.Key)
			}
			delete(live, op.Key)
		}
	}
}
