package page

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand"
	"testing"
)

const testPageSize = 4096

// newPage returns a fresh 4096-byte B-tree node page with the given cell size.
func newPage(t *testing.T, cellSize int) []byte {
	t.Helper()
	buf := make([]byte, testPageSize)
	Init(buf, TypeBTreeNode, 7, cellSize)
	return buf
}

// cellOf returns a cellSize-byte cell filled with byte c, easy to recognise.
func cellOf(c byte, cellSize int) []byte {
	return bytes.Repeat([]byte{c}, cellSize)
}

// u16 reads a raw little-endian uint16 header field at off.
func u16(buf []byte, off int) int { return int(binary.LittleEndian.Uint16(buf[off:])) }

// TestInitHeader: Init produces an empty page whose header fields sit at the
// SPEC §5.2 byte offsets. Other code (the checker, a hex dump during the
// demo) relies on these exact positions, so they are checked as raw bytes.
func TestInitHeader(t *testing.T) {
	buf := make([]byte, testPageSize)
	for i := range buf {
		buf[i] = 0xAA // garbage, as in a page reused from the free list
	}
	Init(buf, TypeBTreeNode, 57, 20)

	if Type(buf) != TypeBTreeNode || buf[0] != 2 {
		t.Errorf("type: want %d at byte 0, got Type=%d byte0=%d", TypeBTreeNode, Type(buf), buf[0])
	}
	if IsLeaf(buf) || buf[1] != 0 {
		t.Errorf("flags: a new page is not a leaf until SetLeaf; byte1=%#x", buf[1])
	}
	if CellCount(buf) != 0 || u16(buf, 2) != 0 {
		t.Errorf("cell_count: want 0, got %d", CellCount(buf))
	}
	if got := u16(buf, 4); got != HeaderSize {
		t.Errorf("free_start @4: want %d (end of header, no slots yet), got %d", HeaderSize, got)
	}
	if got := u16(buf, 6); got != testPageSize {
		t.Errorf("free_end @6: want %d (cells grow down from the end), got %d", testPageSize, got)
	}
	if ID(buf) != 57 || binary.LittleEndian.Uint64(buf[8:]) != 57 {
		t.Errorf("page_id @8: want 57, got %d", ID(buf))
	}
	if Aux1(buf) != 0 || Aux2(buf) != 0 {
		t.Errorf("aux1/aux2: want 0 after Init, got %d/%d", Aux1(buf), Aux2(buf))
	}
	if got := u16(buf, 36); got != 0 {
		t.Errorf("frag_bytes @36: want 0, got %d", got)
	}
	if CellSize(buf) != 20 || u16(buf, 38) != 20 {
		t.Errorf("cell_size @38: want 20, got %d", CellSize(buf))
	}
	if got := FreeSpace(buf); got != testPageSize-HeaderSize {
		t.Errorf("FreeSpace: want %d, got %d", testPageSize-HeaderSize, got)
	}
	// Init must clear the body too, so stale bytes never look like cells.
	for i := HeaderSize; i < testPageSize; i++ {
		if buf[i] != 0 {
			t.Fatalf("byte %d not cleared by Init: %#x", i, buf[i])
		}
	}
}

// TestHeaderSetters: leaf flag and aux fields round-trip, and SetLeaf only
// touches bit 0 of flags.
func TestHeaderSetters(t *testing.T) {
	buf := newPage(t, 20)
	buf[1] = 0b1000_0000 // some other flag bit already set
	SetLeaf(buf, true)
	if !IsLeaf(buf) || buf[1] != 0b1000_0001 {
		t.Errorf("SetLeaf(true): want flags 0x81, got %#x", buf[1])
	}
	SetLeaf(buf, false)
	if IsLeaf(buf) || buf[1] != 0b1000_0000 {
		t.Errorf("SetLeaf(false): want flags 0x80, got %#x", buf[1])
	}

	SetAux1(buf, 1<<40+3) // rightmost child: a large id must survive 8 bytes
	SetAux2(buf, 99)
	if Aux1(buf) != 1<<40+3 || binary.LittleEndian.Uint64(buf[16:]) != 1<<40+3 {
		t.Errorf("aux1 @16: want %d, got %d", uint64(1<<40+3), Aux1(buf))
	}
	if Aux2(buf) != 99 || binary.LittleEndian.Uint64(buf[24:]) != 99 {
		t.Errorf("aux2 @24: want 99, got %d", Aux2(buf))
	}
}

// TestInsertKeepsSlotOrder (T-PAGE-02): the slot array is kept in key order,
// whatever order the cells physically sit in. This is what lets a B-tree node
// binary-search its keys without ever moving cell bytes.
func TestInsertKeepsSlotOrder(t *testing.T) {
	const cs = 8
	buf := newPage(t, cs)
	steps := []struct {
		at int
		c  byte
	}{{0, 'b'}, {1, 'd'}, {0, 'a'}, {2, 'c'}}
	for _, s := range steps {
		if err := InsertCell(buf, s.at, cellOf(s.c, cs)); err != nil {
			t.Fatalf("InsertCell(%d, %q): %v", s.at, s.c, err)
		}
	}
	if CellCount(buf) != 4 {
		t.Fatalf("CellCount: want 4, got %d", CellCount(buf))
	}
	for i, want := range []byte("abcd") {
		if got := Cell(buf, i); !bytes.Equal(got, cellOf(want, cs)) {
			t.Errorf("Cell(%d): want %q×%d, got %q", i, want, cs, got)
		}
	}
	// Each insert costs cellSize + 2 bytes: the cell and its slot.
	if got, want := FreeSpace(buf), testPageSize-HeaderSize-4*(cs+2); got != want {
		t.Errorf("FreeSpace after 4 inserts: want %d, got %d", want, got)
	}
}

// TestCellIsSliceNotCopy: Cell returns a view into the page buffer, so the
// B-tree can read and update a key or child pointer in place, with no
// allocation per access.
func TestCellIsSliceNotCopy(t *testing.T) {
	buf := newPage(t, 8)
	if err := InsertCell(buf, 0, cellOf('x', 8)); err != nil {
		t.Fatal(err)
	}
	Cell(buf, 0)[0] = 'Y'
	if Cell(buf, 0)[0] != 'Y' {
		t.Errorf("writing through Cell(0) did not change the page: Cell must not copy")
	}
}

// TestInsertRejectsBadInput: wrong cell length or slot index is a caller bug
// and must fail loudly instead of corrupting the page.
func TestInsertRejectsBadInput(t *testing.T) {
	buf := newPage(t, 8)
	if err := InsertCell(buf, 0, make([]byte, 7)); !errors.Is(err, ErrCellSize) {
		t.Errorf("7-byte cell into an 8-byte-cell page: want ErrCellSize, got %v", err)
	}
	if err := InsertCell(buf, 1, cellOf('a', 8)); !errors.Is(err, ErrSlotIndex) {
		t.Errorf("InsertCell at 1 into an empty page: want ErrSlotIndex, got %v", err)
	}
	if CellCount(buf) != 0 {
		t.Errorf("rejected inserts changed CellCount to %d", CellCount(buf))
	}
}

// TestDeleteAndCompact (T-PAGE-03): DeleteCell removes the slot at once but
// leaves a hole in the cell area (frag_bytes). Compact moves the cells
// together so the free space is one contiguous gap again, without changing
// what any slot reads.
func TestDeleteAndCompact(t *testing.T) {
	const cs = 16
	buf := newPage(t, cs)
	for i, c := range []byte("abcde") {
		if err := InsertCell(buf, i, cellOf(c, cs)); err != nil {
			t.Fatal(err)
		}
	}
	freeBefore := FreeSpace(buf)

	DeleteCell(buf, 2) // remove 'c'
	assertCells(t, buf, "abde", cs)
	if got := FreeSpace(buf); got != freeBefore+cs+2 {
		t.Errorf("FreeSpace after delete: want %d (+cell +slot), got %d", freeBefore+cs+2, got)
	}
	if got := u16(buf, 36); got != cs {
		t.Errorf("frag_bytes after delete: want %d (the hole), got %d", cs, got)
	}

	Compact(buf)
	assertCells(t, buf, "abde", cs)
	if got := u16(buf, 36); got != 0 {
		t.Errorf("frag_bytes after Compact: want 0, got %d", got)
	}
	if gap := u16(buf, 6) - u16(buf, 4); gap != FreeSpace(buf) {
		t.Errorf("after Compact the gap free_end-free_start = %d must equal FreeSpace = %d", gap, FreeSpace(buf))
	}
}

// TestPageFull (T-PAGE-04): with 124-byte cells, each insert needs 126 bytes
// (cell + slot). 4056 / 126 = 32.19, so exactly 32 fit and the 33rd fails.
// This is the K = ⌊(P − 40) / (cell + 2)⌋ formula from the report, measured.
func TestPageFull(t *testing.T) {
	const cs = 124
	buf := newPage(t, cs)
	for i := 0; i < 32; i++ {
		if err := InsertCell(buf, i, cellOf(byte(i), cs)); err != nil {
			t.Fatalf("insert #%d of 32: %v", i+1, err)
		}
	}
	if got := FreeSpace(buf); got != 4056-32*126 {
		t.Errorf("FreeSpace with 32 cells: want %d, got %d", 4056-32*126, got)
	}
	if err := InsertCell(buf, 32, cellOf('z', cs)); !errors.Is(err, ErrPageFull) {
		t.Errorf("33rd insert: want ErrPageFull, got %v", err)
	}
	if CellCount(buf) != 32 {
		t.Errorf("failed insert changed CellCount to %d", CellCount(buf))
	}
}

// TestInsertCompactsWhenFragmented: a full page with one deleted cell has
// room for one more cell, but only as scattered holes. InsertCell must
// compact first instead of reporting ErrPageFull.
func TestInsertCompactsWhenFragmented(t *testing.T) {
	const cs = 124
	buf := newPage(t, cs)
	for i := 0; i < 32; i++ {
		if err := InsertCell(buf, i, cellOf(byte('A'+i), cs)); err != nil {
			t.Fatal(err)
		}
	}
	DeleteCell(buf, 10) // free space now: 24 contiguous + 124 hole + 2 slot
	if err := InsertCell(buf, 10, cellOf('!', cs)); err != nil {
		t.Fatalf("insert into a fragmented page with enough total space: %v", err)
	}
	if got := Cell(buf, 10); !bytes.Equal(got, cellOf('!', cs)) {
		t.Errorf("Cell(10) after compacting insert: got %q...", got[:4])
	}
	if got := Cell(buf, 31); !bytes.Equal(got, cellOf(byte('A'+31), cs)) {
		t.Errorf("Cell(31) moved wrongly during compaction: got %q...", got[:4])
	}
}

// TestRandomInsertDeleteMatchesModel: 1,000 random inserts and deletes,
// checked after every step against a plain [][]byte. The page must read
// exactly like the model, and FreeSpace must equal what the model predicts.
func TestRandomInsertDeleteMatchesModel(t *testing.T) {
	const cs = 20
	rng := rand.New(rand.NewSource(1)) // fixed seed: a failure is reproducible
	buf := newPage(t, cs)
	var model [][]byte

	for step := 0; step < 1000; step++ {
		if len(model) > 0 && rng.Intn(3) == 0 { // ~1/3 deletes
			i := rng.Intn(len(model))
			DeleteCell(buf, i)
			model = append(model[:i], model[i+1:]...)
		} else {
			i := rng.Intn(len(model) + 1)
			cell := make([]byte, cs)
			rng.Read(cell)
			err := InsertCell(buf, i, cell)
			fits := testPageSize-HeaderSize-(len(model)+1)*(cs+2) >= 0
			switch {
			case fits && err != nil:
				t.Fatalf("step %d: insert should fit (%d cells), got %v", step, len(model), err)
			case !fits && !errors.Is(err, ErrPageFull):
				t.Fatalf("step %d: page holds %d cells, want ErrPageFull, got %v", step, len(model), err)
			case fits:
				model = append(model[:i], append([][]byte{cell}, model[i:]...)...)
			}
		}

		if CellCount(buf) != len(model) {
			t.Fatalf("step %d: CellCount %d, model %d", step, CellCount(buf), len(model))
		}
		for i := range model {
			if !bytes.Equal(Cell(buf, i), model[i]) {
				t.Fatalf("step %d: Cell(%d) differs from model", step, i)
			}
		}
		if got, want := FreeSpace(buf), testPageSize-HeaderSize-len(model)*(cs+2); got != want {
			t.Fatalf("step %d: FreeSpace %d, model says %d", step, got, want)
		}
	}
}

// assertCells checks that the page's cells, in slot order, are the bytes of
// want, each repeated cellSize times.
func assertCells(t *testing.T, buf []byte, want string, cellSize int) {
	t.Helper()
	if CellCount(buf) != len(want) {
		t.Fatalf("CellCount: want %d, got %d", len(want), CellCount(buf))
	}
	for i := range want {
		if got := Cell(buf, i); !bytes.Equal(got, cellOf(want[i], cellSize)) {
			t.Errorf("Cell(%d): want %s, got %s", i, fmt.Sprintf("%q", want[i]), fmt.Sprintf("%q", got[0]))
		}
	}
}
