package btree

import (
	"bytes"

	"github.com/vodinhphuc/dbbench/storage/bufferpool"
	"github.com/vodinhphuc/dbbench/storage/page"
	"github.com/vodinhphuc/dbbench/storage/pager"
)

// This file holds the RQ2 variants. The lecture's own algorithms are in
// insert.go and delete.go and do not depend on anything here.

// ---- 90/10 split and redistribute (top-down insert) ----

// insertTuned is insertPreemptive plus the two options that change what
// happens at a full child: redistribute before splitting, and the 90/10
// split point.
func (tr *Tree) insertTuned(key, value []byte) {
	x := tr.read(tr.root)
	rightmost := true // x is the last node of its level
	if tr.full(x) {
		x = tr.growRoot(x, tr.splitIndex(tr.maxKeys, tr.pastEnd(x, key)))
	}
	moved := 0 // keys redistributed at this level; at most 2, then split
	for !isLeaf(x.Data) {
		i, _ := tr.search(x.Data, key)
		last := rightmost && i == nkeys(x.Data)
		c := tr.readChild(x, i)
		if tr.full(c) {
			if tr.opts.Tree.Overflow == RedistributeFirst && moved < 2 && tr.redistribute(x, i, c) {
				moved++
				tr.unpin(c)
				continue // separators in x changed: search x again
			}
			z := tr.splitChild(x, i, c, tr.splitIndex(tr.maxKeys, last && tr.pastEnd(c, key)))
			c = tr.pickHalf(x, i, c, z, key)
			last = last && c == z
		}
		moved = 0
		tr.unpin(x)
		x, rightmost = c, last
	}
	tr.insertIntoLeaf(x, key, value)
}

// pastEnd reports whether key is larger than every key in x.
func (tr *Tree) pastEnd(x *bufferpool.Frame, key []byte) bool {
	return bytes.Compare(key, tr.key(x.Data, nkeys(x.Data)-1)) > 0
}

// splitIndex returns which of a node's m keys moves up; that many keys stay
// left. Normally the median. With the 90/10 option, when an insert goes
// past the end of the rightmost node (atEnd), ⌈0.9·m⌉ − 1 (at most m − 2),
// so ascending inserts leave nodes ~90% full instead of ~50%.
func (tr *Tree) splitIndex(m int, atEnd bool) int {
	if tr.opts.Tree.SplitRatio == Even5050 || !atEnd {
		return m / 2
	}
	percent := 90
	s := (percent*m+99)/100 - 1
	return max(1, min(s, m-2))
}

// redistribute tries to make room in the full child c (= child i of x) by
// moving one key through x to an adjacent sibling that has room, instead
// of splitting. It reads the siblings, so it trades extra page accesses
// for fewer, fuller nodes.
func (tr *Tree) redistribute(x *bufferpool.Frame, i int, c *bufferpool.Frame) bool {
	if i > 0 {
		l := tr.readChild(x, i-1)
		ok := !tr.full(l)
		if ok {
			tr.rotateLeft(x, i-1, l, c)
			tr.redistributions++
		}
		tr.unpin(l)
		if ok {
			return true
		}
	}
	if i < nkeys(x.Data) {
		r := tr.readChild(x, i+1)
		ok := !tr.full(r)
		if ok {
			tr.rotateRight(x, i, c, r)
			tr.redistributions++
		}
		tr.unpin(r)
		return ok
	}
	return false
}

// ---- bottom-up insert (SplitOnOverflow, SPEC §5.0 A6) ----

// pathEntry remembers one step of a descent: the page and which child was
// taken. Only page ids are kept, not pinned frames, so a deep tree never
// pins more than a few pages; the walk back up fetches the parent again
// (almost always a pool hit, but it is counted).
type pathEntry struct {
	id pager.PageID
	i  int
}

// insertBottomUp: descend recording the path, insert into the leaf, then
// split upward only while a node holds more than 2t − 1 keys. It never
// splits a node that did not need it, unlike the one-pass version.
func (tr *Tree) insertBottomUp(key, value []byte) {
	var path []pathEntry
	x := tr.read(tr.root)
	rightmost := true
	for {
		i, found := tr.search(x.Data, key)
		if found { // overwrite in place, no structural change
			copy(tr.val(x.Data, i), value)
			tr.dirty(x)
			tr.unpin(x)
			return
		}
		path = append(path, pathEntry{x.ID, i})
		if isLeaf(x.Data) {
			break // the leaf stays pinned
		}
		rightmost = rightmost && i == nkeys(x.Data)
		x = tr.goDown(x, i)
	}
	if !tr.full(x) { // common case: it fits
		tr.insertIntoLeaf(x, key, value)
		return
	}

	// Overflow: m is x in memory with 2t keys, too many for a node.
	tr.records++
	level := len(path) - 1
	m := tr.decode(x.Data)
	m.cells = insertAt(m.cells, path[level].i, tr.leafCell(key, value))
	for len(m.cells) > tr.maxKeys {
		// Split: left keeps s keys (s = t unless 90/10), key s moves up.
		atEnd := rightmost && path[level].i == len(m.cells)-1
		s := tr.splitIndex(len(m.cells), atEnd)
		median := m.cells[s]
		z := tr.alloc(m.leaf)
		tr.encode(z, mnode{leaf: m.leaf, cells: m.cells[s+1:], right: m.right})
		tr.encode(x, mnode{leaf: m.leaf, cells: m.cells[:s], right: cellChild(median)})
		tr.splits++
		left, right := x.ID, z.ID
		tr.unpin(z)
		tr.unpin(x)

		up := tr.makeCell(left, median[8:])
		if level == 0 { // the root split: a new root with one key
			root := tr.alloc(false)
			tr.encode(root, mnode{cells: [][]byte{up}, right: right})
			tr.unpin(root)
			tr.root = root.ID
			tr.height++
			return
		}
		level--
		x = tr.read(path[level].id)
		m = tr.decode(x.Data)
		m.cells = insertAt(m.cells, path[level].i, up)
		m.setChild(path[level].i+1, right)
	}
	tr.encode(x, m)
	tr.unpin(x)
}

// mnode is a node decoded into memory. The bottom-up insert needs it
// because an overflowing node briefly holds 2t keys, which may not fit in
// one page (K odd, e.g. the lecture's t = 3 with K = 5).
type mnode struct {
	leaf  bool
	cells [][]byte // full cells (child|key|value), copied
	right pager.PageID
}

func (m *mnode) setChild(i int, id pager.PageID) {
	if i == len(m.cells) {
		m.right = id
		return
	}
	setCellChild(m.cells[i], id)
}

func (tr *Tree) decode(buf []byte) mnode {
	n := nkeys(buf)
	m := mnode{leaf: isLeaf(buf), cells: make([][]byte, n), right: child(buf, n)}
	for i := range m.cells {
		m.cells[i] = copyCell(buf, i)
	}
	return m
}

func (tr *Tree) encode(f *bufferpool.Frame, m mnode) {
	tr.initNode(f, m.leaf)
	for i, c := range m.cells {
		insertCell(f.Data, i, c)
	}
	setChild(f.Data, len(m.cells), m.right)
	tr.dirty(f)
}

func insertAt(cells [][]byte, i int, c []byte) [][]byte {
	cells = append(cells, nil)
	copy(cells[i+1:], cells[i:])
	cells[i] = c
	return cells
}

// ---- bottom-up delete (DeleteFixUnderflow, DeleteLazy, SPEC §5.0 A7) ----

// deleteBottomUp deletes, then repairs on the way back up: a non-root node
// with fewer than min keys borrows from a sibling that has more than min,
// or else merges with it (the parent loses a key, so the repair may
// continue one level up). min = t − 1 is DeleteFixUnderflow; min = 1 is
// DeleteLazy (rebalance only when a node becomes empty).
func (tr *Tree) deleteBottomUp(key []byte, min int) bool {
	var path []pathEntry
	hit := -1 // index in path of the node holding the key
	x := tr.read(tr.root)
	for {
		i, found := tr.search(x.Data, key)
		if hit >= 0 {
			// Below the node holding the key: its predecessor is the largest
			// key of the left subtree, so keep going rightmost.
			i = nkeys(x.Data)
		} else if found {
			hit = len(path)
		}
		path = append(path, pathEntry{x.ID, i})
		if isLeaf(x.Data) {
			break // the leaf stays pinned
		}
		x = tr.goDown(x, i)
	}
	if hit < 0 {
		tr.unpin(x)
		return false
	}

	level := len(path) - 1
	if hit == level {
		page.DeleteCell(x.Data, path[hit].i)
	} else { // the predecessor (last key of this leaf) replaces the key
		last := nkeys(x.Data) - 1
		h := tr.read(path[hit].id)
		copy(kv(h.Data, path[hit].i), kv(x.Data, last))
		tr.dirty(h)
		tr.unpin(h)
		page.DeleteCell(x.Data, last)
	}
	tr.dirty(x)

	for ; level > 0 && nkeys(x.Data) < min; level-- {
		parent, i := tr.read(path[level-1].id), path[level-1].i
		if tr.borrow(parent, i, x, min) {
			tr.unpin(parent)
			break
		}
		tr.unpin(tr.mergeWithSibling(parent, i, x))
		x = parent
	}
	tr.shrinkOrUnpin(x) // shrinks only an emptied internal root
	return true
}

// borrow gives c (= child i of x) one key from an adjacent sibling that has
// more than min keys, through the separator in x. Reports whether it did.
func (tr *Tree) borrow(x *bufferpool.Frame, i int, c *bufferpool.Frame, min int) bool {
	if i > 0 {
		l := tr.readChild(x, i-1)
		ok := nkeys(l.Data) > min
		if ok {
			tr.rotateRight(x, i-1, l, c)
			tr.borrows++
		}
		tr.unpin(l)
		if ok {
			return true
		}
	}
	if i < nkeys(x.Data) {
		r := tr.readChild(x, i+1)
		ok := nkeys(r.Data) > min
		if ok {
			tr.rotateLeft(x, i, c, r)
			tr.borrows++
		}
		tr.unpin(r)
		return ok
	}
	return false
}

// mergeWithSibling merges c (= child i of x) with its right sibling, or
// with the left one if c is the last child. Returns the merged node, pinned.
func (tr *Tree) mergeWithSibling(x *bufferpool.Frame, i int, c *bufferpool.Frame) *bufferpool.Frame {
	if i < nkeys(x.Data) {
		tr.merge(x, i, c, tr.readChild(x, i+1))
		return c
	}
	l := tr.readChild(x, i-1)
	tr.merge(x, i-1, l, c)
	return l
}
