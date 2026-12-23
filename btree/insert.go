package btree

import (
	"bytes"

	"github.com/vodinhphuc/dbbench/storage/bufferpool"
	"github.com/vodinhphuc/dbbench/storage/page"
	"github.com/vodinhphuc/dbbench/storage/pager"
)

// Put inserts key → value, or overwrites the value if key exists
// (REQ-BT-02). An overwrite never changes the tree's shape.
func (tr *Tree) Put(key, value []byte) error {
	if err := tr.checkKV(key, value); err != nil {
		return err
	}
	if tr.opts.Tree.SplitTiming == SplitOnOverflow {
		return tr.insertBottomUp(key, value)
	}
	// The one-pass insert splits full nodes on the way down, so it must know
	// first whether the key exists: an overwrite must not split anything.
	if ok, err := tr.overwrite(key, value); ok || err != nil {
		return err
	}
	return tr.insertPreemptive(key, value)
}

// overwrite replaces key's value in place if key exists.
func (tr *Tree) overwrite(key, value []byte) (bool, error) {
	id := tr.root
	for {
		f, err := tr.fetch(id)
		if err != nil {
			return false, err
		}
		i, found := tr.search(f.Data, key)
		if found {
			copy(tr.val(f.Data, i), value)
			tr.dirty(f)
			tr.unpin(f)
			return true, nil
		}
		if isLeaf(f.Data) {
			tr.unpin(f)
			return false, nil
		}
		id = child(f.Data, i)
		tr.unpin(f)
	}
}

// insertPreemptive is B-TREE-INSERT + INSERT-NONFULL (lecture slides
// 22–28), written as a loop. Invariant: the node x we stand on is never
// full, so splitting one of its children always has room for the median.
func (tr *Tree) insertPreemptive(key, value []byte) error {
	x, err := tr.fetch(tr.root)
	if err != nil {
		return err
	}
	rightmost := true // x is the last node of its level (for the 90/10 split)
	if nkeys(x.Data) == tr.maxKeys {
		// B-TREE-INSERT: a full root is split first. A new root s gets the old
		// root as its only child, then SPLIT-CHILD(s, 0). Height grows here
		// and only here.
		s, err := tr.newNode(false)
		if err != nil {
			tr.unpin(x)
			return err
		}
		page.SetAux1(s.Data, uint64(x.ID))
		z, err := tr.splitChild(s, 0, x, key, true)
		if err != nil {
			tr.unpin(x)
			tr.unpin(s)
			return err
		}
		tr.unpin(x)
		tr.unpin(z)
		tr.root = s.ID
		tr.height++
		x = s
	}
	redistributed := 0
	for {
		i, _ := tr.search(x.Data, key)
		if isLeaf(x.Data) {
			insertCell(x.Data, i, tr.makeCell(0, append(append([]byte(nil), key...), value...)))
			tr.dirty(x)
			tr.unpin(x)
			tr.records++
			return nil
		}
		childRightmost := rightmost && i == nkeys(x.Data)
		c, err := tr.fetch(child(x.Data, i))
		if err != nil {
			tr.unpin(x)
			return err
		}
		if nkeys(c.Data) == tr.maxKeys {
			if tr.opts.Tree.Overflow == RedistributeFirst && redistributed < 2 {
				ok, err := tr.redistribute(x, i, c)
				if err != nil {
					tr.unpin(c)
					tr.unpin(x)
					return err
				}
				if ok {
					redistributed++
					tr.unpin(c)
					continue // separators in x changed: search x again
				}
			}
			z, err := tr.splitChild(x, i, c, key, childRightmost)
			if err != nil {
				tr.unpin(c)
				tr.unpin(x)
				return err
			}
			if bytes.Compare(key, tr.key(x.Data, i)) > 0 {
				tr.unpin(c)
				c = z
			} else {
				tr.unpin(z)
				childRightmost = false
			}
		}
		redistributed = 0
		tr.unpin(x)
		x, rightmost = c, childRightmost
	}
}

// splitIndex returns which of the m keys of a full node moves up. Even:
// the median (key t, index t−1), leaving t−1 keys on each side. Skewed
// 90/10 on the rightmost path when key goes past the end: the left node
// keeps ⌈0.9·m⌉−1 keys (at most m−2), so ascending inserts leave nodes ~90%
// full instead of ~50%.
func (tr *Tree) splitIndex(m int, rightmost bool, key, last []byte) int {
	if tr.opts.Tree.SplitRatio == Skewed9010 && rightmost && bytes.Compare(key, last) > 0 {
		s := (9*m+9)/10 - 1
		if s > m-2 {
			s = m - 2
		}
		if s < 1 {
			s = 1
		}
		return s
	}
	return m / 2
}

// splitChild is SPLIT-CHILD(x, i) (lecture slides 22–24): y = child i of x
// is full (2t − 1 keys). A new node z takes the keys after the median (and
// their children); the median moves up into x at position i, with y on its
// left and z on its right. Returns z, pinned. x must not be full.
func (tr *Tree) splitChild(x *bufferpool.Frame, i int, y *bufferpool.Frame, key []byte, rightmost bool) (*bufferpool.Frame, error) {
	m := nkeys(y.Data)
	s := tr.splitIndex(m, rightmost, key, tr.key(y.Data, m-1))
	z, err := tr.newNode(isLeaf(y.Data))
	if err != nil {
		return nil, err
	}
	// z gets cells s+1..m−1 and y's rightmost child.
	for k := s + 1; k < m; k++ {
		insertCell(z.Data, k-s-1, page.Cell(y.Data, k))
	}
	page.SetAux1(z.Data, page.Aux1(y.Data))
	// The median's own child becomes y's new rightmost child.
	median := copyCell(y.Data, s)
	page.SetAux1(y.Data, uint64(cellChild(median)))
	for k := m - 1; k >= s; k-- { // delete from the end: each is O(1)
		page.DeleteCell(y.Data, k)
	}
	// Insert the median into x at i, pointing left to y; the pointer that
	// used to lead to y (now at i+1) must lead to z.
	insertCell(x.Data, i, tr.makeCell(y.ID, median[8:]))
	setChild(x.Data, i+1, z.ID)
	tr.dirty(x)
	tr.dirty(y)
	tr.splits++
	return z, nil
}

// redistribute tries to make room in the full child c (= child i of x) by
// moving one key through x to an adjacent sibling that has room, instead
// of splitting. It reads the siblings, so it trades extra page accesses
// for fewer, fuller nodes.
func (tr *Tree) redistribute(x *bufferpool.Frame, i int, c *bufferpool.Frame) (bool, error) {
	if i > 0 {
		l, err := tr.fetch(child(x.Data, i-1))
		if err != nil {
			return false, err
		}
		if nkeys(l.Data) < tr.maxKeys {
			tr.rotateLeft(x, i-1, l, c) // c's first key up, separator down into l
			tr.unpin(l)
			tr.redistributions++
			return true, nil
		}
		tr.unpin(l)
	}
	if i < nkeys(x.Data) {
		r, err := tr.fetch(child(x.Data, i+1))
		if err != nil {
			return false, err
		}
		if nkeys(r.Data) < tr.maxKeys {
			tr.rotateRight(x, i, c, r) // c's last key up, separator down into r
			tr.unpin(r)
			tr.redistributions++
			return true, nil
		}
		tr.unpin(r)
	}
	return false, nil
}

// rotateLeft moves one key from r (= child sep+1) to l (= child sep)
// through separator sep of x: l gains the separator, the separator becomes
// r's first key, and r's first child becomes l's rightmost child.
func (tr *Tree) rotateLeft(x *bufferpool.Frame, sep int, l, r *bufferpool.Frame) {
	first := copyCell(r.Data, 0)
	insertCell(l.Data, nkeys(l.Data), tr.makeCell(pager.PageID(page.Aux1(l.Data)), kv(x.Data, sep)))
	page.SetAux1(l.Data, uint64(cellChild(first)))
	copy(kv(x.Data, sep), first[8:])
	page.DeleteCell(r.Data, 0)
	tr.dirty(x)
	tr.dirty(l)
	tr.dirty(r)
}

// rotateRight moves one key from l (= child sep) to r (= child sep+1)
// through separator sep of x: r gains the separator at the front (with l's
// rightmost child), and l's last key becomes the separator.
func (tr *Tree) rotateRight(x *bufferpool.Frame, sep int, l, r *bufferpool.Frame) {
	n := nkeys(l.Data)
	last := copyCell(l.Data, n-1)
	insertCell(r.Data, 0, tr.makeCell(pager.PageID(page.Aux1(l.Data)), kv(x.Data, sep)))
	copy(kv(x.Data, sep), last[8:])
	page.SetAux1(l.Data, uint64(cellChild(last)))
	page.DeleteCell(l.Data, n-1)
	tr.dirty(x)
	tr.dirty(l)
	tr.dirty(r)
}

// ---- bottom-up insert (SplitOnOverflow, SPEC §5.0 A6) ----

// mnode is a node decoded into memory. The bottom-up insert needs it
// because an overflowing node briefly holds 2t keys, which may not fit in
// one page (K odd, e.g. the lecture's t = 3 with K = 5).
type mnode struct {
	leaf  bool
	cells [][]byte // full cells (child|key|value), copied
	right pager.PageID
}

func (tr *Tree) decode(buf []byte) mnode {
	n := nkeys(buf)
	m := mnode{leaf: isLeaf(buf), cells: make([][]byte, n), right: pager.PageID(page.Aux1(buf))}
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
	page.SetAux1(f.Data, uint64(m.right))
	tr.dirty(f)
}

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
func (tr *Tree) insertBottomUp(key, value []byte) error {
	var path []pathEntry
	id := tr.root
	rightmost := true
	var f *bufferpool.Frame
	for {
		var err error
		if f, err = tr.fetch(id); err != nil {
			return err
		}
		i, found := tr.search(f.Data, key)
		if found { // overwrite in place, no structural change
			copy(tr.val(f.Data, i), value)
			tr.dirty(f)
			tr.unpin(f)
			return nil
		}
		path = append(path, pathEntry{id, i})
		if isLeaf(f.Data) {
			break // the leaf stays pinned
		}
		rightmost = rightmost && i == nkeys(f.Data)
		id = child(f.Data, i)
		tr.unpin(f)
	}
	tr.records++
	cell := tr.makeCell(0, append(append([]byte(nil), key...), value...))
	li := path[len(path)-1].i
	if nkeys(f.Data) < tr.maxKeys { // common case: fits, no decoding
		insertCell(f.Data, li, cell)
		tr.dirty(f)
		tr.unpin(f)
		return nil
	}
	// Overflow: carry (median, new right node) upward.
	m := tr.decode(f.Data)
	m.cells = insertAt(m.cells, li, cell)
	cur := f
	for level := len(path) - 1; ; level-- {
		if len(m.cells) <= tr.maxKeys {
			tr.encode(cur, m)
			tr.unpin(cur)
			return nil
		}
		// Split 2t keys: left keeps t (indices 0..t−1), key t moves up,
		// right gets t−1. (Author's choice: the extra key stays left.)
		s := len(m.cells) / 2
		if tr.opts.Tree.SplitRatio == Skewed9010 && rightmost && path[level].i == len(m.cells)-1 {
			s = tr.splitIndex(len(m.cells), true, []byte{1}, []byte{0})
		}
		z, err := tr.newNode(m.leaf)
		if err != nil {
			tr.unpin(cur)
			return err
		}
		median := m.cells[s]
		tr.encode(z, mnode{leaf: m.leaf, cells: m.cells[s+1:], right: m.right})
		tr.encode(cur, mnode{leaf: m.leaf, cells: m.cells[:s], right: cellChild(median)})
		tr.splits++
		zid, curID := z.ID, cur.ID
		tr.unpin(z)
		tr.unpin(cur)
		up := tr.makeCell(curID, median[8:])
		if level == 0 { // the root split: a new root with one key
			s, err := tr.newNode(false)
			if err != nil {
				return err
			}
			insertCell(s.Data, 0, up)
			page.SetAux1(s.Data, uint64(zid))
			tr.dirty(s)
			tr.unpin(s)
			tr.root = s.ID
			tr.height++
			return nil
		}
		pe := path[level-1]
		if cur, err = tr.fetch(pe.id); err != nil {
			return err
		}
		m = tr.decode(cur.Data)
		m.cells = insertAt(m.cells, pe.i, up)
		if pe.i+1 < len(m.cells) {
			copy(m.cells[pe.i+1][:8], tr.makeCell(zid, nil)[:8])
		} else {
			m.right = zid
		}
	}
}

func insertAt(cells [][]byte, i int, c []byte) [][]byte {
	cells = append(cells, nil)
	copy(cells[i+1:], cells[i:])
	cells[i] = c
	return cells
}
