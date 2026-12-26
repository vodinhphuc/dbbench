package btree

import (
	"bytes"
	"encoding/binary"

	"github.com/vodinhphuc/dbbench/storage/bufferpool"
	"github.com/vodinhphuc/dbbench/storage/page"
	"github.com/vodinhphuc/dbbench/storage/pager"
)

// A node is one slotted page (SPEC §5.0 Fig. 3). With n keys it has n
// cells, each `child u64 LE | key | value`, where child is the subtree of
// keys smaller than this key; the rightmost child (n+1-th) is in aux1.
//
//	cells:  [c0|k0|v0] [c1|k1|v1] ... [c(n-1)|k(n-1)|v(n-1)]   aux1 = cn
//	child i < n is cell i's pointer; child n is aux1. Leaves: all zero.

func nkeys(buf []byte) int                   { return page.CellCount(buf) }
func isLeaf(buf []byte) bool                 { return page.IsLeaf(buf) }
func (t *Tree) key(buf []byte, i int) []byte { return page.Cell(buf, i)[8 : 8+t.keySize] }
func (t *Tree) val(buf []byte, i int) []byte { return page.Cell(buf, i)[8+t.keySize:] }
func kv(buf []byte, i int) []byte            { return page.Cell(buf, i)[8:] }

// child returns child pointer i (0 ≤ i ≤ n).
func child(buf []byte, i int) pager.PageID {
	if i == nkeys(buf) {
		return pager.PageID(page.Aux1(buf))
	}
	return pager.PageID(binary.LittleEndian.Uint64(page.Cell(buf, i)))
}

// setChild sets child pointer i (0 ≤ i ≤ n).
func setChild(buf []byte, i int, id pager.PageID) {
	if i == nkeys(buf) {
		page.SetAux1(buf, uint64(id))
		return
	}
	binary.LittleEndian.PutUint64(page.Cell(buf, i), uint64(id))
}

// cellChild and setCellChild access the child pointer of a raw cell.
func cellChild(cell []byte) pager.PageID        { return pager.PageID(binary.LittleEndian.Uint64(cell)) }
func setCellChild(cell []byte, id pager.PageID) { binary.LittleEndian.PutUint64(cell, uint64(id)) }

// makeCell builds a cell from a child pointer and a key+value slice.
func (t *Tree) makeCell(c pager.PageID, kvb []byte) []byte {
	cell := make([]byte, t.cellSize)
	binary.LittleEndian.PutUint64(cell, uint64(c))
	copy(cell[8:], kvb)
	return cell
}

// leafCell builds a leaf's cell (no child).
func (t *Tree) leafCell(key, value []byte) []byte {
	cell := make([]byte, t.cellSize)
	copy(cell[8:], key)
	copy(cell[8+t.keySize:], value)
	return cell
}

// search finds key in one node: the first slot i whose key is ≥ key, and
// whether it is equal. i is also the child to descend into when not found.
func (t *Tree) search(buf []byte, key []byte) (int, bool) {
	n := nkeys(buf)
	if t.opts.Tree.NodeSearch == Linear {
		for i := 0; i < n; i++ {
			if c := bytes.Compare(t.key(buf, i), key); c >= 0 {
				return i, c == 0
			}
		}
		return n, false
	}
	lo, hi := 0, n // invariant: keys[<lo] < key ≤ keys[≥hi]
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if bytes.Compare(t.key(buf, mid), key) < 0 {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo, lo < n && bytes.Equal(t.key(buf, lo), key)
}

// initNode formats a frame as an empty node.
func (t *Tree) initNode(f *bufferpool.Frame, leaf bool) {
	page.Init(f.Data, page.TypeBTreeNode, uint64(f.ID), t.cellSize)
	page.SetLeaf(f.Data, leaf)
}

// insertCell inserts into a node page; the node always has room here.
func insertCell(buf []byte, i int, cell []byte) {
	if err := page.InsertCell(buf, i, cell); err != nil {
		panic("btree: node page overflow: " + err.Error()) // capacity math is wrong if this fires
	}
}

// copyCell returns a copy of cell i (cells must be copied before the page
// they live in is changed).
func copyCell(buf []byte, i int) []byte { return append([]byte(nil), page.Cell(buf, i)...) }

// fetch, unpin, dirty and newNode wrap the pool so every node access is
// counted and every change is recorded.
func (t *Tree) fetch(id pager.PageID) (*bufferpool.Frame, error) { return t.bp.Fetch(id) }
func (t *Tree) dirty(f *bufferpool.Frame)                        { t.bp.MarkDirty(f) }

func (t *Tree) unpin(f *bufferpool.Frame) {
	for i := len(t.held) - 1; i >= 0; i-- { // almost always one of the last
		if t.held[i] == f {
			t.held = append(t.held[:i], t.held[i+1:]...)
			break
		}
	}
	t.bp.Unpin(f, false)
}

func (t *Tree) newNode(leaf bool) (*bufferpool.Frame, error) {
	f, err := t.bp.NewPage()
	if err != nil {
		return nil, err
	}
	t.initNode(f, leaf)
	return f, nil
}

// ---- page access for the algorithms (insert.go, delete.go, variants.go) ----
//
// read and alloc return a pinned node and never fail as far as the caller
// can see: a storage error panics with storageError, and the public
// operation (Get, Put, Delete) turns it back into an error with catch. The
// algorithms therefore read like the lecture's pseudocode. The rule that
// remains: every node from read / readChild / alloc needs one unpin.

type storageError struct{ err error }

// read is the lecture's DISK-READ.
func (t *Tree) read(id pager.PageID) *bufferpool.Frame { return t.hold(t.fetch(id)) }

// alloc is the lecture's ALLOCATE-NODE.
func (t *Tree) alloc(leaf bool) *bufferpool.Frame { return t.hold(t.newNode(leaf)) }

// readChild reads child i of x; x stays pinned.
func (t *Tree) readChild(x *bufferpool.Frame, i int) *bufferpool.Frame {
	return t.read(child(x.Data, i))
}

// goDown unpins x and reads its child i.
func (t *Tree) goDown(x *bufferpool.Frame, i int) *bufferpool.Frame {
	id := child(x.Data, i)
	t.unpin(x)
	return t.read(id)
}

// full reports whether x holds the maximum of 2t − 1 keys.
func (t *Tree) full(x *bufferpool.Frame) bool { return nkeys(x.Data) == t.maxKeys }

// freeNode unpins f and returns its page to the free list.
func (t *Tree) freeNode(f *bufferpool.Frame) {
	id := f.ID
	t.unpin(f)
	if err := t.bp.FreePage(id); err != nil {
		panic(storageError{err})
	}
}

// hold records a pinned frame, so catch can release it after an error.
func (t *Tree) hold(f *bufferpool.Frame, err error) *bufferpool.Frame {
	if err != nil {
		panic(storageError{err})
	}
	t.held = append(t.held, f)
	return f
}

// catch is deferred by the public operations. On a storageError it unpins
// what the operation still held (everything after the first mark frames)
// and stores the error in *err. Any other panic is a bug and continues.
func (t *Tree) catch(mark int, err *error) {
	r := recover()
	if r == nil {
		return
	}
	se, ok := r.(storageError)
	if !ok {
		panic(r)
	}
	for len(t.held) > mark {
		t.unpin(t.held[len(t.held)-1])
	}
	*err = se.err
}
