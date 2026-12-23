package bufferpool

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"

	"github.com/vodinhphuc/dbbench/storage/page"
	"github.com/vodinhphuc/dbbench/storage/pager"
)

// setup opens a pager with nPages data pages already written (each a valid
// page with a checksum and its id in byte 100) and a pool of frames.
func setup(t *testing.T, frames, nPages int) (*Pool, *pager.Pager) {
	t.Helper()
	pg, err := pager.Open(filepath.Join(t.TempDir(), "t.db"), pager.Options{PageSize: 4096})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pg.Close() })
	buf := make([]byte, 4096)
	for i := 0; i < nPages; i++ {
		id, _ := pg.Alloc()
		page.Init(buf, page.TypeBTreeNode, uint64(id), 20)
		buf[100] = byte(id)
		page.SetChecksum(buf)
		if err := pg.WritePage(id, buf); err != nil {
			t.Fatal(err)
		}
	}
	bp, err := New(pg, frames)
	if err != nil {
		t.Fatal(err)
	}
	return bp, pg
}

func fetchUnpin(t *testing.T, bp *Pool, id pager.PageID) {
	t.Helper()
	f, err := bp.Fetch(id)
	if err != nil {
		t.Fatalf("Fetch(%d): %v", id, err)
	}
	if f.Data[100] != byte(id) {
		t.Fatalf("Fetch(%d) returned page with marker %d", id, f.Data[100])
	}
	bp.Unpin(f, false)
}

// TestHitDoesNotAllocate (T-BP-01): a cache hit is a map lookup and a pin,
// with zero heap allocations, so lookups on cached top levels are cheap.
func TestHitDoesNotAllocate(t *testing.T) {
	bp, _ := setup(t, 4, 1)
	fetchUnpin(t, bp, 1)
	allocs := testing.AllocsPerRun(100, func() {
		f, _ := bp.Fetch(1)
		bp.Unpin(f, false)
	})
	if allocs != 0 {
		t.Errorf("hit allocated %.1f times per Fetch, want 0", allocs)
	}
}

// TestClockVictim (T-BP-02): with 3 frames holding 1,2,3 and page 1 just
// used again, fetching 4 must evict page 2 (page 1 has its second chance).
func TestClockVictim(t *testing.T) {
	bp, _ := setup(t, 3, 4)
	for _, id := range []pager.PageID{1, 2, 3} {
		fetchUnpin(t, bp, id)
	}
	// The first sweep clears every ref bit; re-touch 1 so it survives.
	// Force one sweep so the bits reflect only what happens next.
	for i := range bp.frames {
		bp.frames[i].ref = false
	}
	fetchUnpin(t, bp, 1) // hit: ref(1) = true
	fetchUnpin(t, bp, 4) // miss: hand passes 1 (clears), evicts 2
	misses := bp.Stats().Misses
	fetchUnpin(t, bp, 1)
	if bp.Stats().Misses != misses {
		t.Errorf("page 1 was evicted despite its reference bit")
	}
	fetchUnpin(t, bp, 2)
	if bp.Stats().Misses != misses+1 {
		t.Errorf("page 2 should have been the victim (re-fetch must miss)")
	}
}

// TestNeverEvictPinned (T-BP-03): pinned frames are never victims.
func TestNeverEvictPinned(t *testing.T) {
	bp, _ := setup(t, 3, 4)
	for _, id := range []pager.PageID{1, 2, 3} {
		if _, err := bp.Fetch(id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := bp.Fetch(4); !errors.Is(err, ErrNoFreeFrame) {
		t.Errorf("all pinned: want ErrNoFreeFrame, got %v", err)
	}
	if bp.PinnedFrames() != 3 {
		t.Errorf("PinnedFrames = %d, want 3", bp.PinnedFrames())
	}
}

// TestDirtyWriteBack (T-BP-04): a modified page reaches the disk when its
// frame is evicted, with a valid checksum.
func TestDirtyWriteBack(t *testing.T) {
	bp, pg := setup(t, 3, 4)
	f, _ := bp.Fetch(1)
	f.Data[200] = 0x5A
	bp.Unpin(f, true)
	for _, id := range []pager.PageID{2, 3, 4, 2, 3, 4} { // push page 1 out
		fetchUnpin(t, bp, id)
	}
	if _, ok := bp.table[1]; ok {
		t.Fatalf("page 1 still cached; test did not force eviction")
	}
	buf := make([]byte, 4096)
	if err := pg.ReadPage(1, buf); err != nil {
		t.Fatal(err)
	}
	if buf[200] != 0x5A {
		t.Errorf("dirty change lost on eviction")
	}
	if err := page.VerifyChecksum(buf); err != nil {
		t.Errorf("written page: %v", err)
	}
	if bp.Stats().DirtyWritebacks != 1 {
		t.Errorf("DirtyWritebacks = %d, want 1", bp.Stats().DirtyWritebacks)
	}
}

// TestStatsAddUp (T-BP-05): Hits + Misses == Fetches, and every miss is
// exactly one physical read in the pager.
func TestStatsAddUp(t *testing.T) {
	bp, pg := setup(t, 4, 10)
	reads0 := pg.IOStats().Reads
	for i := 0; i < 200; i++ {
		fetchUnpin(t, bp, pager.PageID(1+(i*7)%10))
	}
	s := bp.Stats()
	if s.Hits+s.Misses+s.NewPages != s.Fetches {
		t.Errorf("hits %d + misses %d != fetches %d", s.Hits, s.Misses, s.Fetches)
	}
	if d := pg.IOStats().Reads - reads0; d != s.Misses {
		t.Errorf("pager reads %d != pool misses %d", d, s.Misses)
	}
}

// TestCorruptPageDetected: a page damaged on disk is refused on read.
func TestCorruptPageDetected(t *testing.T) {
	bp, pg := setup(t, 3, 1)
	buf := make([]byte, 4096)
	_ = pg.ReadPage(1, buf)
	buf[3000] ^= 0xFF
	_ = pg.WritePage(1, buf)
	if _, err := bp.Fetch(1); !errors.Is(err, page.ErrChecksum) {
		t.Errorf("corrupt page: want ErrChecksum, got %v", err)
	}
}

// TestNewPageAndFree: NewPage gives a zeroed pinned frame without reading
// the disk; FreePage drops it and returns the id to the free list.
func TestNewPageAndFree(t *testing.T) {
	bp, pg := setup(t, 3, 0)
	reads0 := pg.IOStats().Reads
	f, err := bp.NewPage()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(f.Data, make([]byte, 4096)) || pg.IOStats().Reads != reads0 {
		t.Errorf("NewPage must return zeros without a read")
	}
	id := f.ID
	if err := bp.FreePage(id); err == nil {
		t.Errorf("FreePage of a pinned page must fail")
	}
	bp.Unpin(f, true)
	if err := bp.FreePage(id); err != nil {
		t.Fatal(err)
	}
	if head, n := pg.FreeList(); head != id || n != 1 {
		t.Errorf("free list: head=%d n=%d, want %d 1", head, n, id)
	}
	if err := bp.FlushAll(); err != nil { // the dropped dirty frame must not be written over the free page
		t.Fatal(err)
	}
	buf := make([]byte, 4096)
	_ = pg.ReadPage(id, buf)
	if buf[0] != page.TypeFreelist {
		t.Errorf("freed page overwritten by a stale frame: type %d", buf[0])
	}
}
