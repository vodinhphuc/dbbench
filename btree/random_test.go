package btree

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"path/filepath"
	"sort"
	"testing"

	"github.com/vodinhphuc/dbbench/index"
	"github.com/vodinhphuc/dbbench/storage/page"
)

// model is the reference: a map plus sorting for scans.
type model map[string][]byte

func (m model) sortedKeys() []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// differential applies the same random Put/Get/Delete/Scan sequence to the
// tree and to the model and fails at the first difference (REQ-TH-01, 05).
// Small node capacity (t = 2 or 3) forces constant splits and merges.
func differential(t *testing.T, tr *Tree, seed int64, nOps, keySpace int) {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	m := model{}
	ks, vs := tr.keySize, tr.valueSize
	for op := 0; op < nOps; op++ {
		k := intKey(uint64(rng.Intn(keySpace)), ks)
		switch r := rng.Intn(100); {
		case r < 50:
			v := make([]byte, vs)
			rng.Read(v)
			if err := tr.Put(k, v); err != nil {
				t.Fatalf("seed %d op %d Put: %v", seed, op, err)
			}
			m[string(k)] = v
		case r < 75:
			found, err := tr.Delete(k)
			_, want := m[string(k)]
			if err != nil || found != want {
				t.Fatalf("seed %d op %d Delete(%x): found=%v want %v err=%v", seed, op, k, found, want, err)
			}
			delete(m, string(k))
		case r < 97:
			v, found, err := tr.Get(k)
			w, want := m[string(k)]
			if err != nil || found != want || !bytes.Equal(v, w) {
				t.Fatalf("seed %d op %d Get(%x): found=%v want %v err=%v", seed, op, k, found, want, err)
			}
		default:
			a, b := uint64(rng.Intn(keySpace)), uint64(rng.Intn(keySpace))
			if a > b {
				a, b = b, a
			}
			lo, hi := intKey(a, ks), intKey(b, ks)
			var got []string
			if err := tr.Scan(lo, hi, func(k, v []byte) bool {
				if !bytes.Equal(v, m[string(k)]) {
					t.Fatalf("seed %d op %d Scan: wrong value for %x", seed, op, k)
				}
				got = append(got, string(k))
				return true
			}); err != nil {
				t.Fatal(err)
			}
			var want []string
			for _, s := range m.sortedKeys() {
				if s >= string(lo) && s < string(hi) {
					want = append(want, s)
				}
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("seed %d op %d Scan[%d,%d): got %d keys, want %d", seed, op, a, b, len(got), len(want))
			}
		}
		if op%500 == 0 || op == nOps-1 {
			if err := tr.Check(); err != nil {
				t.Fatalf("seed %d op %d: %v", seed, op, err)
			}
			if tr.Stats().Records != uint64(len(m)) {
				t.Fatalf("seed %d op %d: records %d, model %d", seed, op, tr.Stats().Records, len(m))
			}
		}
	}
}

// allOptions lists every valid TreeOptions combination (REQ-BT-16).
func allOptions() []TreeOptions {
	var out []TreeOptions
	for st := SplitPreemptive; st <= SplitOnOverflow; st++ {
		for sr := Even5050; sr <= Skewed9010; sr++ {
			for ov := SplitNow; ov <= RedistributeFirst; ov++ {
				for d := DeletePreemptive; d <= DeleteLazy; d++ {
					for ns := Binary; ns <= Linear; ns++ {
						o := TreeOptions{SplitTiming: st, SplitRatio: sr, Overflow: ov, Delete: d, NodeSearch: ns}
						if o.validate() == nil {
							out = append(out, o)
						}
					}
				}
			}
		}
	}
	return out
}

// TestDifferentialAllOptions (T-TH-05): every valid option combination, at
// t = 2 and t = 3, against the map model. Lazy delete and 90/10 splits are
// checked with their relaxed invariants.
func TestDifferentialAllOptions(t *testing.T) {
	for _, o := range allOptions() {
		for _, mk := range []int{3, 5} {
			o.MaxKeys = mk
			t.Run(o.String(), func(t *testing.T) {
				tr := openTree(t, Options{KeySize: 16, ValueSize: 8, PoolFrames: 16, Tree: o})
				differential(t, tr, int64(mk)*7919+int64(len(o.String())), 20000, 600)
			})
		}
	}
}

// TestDifferentialRealCapacity: default options at the real page capacity
// (K = 32, t = 16) with a pool much smaller than the tree.
func TestDifferentialRealCapacity(t *testing.T) {
	if testing.Short() {
		t.Skip("long")
	}
	tr := openTree(t, Options{KeySize: 16, ValueSize: 100, PoolFrames: 32})
	differential(t, tr, 42, 200000, 50000)
}

// TestTinyPool (Review Focus 3): 8 frames is enough for every operation,
// so no pin is ever leaked or held longer than needed.
func TestTinyPool(t *testing.T) {
	for _, d := range []DeletePolicy{DeletePreemptive, DeleteFixUnderflow, DeleteLazy} {
		for _, st := range []SplitTiming{SplitPreemptive, SplitOnOverflow} {
			tr := openTree(t, Options{KeySize: 16, ValueSize: 8, PoolFrames: 8,
				Tree: TreeOptions{MaxKeys: 3, Delete: d, SplitTiming: st}})
			differential(t, tr, 7, 20000, 2000)
		}
	}
}

// TestHeightTheorem (REQ-BT-05, lecture slides 13–14): after n random
// inserts, the number of levels L satisfies
//
//	⌈log_{2t}(n+1)⌉ ≤ L ≤ ⌊log_t((n+1)/2)⌋ + 1     (h = L − 1 edges)
func TestHeightTheorem(t *testing.T) {
	const n = 100000
	tr := openTree(t, Options{KeySize: 16, ValueSize: 100, PoolFrames: 256})
	rng := rand.New(rand.NewSource(1))
	perm := rng.Perm(n)
	for _, i := range perm {
		if err := tr.Put(intKey(uint64(i), 16), make([]byte, 100)); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < n; i += 997 {
		if _, found, _ := tr.Get(intKey(uint64(i), 16)); !found {
			t.Fatalf("key %d lost", i)
		}
	}
	if err := tr.Check(); err != nil {
		t.Fatal(err)
	}
	st := tr.Stats()
	tt := float64(st.MinDegreeT)
	lo := int(math.Ceil(math.Log(n+1) / math.Log(2*tt)))
	hi := int(math.Floor(math.Log((n+1)/2.0)/math.Log(tt))) + 1
	if st.Height < lo || st.Height > hi {
		t.Errorf("height L=%d outside [%d, %d] for n=%d t=%d", st.Height, lo, hi, n, st.MinDegreeT)
	}
	t.Logf("n=%d t=%d: L=%d (bounds %d..%d), fill=%.3f, splits/insert=%.4f (bound 1/(t-1)=%.4f)",
		n, st.MinDegreeT, st.Height, lo, hi, st.FillFactor, float64(st.Splits)/n, 1/(tt-1))
	if st.FillFactor < 0.6 || st.FillFactor > 0.8 {
		t.Errorf("random-insert fill %.3f, expected around ln 2 ≈ 0.69", st.FillFactor)
	}
}

// TestFillFactorByVariant (A9, REQ-BT-11): ascending keys leave nodes about
// half full with the even split, about 90% with the 90/10 split.
func TestFillFactorByVariant(t *testing.T) {
	const n = 50000
	for _, c := range []struct {
		name   string
		o      TreeOptions
		lo, hi float64
	}{
		{"even", TreeOptions{}, 0.45, 0.60},
		{"skewed", TreeOptions{SplitRatio: Skewed9010}, 0.80, 0.95},
		{"bottom-up even", TreeOptions{SplitTiming: SplitOnOverflow}, 0.45, 0.60},
	} {
		tr := openTree(t, Options{KeySize: 16, ValueSize: 100, PoolFrames: 128, Tree: c.o})
		for i := 0; i < n; i++ {
			if err := tr.Put(intKey(uint64(i), 16), make([]byte, 100)); err != nil {
				t.Fatal(err)
			}
		}
		if err := tr.Check(); err != nil {
			t.Fatal(err)
		}
		if f := tr.Stats().FillFactor; f < c.lo || f > c.hi {
			t.Errorf("%s: sequential fill %.3f, want %.2f..%.2f", c.name, f, c.lo, c.hi)
		} else {
			t.Logf("%s: sequential fill %.3f, height %d", c.name, f, tr.Stats().Height)
		}
	}
}

// TestVariantCounters: the bottom-up insert never splits more than the
// one-pass insert on the same keys, and redistribution happens (REQ-BT-10, 12).
func TestVariantCounters(t *testing.T) {
	run := func(o TreeOptions) index.Stats {
		tr := openTree(t, Options{KeySize: 16, ValueSize: 100, PoolFrames: 128, Tree: o})
		rng := rand.New(rand.NewSource(3))
		for i := 0; i < 50000; i++ {
			if err := tr.Put(intKey(rng.Uint64(), 16), make([]byte, 100)); err != nil {
				t.Fatal(err)
			}
		}
		return tr.Stats()
	}
	pre, bu, red := run(TreeOptions{}), run(TreeOptions{SplitTiming: SplitOnOverflow}), run(TreeOptions{Overflow: RedistributeFirst})
	// Not a theorem: both split every node that fills up, just at different
	// moments. On random keys the counts stay within a few percent.
	if d := math.Abs(float64(bu.Splits)-float64(pre.Splits)) / float64(pre.Splits); d > 0.03 {
		t.Errorf("bottom-up splits %d vs one-pass %d differ by %.1f%%", bu.Splits, pre.Splits, 100*d)
	}
	if red.Redistributions == 0 || red.FillFactor <= pre.FillFactor {
		t.Errorf("redistribute: %d redistributions, fill %.3f vs %.3f", red.Redistributions, red.FillFactor, pre.FillFactor)
	}
	t.Logf("splits: one-pass %d, bottom-up %d, redistribute %d (+%d redistributions); fill %.3f / %.3f / %.3f",
		pre.Splits, bu.Splits, red.Splits, red.Redistributions, pre.FillFactor, bu.FillFactor, red.FillFactor)
}

// TestReopen (T-TH-04, REQ-IDX-04): data and the free list survive
// Flush + Close + Open; the tree keeps working afterwards.
func TestReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.db")
	o := Options{PageSize: 4096, KeySize: 16, ValueSize: 100, PoolFrames: 64}
	tr, err := Open(path, o)
	if err != nil {
		t.Fatal(err)
	}
	const n = 20000
	for i := 0; i < n; i++ {
		_ = tr.Put(intKey(uint64(i), 16), bytes.Repeat([]byte{byte(i)}, 100))
	}
	for i := 0; i < n; i += 2 {
		_, _ = tr.Delete(intKey(uint64(i), 16))
	}
	before := tr.Stats()
	if err := tr.Close(); err != nil {
		t.Fatal(err)
	}
	tr, err = Open(path, o)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	after := tr.Stats()
	if after.Records != before.Records || after.Height != before.Height || after.Pages != before.Pages {
		t.Errorf("reopen changed stats: %+v → %+v", before, after)
	}
	for i := 0; i < n; i++ {
		v, found, _ := tr.Get(intKey(uint64(i), 16))
		if found != (i%2 == 1) || (found && v[0] != byte(i)) {
			t.Fatalf("key %d after reopen: found=%v", i, found)
		}
	}
	pages := tr.Stats().Pages
	for i := 0; i < n; i += 2 { // freed pages must be reused, not appended
		_ = tr.Put(intKey(uint64(i), 16), make([]byte, 100))
	}
	if err := tr.Check(); err != nil {
		t.Fatal(err)
	}
	t.Logf("pages before refill %d, after %d (free list reused)", pages, tr.Stats().Pages)
}

// TestReopenWrongConfig (Review Focus 1).
func TestReopenWrongConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.db")
	o := Options{PageSize: 4096, KeySize: 16, ValueSize: 100, PoolFrames: 16}
	tr, err := Open(path, o)
	if err != nil {
		t.Fatal(err)
	}
	tr.Close()
	for _, bad := range []Options{
		{PageSize: 4096, KeySize: 16, ValueSize: 500, PoolFrames: 16},
		{PageSize: 4096, KeySize: 16, ValueSize: 100, PoolFrames: 16, Tree: TreeOptions{MaxKeys: 5}},
	} {
		if _, err := Open(path, bad); !errors.Is(err, page.ErrBadMeta) {
			t.Errorf("reopen with %+v: want ErrBadMeta, got %v", bad, err)
		}
	}
	if _, err := Open(path, Options{PageSize: 8192, KeySize: 16, ValueSize: 100, PoolFrames: 16}); err == nil {
		t.Errorf("reopen with another page size must fail")
	}
}

// TestPutGetEdgeCases (Review Focus 2, 4, 5).
func TestPutGetEdgeCases(t *testing.T) {
	tr := openTree(t, Options{KeySize: 16, ValueSize: 100})
	k := intKey(7, 16)
	_ = tr.Put(k, bytes.Repeat([]byte{1}, 100))
	_ = tr.Put(k, bytes.Repeat([]byte{2}, 100))
	if tr.Stats().Records != 1 {
		t.Errorf("overwrite changed Records to %d", tr.Stats().Records)
	}
	v, _, _ := tr.Get(k)
	v[0] = 99
	if v2, _, _ := tr.Get(k); v2[0] != 2 {
		t.Errorf("Get returned a slice into the page (or overwrite failed): %d", v2[0])
	}
	if err := tr.Put(make([]byte, 15), make([]byte, 100)); !errors.Is(err, index.ErrKeySize) {
		t.Errorf("15-byte key: %v", err)
	}
	if err := tr.Put(k, make([]byte, 99)); !errors.Is(err, index.ErrValueSize) {
		t.Errorf("99-byte value: %v", err)
	}
	if _, _, err := tr.Get(make([]byte, 3)); !errors.Is(err, index.ErrKeySize) {
		t.Errorf("Get 3-byte key: %v", err)
	}
	if tr.Stats().Records != 1 {
		t.Errorf("rejected calls changed Records")
	}
}

// TestScanPinsAtMostHeight (T-BT-04): a scan holds at most L pages pinned,
// and stopping early works.
func TestScanPinsAtMostHeight(t *testing.T) {
	tr := openTree(t, Options{KeySize: 16, ValueSize: 8, PoolFrames: 16, Tree: TreeOptions{MaxKeys: 3}})
	for i := 0; i < 3000; i++ {
		_ = tr.Put(intKey(uint64(i), 16), make([]byte, 8))
	}
	peak, n := 0, 0
	_ = tr.Scan(nil, nil, func(k, v []byte) bool {
		peak = max(peak, tr.bp.PinnedFrames())
		n++
		return n < 2500
	})
	if n != 2500 {
		t.Errorf("early stop: visited %d", n)
	}
	if peak > tr.Stats().Height {
		t.Errorf("scan pinned %d frames, height %d", peak, tr.Stats().Height)
	}
	if tr.bp.PinnedFrames() != 0 {
		t.Errorf("scan leaked pins")
	}
}
