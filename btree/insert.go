package btree

import (
	"bytes"

	"github.com/vodinhphuc/dbbench/storage/bufferpool"
	"github.com/vodinhphuc/dbbench/storage/page"
)

// Put inserts key → value, or overwrites the value if key exists
// (REQ-BT-02). It only picks the insert algorithm; an overwrite never
// changes the tree's shape.
func (tr *Tree) Put(key, value []byte) (err error) {
	if err := tr.checkKV(key, value); err != nil {
		return err
	}
	defer tr.catch(len(tr.held), &err)

	o := tr.opts.Tree
	switch {
	case o.SplitTiming == SplitOnOverflow:
		tr.insertBottomUp(key, value) // variants.go
	case tr.overwrite(key, value):
		// Done. The inserts below split full nodes on the way down, so they
		// must only run when the key is known to be new.
	case o.SplitRatio == Even5050 && o.Overflow == SplitNow:
		tr.insertPreemptive(key, value) // the lecture's algorithm
	default:
		tr.insertTuned(key, value) // variants.go: 90/10 split, redistribute
	}
	return nil
}

// overwrite replaces key's value in place if key exists.
func (tr *Tree) overwrite(key, value []byte) bool {
	x := tr.read(tr.root)
	for {
		i, found := tr.search(x.Data, key)
		if found {
			copy(tr.val(x.Data, i), value)
			tr.dirty(x)
		}
		if found || isLeaf(x.Data) {
			tr.unpin(x)
			return found
		}
		x = tr.goDown(x, i)
	}
}

// insertPreemptive is B-TREE-INSERT + INSERT-NONFULL (lecture slides
// 22–28), written as a loop. Invariant: the node x we stand on is never
// full, so splitting one of its children always has room for the median.
func (tr *Tree) insertPreemptive(key, value []byte) {
	x := tr.read(tr.root)
	if tr.full(x) {
		x = tr.growRoot(x, tr.t-1)
	}
	for !isLeaf(x.Data) {
		i, _ := tr.search(x.Data, key)
		c := tr.readChild(x, i)
		if tr.full(c) {
			z := tr.splitChild(x, i, c, tr.t-1)
			c = tr.pickHalf(x, i, c, z, key)
		}
		tr.unpin(x)
		x = c
	}
	tr.insertIntoLeaf(x, key, value)
}

// insertIntoLeaf puts key → value into leaf x, which has room, and unpins x.
func (tr *Tree) insertIntoLeaf(x *bufferpool.Frame, key, value []byte) {
	i, _ := tr.search(x.Data, key)
	insertCell(x.Data, i, tr.leafCell(key, value))
	tr.dirty(x)
	tr.unpin(x)
	tr.records++
}

// growRoot splits the full root: a new root gets the old root as its only
// child, then SPLIT-CHILD. The height grows here and only here (for the
// top-down inserts). Returns the new root, pinned.
func (tr *Tree) growRoot(old *bufferpool.Frame, s int) *bufferpool.Frame {
	root := tr.alloc(false)
	setChild(root.Data, 0, old.ID)
	z := tr.splitChild(root, 0, old, s)
	tr.unpin(old)
	tr.unpin(z)
	tr.root = root.ID
	tr.height++
	return root
}

// splitChild is SPLIT-CHILD(x, i) (lecture slides 22–24): y = child i of x
// is full. Key s of y moves up into x at position i; the keys after it move
// to a new node z; the s keys before it stay in y. The lecture's split is
// s = t − 1 (the median). Returns z, pinned. x must not be full.
func (tr *Tree) splitChild(x *bufferpool.Frame, i int, y *bufferpool.Frame, s int) *bufferpool.Frame {
	m := nkeys(y.Data)
	median := copyCell(y.Data, s)
	z := tr.alloc(isLeaf(y.Data))

	// 1. z gets the cells after the median, and y's rightmost child.
	for k := s + 1; k < m; k++ {
		insertCell(z.Data, k-s-1, page.Cell(y.Data, k))
	}
	setChild(z.Data, nkeys(z.Data), child(y.Data, m))

	// 2. y keeps the cells before the median; the median's child becomes
	// y's rightmost child.
	for k := m - 1; k >= s; k-- { // from the end: each delete is O(1)
		page.DeleteCell(y.Data, k)
	}
	setChild(y.Data, s, cellChild(median))

	// 3. The median goes up, with y on its left and z on its right.
	insertCell(x.Data, i, tr.makeCell(y.ID, median[8:]))
	setChild(x.Data, i+1, z.ID)

	tr.dirty(x)
	tr.dirty(y)
	tr.splits++
	return z
}

// pickHalf returns whichever of y and z (split around separator i of x) key
// belongs to, and unpins the other.
func (tr *Tree) pickHalf(x *bufferpool.Frame, i int, y, z *bufferpool.Frame, key []byte) *bufferpool.Frame {
	if bytes.Compare(key, tr.key(x.Data, i)) > 0 {
		tr.unpin(y)
		return z
	}
	tr.unpin(z)
	return y
}
