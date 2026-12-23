package page

import (
	"errors"
	"testing"
)

// TestChecksumDetectsBitFlip (T-PAGE-05): one flipped bit anywhere,
// including inside the checksum field itself, is detected.
func TestChecksumDetectsBitFlip(t *testing.T) {
	buf := make([]byte, 4096)
	Init(buf, TypeBTreeNode, 3, 20)
	_ = InsertCell(buf, 0, cellOf('k', 20))
	SetChecksum(buf)
	if err := VerifyChecksum(buf); err != nil {
		t.Fatalf("fresh checksum: %v", err)
	}
	for _, bit := range []int{0, 33 * 8, 4095*8 + 7} {
		buf[bit/8] ^= 1 << (bit % 8)
		if err := VerifyChecksum(buf); !errors.Is(err, ErrChecksum) {
			t.Errorf("bit %d flipped: want ErrChecksum, got %v", bit, err)
		}
		buf[bit/8] ^= 1 << (bit % 8) // restore
	}
}

// TestMetaRoundTrip (T-PAGE-07): every field survives encode/decode, and a
// damaged magic is reported as ErrBadMeta even with a valid checksum.
func TestMetaRoundTrip(t *testing.T) {
	m := Meta{Engine: EngineBTree, PageSize: 8192, KeySize: 16, ValueSize: 100,
		RootPage: 1 << 33, Height: 4, RecordCount: 123456789, FreelistHead: 77, FreelistCount: 5}
	m.OptionsHash[0], m.OptionsHash[31] = 0xAB, 0xCD
	buf := make([]byte, 8192)
	EncodeMeta(buf, m)
	if buf[0] != TypeMeta || string(buf[40:44]) != "BTDB" {
		t.Fatalf("header/magic not at SPEC offsets")
	}
	got, err := DecodeMeta(buf)
	if err != nil || got != m {
		t.Fatalf("round trip:\n want %+v\n  got %+v (err %v)", m, got, err)
	}
	buf[40] = 'X'
	SetChecksum(buf)
	if _, err := DecodeMeta(buf); !errors.Is(err, ErrBadMeta) {
		t.Errorf("bad magic: want ErrBadMeta, got %v", err)
	}
	buf[41] ^= 1 // corrupt without fixing the checksum
	if _, err := DecodeMeta(buf); !errors.Is(err, ErrChecksum) {
		t.Errorf("corrupt meta: want ErrChecksum, got %v", err)
	}
}

// TestCapacity (T-PAGE-06): the formulas give the SPEC's worked numbers,
// and the key-size sweep of RQ1 (lecture slide 6: fanout depends on the
// key size relative to the page size).
func TestCapacity(t *testing.T) {
	if k := BTreeMaxKeys(4096, 16, 100); k != 32 || MinDegree(k) != 16 {
		t.Errorf("B-tree 4096/16/100: want K=32 t=16, got K=%d t=%d", k, MinDegree(k))
	}
	if got := BPlusInternalMaxKeys(4096, 16); got != 156 {
		t.Errorf("B+tree internal: want 156, got %d", got)
	}
	if got := BPlusLeafMaxKeys(4096, 16, 100); got != 34 {
		t.Errorf("B+tree leaf: want 34, got %d", got)
	}
	for _, c := range []struct{ key, want int }{{8, 34}, {16, 32}, {64, 23}} {
		if got := BTreeMaxKeys(4096, c.key, 100); got != c.want {
			t.Errorf("key %d B: want K=%d, got %d", c.key, c.want, got)
		}
	}
	// A page built to exactly K cells really holds K and no more.
	K := BTreeMaxKeys(4096, 16, 100)
	buf := make([]byte, 4096)
	Init(buf, TypeBTreeNode, 1, 8+16+100)
	for i := 0; i < K; i++ {
		if err := InsertCell(buf, i, make([]byte, 124)); err != nil {
			t.Fatalf("cell %d of K=%d: %v", i+1, K, err)
		}
	}
	if err := InsertCell(buf, K, make([]byte, 124)); !errors.Is(err, ErrPageFull) {
		t.Errorf("cell K+1: want ErrPageFull, got %v", err)
	}
}
