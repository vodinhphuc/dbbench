package btree

import (
	"github.com/vodinhphuc/dbbench/storage/bufferpool"
	"github.com/vodinhphuc/dbbench/storage/page"
)

// Delete removes key. It reports whether the key was present. It only
// picks the delete algorithm.
func (tr *Tree) Delete(key []byte) (found bool, err error) {
	if err := tr.checkKV(key, nil); err != nil {
		return false, err
	}
	defer tr.catch(len(tr.held), &err)

	switch tr.opts.Tree.Delete {
	case DeletePreemptive:
		found = tr.deletePreemptive(key) // the lecture's algorithm
	case DeleteFixUnderflow:
		found = tr.deleteBottomUp(key, tr.t-1) // variants.go
	case DeleteLazy:
		found = tr.deleteBottomUp(key, 1) // variants.go
	}
	if found {
		tr.records--
	}
	return found, nil
}

// deletePreemptive is the lecture's one-pass B-TREE-DELETE (slides 34–43).
// Rule: before descending into a child, make sure it has at least t keys,
// so a key can always be removed from it without a second pass upward.
func (tr *Tree) deletePreemptive(key []byte) bool {
	x := tr.read(tr.root)
	for !isLeaf(x.Data) {
		i, found := tr.search(x.Data, key)
		if found {
			x, key = tr.deleteInternal(x, i, key) // case 2
		} else {
			x = tr.fillChild(x, i) // case 3
		}
	}
	// Case 1: x is a leaf (with ≥ t keys, or it is the root).
	i, found := tr.search(x.Data, key)
	if found {
		page.DeleteCell(x.Data, i)
		tr.dirty(x)
	}
	tr.unpin(x)
	return found
}

// deleteInternal is case 2: key is key i of the internal node x. It returns
// the child to continue in and the key still to be deleted there.
func (tr *Tree) deleteInternal(x *bufferpool.Frame, i int, key []byte) (*bufferpool.Frame, []byte) {
	y := tr.readChild(x, i)    // child before the key
	if nkeys(y.Data) >= tr.t { // case 2a: the predecessor takes its place
		pred := tr.extreme(y, true)
		copy(kv(x.Data, i), pred)
		tr.dirty(x)
		tr.unpin(x)
		return y, pred[:tr.keySize]
	}
	z := tr.readChild(x, i+1)  // child after the key
	if nkeys(z.Data) >= tr.t { // case 2b: the successor takes its place
		succ := tr.extreme(z, false)
		copy(kv(x.Data, i), succ)
		tr.dirty(x)
		tr.unpin(y)
		tr.unpin(x)
		return z, succ[:tr.keySize]
	}
	tr.merge(x, i, y, z) // case 2c: y + key + z → y
	tr.shrinkOrUnpin(x)
	return y, key
}

// fillChild is case 3: the key is below child i of x. It makes sure that
// child has ≥ t keys, unpins x and returns the node to continue in.
func (tr *Tree) fillChild(x *bufferpool.Frame, i int) *bufferpool.Frame {
	c := tr.readChild(x, i)
	if nkeys(c.Data) >= tr.t {
		tr.unpin(x)
		return c
	}
	var l *bufferpool.Frame // left sibling of c, if there is one
	if i > 0 {
		l = tr.readChild(x, i-1)
		if nkeys(l.Data) >= tr.t { // case 3a: borrow from the left
			tr.rotateRight(x, i-1, l, c)
			tr.borrows++
			tr.unpin(l)
			tr.unpin(x)
			return c
		}
	}
	if i < nkeys(x.Data) {
		r := tr.readChild(x, i+1)
		if nkeys(r.Data) >= tr.t { // case 3a: borrow from the right
			tr.rotateLeft(x, i, c, r)
			tr.borrows++
			tr.unpin(r)
		} else { // case 3b: c + separator + r → c
			tr.merge(x, i, c, r)
		}
		if l != nil {
			tr.unpin(l)
		}
	} else { // case 3b, c is the last child: l + separator + c → l
		tr.merge(x, i-1, l, c)
		c = l
	}
	tr.shrinkOrUnpin(x)
	return c
}

// merge folds y (= child i of x), separator i of x and z (= child i+1)
// into y. x loses the separator and its pointer to z; z's page is freed.
// y and z are pinned on entry; z is gone on return, y stays pinned.
func (tr *Tree) merge(x *bufferpool.Frame, i int, y, z *bufferpool.Frame) {
	// 1. The separator comes down behind y's last key.
	n := nkeys(y.Data)
	insertCell(y.Data, n, tr.makeCell(child(y.Data, n), kv(x.Data, i)))
	// 2. All of z follows it.
	for k := 0; k < nkeys(z.Data); k++ {
		insertCell(y.Data, nkeys(y.Data), page.Cell(z.Data, k))
	}
	setChild(y.Data, nkeys(y.Data), child(z.Data, nkeys(z.Data)))
	// 3. x drops the separator; what is now child i was z: point it at y.
	page.DeleteCell(x.Data, i)
	setChild(x.Data, i, y.ID)

	tr.dirty(x)
	tr.dirty(y)
	tr.merges++
	tr.freeNode(z)
}

// rotateLeft moves one key from r (= child sep+1) to l (= child sep)
// through separator sep of x: the separator goes down to the end of l, and
// r's first key replaces it. r's first child moves along.
func (tr *Tree) rotateLeft(x *bufferpool.Frame, sep int, l, r *bufferpool.Frame) {
	first := copyCell(r.Data, 0)
	n := nkeys(l.Data)
	insertCell(l.Data, n, tr.makeCell(child(l.Data, n), kv(x.Data, sep)))
	setChild(l.Data, n+1, cellChild(first))
	copy(kv(x.Data, sep), first[8:])
	page.DeleteCell(r.Data, 0)
	tr.dirty(x)
	tr.dirty(l)
	tr.dirty(r)
}

// rotateRight moves one key from l (= child sep) to r (= child sep+1)
// through separator sep of x: the separator goes down to the front of r,
// and l's last key replaces it. l's last child moves along.
func (tr *Tree) rotateRight(x *bufferpool.Frame, sep int, l, r *bufferpool.Frame) {
	n := nkeys(l.Data)
	last := copyCell(l.Data, n-1)
	insertCell(r.Data, 0, tr.makeCell(child(l.Data, n), kv(x.Data, sep)))
	copy(kv(x.Data, sep), last[8:])
	page.DeleteCell(l.Data, n-1)
	setChild(l.Data, n-1, cellChild(last))
	tr.dirty(x)
	tr.dirty(l)
	tr.dirty(r)
}

// shrinkOrUnpin unpins x, unless x is the root and has just lost its last
// key: then its only child becomes the root and the height drops by 1
// (lecture slide 43). This is the only place the height shrinks.
func (tr *Tree) shrinkOrUnpin(x *bufferpool.Frame) {
	if x.ID == tr.root && nkeys(x.Data) == 0 && !isLeaf(x.Data) {
		tr.root = child(x.Data, 0)
		tr.height--
		tr.freeNode(x)
		return
	}
	tr.unpin(x)
}

// extreme returns a copy of key+value of the largest (pred=true) or
// smallest key in the subtree rooted at x, following the rightmost (or
// leftmost) children down to a leaf. x stays pinned.
func (tr *Tree) extreme(x *bufferpool.Frame, pred bool) []byte {
	cur := x
	for !isLeaf(cur.Data) {
		i := 0
		if pred {
			i = nkeys(cur.Data)
		}
		next := tr.readChild(cur, i)
		if cur != x {
			tr.unpin(cur)
		}
		cur = next
	}
	i := 0
	if pred {
		i = nkeys(cur.Data) - 1
	}
	out := append([]byte(nil), kv(cur.Data, i)...)
	if cur != x {
		tr.unpin(cur)
	}
	return out
}
