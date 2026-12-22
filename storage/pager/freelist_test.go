package pager

import (
	"encoding/binary"
	"errors"
	"path/filepath"
	"sort"
	"testing"
)

// openNew opens a fresh -4096byte-page file in a temp dir and closes it
// when the test ends. It returns the pager and the file's path.
func openNew(t *testing.T) (*Pager, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	p, err := Open(path, Options{PageSize: 4096})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { p.Close() })
	return p, path
}

// allocN calls Alloc n times and returns the ids in order.
func allocN(t *testing.T, p *Pager, n int) []PageID {
	t.Helper()
	ids := make([]PageID, n)
	for i := range ids {
		id, err := p.Alloc()
		if err != nil {
			t.Fatalf("Alloc #%d: %v", i, err)
		}
		ids[i] = id
	}
	return ids
}

// sorted returns a sorted copy, so two id lists can be compared as sets.
func sorted(ids []PageID) []PageID {
	out := append([]PageID(nil), ids...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func equalIDs(a, b []PageID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestAllocNeverZeroNeverRepeats (T-PAGER-03): page 0 is the meta page, so
// Alloc must never hand it out, and must never hand out the same page twice
// while it is in use.
func TestAllocNeverZeroNeverRepeats(t *testing.T) {
	p, _ := openNew(t)
	const n = 10000
	seen := make(map[PageID]bool, n)
	for _, id := range allocN(t, p, n) {
		if id == 0 {
			t.Fatalf("Alloc returned page 0 (the meta page)")
		}
		if seen[id] {
			t.Fatalf("Alloc returned page %d twice", id)
		}
		seen[id] = true
	}
	if got := p.NumPages(); got != n+1 {
		t.Errorf("after %d Allocs: want NumPages = %d (meta + %d), got %d", n, n+1, n, got)
	}
	if got, want := p.FileBytes(), int64(n+1)*4096; got != want {
		t.Errorf("after %d Allocs: want FileBytes = %d, got %d", n, want, got)
	}
}

// TestReadNeverWrittenIsZero (T-PAGER-07, first half): a page that was
// allocated by growing the file but never written reads back as all zeros.
func TestReadNeverWrittenIsZero(t *testing.T) {
	p, _ := openNew(t)
	id := allocN(t, p, 1)[0]
	buf := make([]byte, 4096)
	for i := range buf {
		buf[i] = 0xFF // so a ReadPage that does nothing cannot pass
	}
	if err := p.ReadPage(id, buf); err != nil {
		t.Fatalf("ReadPage(%d): %v", id, err)
	}
	for i, b := range buf {
		if b != 0 {
			t.Fatalf("never-written page %d: byte %d = %#x, want 0", id, i, b)
		}
	}
}

// TestFreeMetaRejected: freeing page 0 would let Alloc hand out the meta
// page and destroy the tree's root pointer, so it must be refused.
func TestFreeMetaRejected(t *testing.T) {
	p, _ := openNew(t)
	if err := p.Free(0); !errors.Is(err, ErrFreeMeta) {
		t.Errorf("Free(0): want ErrFreeMeta, got %v", err)
	}
	if err := p.Free(PageID(p.NumPages())); !errors.Is(err, ErrPageOutOfRange) {
		t.Errorf("Free(NumPages): want ErrPageOutOfRange, got %v", err)
	}
	if head, count := p.FreeList(); head != 0 || count != 0 {
		t.Errorf("after rejected Frees: want empty free list, got head=%d count=%d", head, count)
	}
}

// TestFreeThenAllocReuses (T-PAGER-04): Alloc takes pages from the free list
// before growing the file, so deleting data does not leak space forever.
func TestFreeThenAllocReuses(t *testing.T) {
	p, _ := openNew(t)
	ids := allocN(t, p, 20)
	freed := []PageID{}
	for i := 0; i < 20; i += 2 { // free every other page: 10 pages
		if err := p.Free(ids[i]); err != nil {
			t.Fatalf("Free(%d): %v", ids[i], err)
		}
		freed = append(freed, ids[i])
	}
	if _, count := p.FreeList(); count != 10 {
		t.Errorf("after 10 Frees: want free count 10, got %d", count)
	}

	before := p.NumPages()
	got := allocN(t, p, 10)
	if !equalIDs(sorted(got), sorted(freed)) {
		t.Errorf("reused pages:\n want (any order) %v\n got %v", sorted(freed), sorted(got))
	}
	if p.NumPages() != before {
		t.Errorf("reusing freed pages grew the file: NumPages %d → %d", before, p.NumPages())
	}
	if head, count := p.FreeList(); head != 0 || count != 0 {
		t.Errorf("after reusing all: want empty free list, got head=%d count=%d", head, count)
	}

	// Free list empty again: the next Alloc must grow the file.
	if id := allocN(t, p, 1)[0]; id != PageID(before) {
		t.Errorf("Alloc with empty free list: want new page %d, got %d", before, id)
	}
}

// TestFreeListIsLIFO: the free list is a stack. The page freed last is
// reused first, because only the head is known without reading more pages.
func TestFreeListIsLIFO(t *testing.T) {
	p, _ := openNew(t)
	ids := allocN(t, p, 3) // 1, 2, 3
	for _, id := range ids {
		if err := p.Free(id); err != nil {
			t.Fatalf("Free(%d): %v", id, err)
		}
	}
	got := allocN(t, p, 3)
	want := []PageID{ids[2], ids[1], ids[0]}
	if !equalIDs(got, want) {
		t.Errorf("Alloc order after Free %v: want %v (last freed first), got %v", ids, want, got)
	}
}

// TestFreePageFormat checks the on-disk format of a freed page: byte 0 is
// page_type 10 (freelist) and bytes 16..23 (aux1) hold the next free id,
// little-endian, with 0 marking the end of the chain.
func TestFreePageFormat(t *testing.T) {
	p, _ := openNew(t)
	ids := allocN(t, p, 2)
	a, b := ids[0], ids[1]
	if err := p.Free(a); err != nil { // chain: a → end
		t.Fatal(err)
	}
	if err := p.Free(b); err != nil { // chain: b → a → end
		t.Fatal(err)
	}
	if head, count := p.FreeList(); head != b || count != 2 {
		t.Fatalf("FreeList: want head=%d count=2, got head=%d count=%d", b, head, count)
	}

	buf := make([]byte, 4096)
	check := func(id, wantNext PageID) {
		t.Helper()
		if err := p.ReadPage(id, buf); err != nil {
			t.Fatalf("ReadPage(%d): %v", id, err)
		}
		if buf[0] != 10 {
			t.Errorf("free page %d: page_type = %d, want 10", id, buf[0])
		}
		if next := PageID(binary.LittleEndian.Uint64(buf[16:24])); next != wantNext {
			t.Errorf("free page %d: next = %d, want %d", id, next, wantNext)
		}
	}
	check(b, a)
	check(a, 0)
}

// TestAllocFromFreeListCountsRead: popping the free list must read the head
// page to learn the next id. That read is real I/O and must show up in
// IOStats, or the benchmark under-reports the cost of reusing space.
func TestAllocFromFreeListCountsRead(t *testing.T) {
	p, _ := openNew(t)
	id := allocN(t, p, 1)[0]
	if err := p.Free(id); err != nil {
		t.Fatal(err)
	}
	before := p.IOStats()
	allocN(t, p, 1)
	after := p.IOStats()
	if d := after.Reads - before.Reads; d != 1 {
		t.Errorf("Alloc from free list: want exactly 1 page read, got %d", d)
	}
}

// TestFreeListSurvivesReopen (T-PAGER-05): the chain lives inside the free
// pages on disk. Only head and count live in memory, and the index saves
// them in the meta page. Given those two numbers after reopening, the pager
// recovers the whole list.
func TestFreeListSurvivesReopen(t *testing.T) {
	p, path := openNew(t)
	ids := allocN(t, p, 8)
	freed := ids[1:6] // 5 pages
	for _, id := range freed {
		if err := p.Free(id); err != nil {
			t.Fatalf("Free(%d): %v", id, err)
		}
	}
	head, count := p.FreeList()
	if err := p.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	p2, err := Open(path, Options{PageSize: 4096})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer p2.Close()
	p2.RestoreFreeList(head, count)

	before := p2.NumPages()
	got := allocN(t, p2, 5)
	if !equalIDs(sorted(got), sorted(freed)) {
		t.Errorf("after reopen:\n want (any order) %v\n got %v", sorted(freed), sorted(got))
	}
	if p2.NumPages() != before {
		t.Errorf("reopened free list not used: NumPages %d → %d", before, p2.NumPages())
	}
}
