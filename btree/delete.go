package btree

import (
	"github.com/vodinhphuc/dbbench/storage/bufferpool"
	"github.com/vodinhphuc/dbbench/storage/page"
	"github.com/vodinhphuc/dbbench/storage/pager"
)

// Delete removes key. It reports whether the key was present.
func (tr *Tree) Delete(key []byte) (bool, error) {
	if err := tr.checkKV(key, nil); err != nil {
		return false, err
	}
	var found bool
	var err error
	switch tr.opts.Tree.Delete {
	case DeletePreemptive:
		found, err = tr.deletePreemptive(key)
	case DeleteFixUnderflow:
		found, err = tr.deleteBottomUp(key, tr.t-1)
	case DeleteLazy:
		found, err = tr.deleteBottomUp(key, 1)
	}
	if found && err == nil {
		tr.records--
	}
	return found, err
}

// deletePreemptive is the lecture's one-pass B-TREE-DELETE (slides 34–43).
// Rule: before descending into a child, make sure it has at least t keys,
// so a key can always be removed from it without a second pass upward.
func (tr *Tree) deletePreemptive(key []byte) (bool, error) {
	x, err := tr.fetch(tr.root)
	if err != nil {
		return false, err
	}
	for {
		i, found := tr.search(x.Data, key)
		if isLeaf(x.Data) {
			if found { // case 1: key in a leaf (which has ≥ t keys, or is the root)
				page.DeleteCell(x.Data, i)
				tr.dirty(x)
			}
			tr.unpin(x)
			return found, nil
		}
		if found {
			y, err := tr.fetch(child(x.Data, i)) // child before the key
			if err != nil {
				tr.unpin(x)
				return false, err
			}
			if nkeys(y.Data) >= tr.t {
				// case 2a: replace the key by its predecessor (the largest key
				// in y's subtree), then delete the predecessor from y.
				pred, err := tr.extreme(y, true)
				if err != nil {
					tr.unpin(y)
					tr.unpin(x)
					return false, err
				}
				copy(kv(x.Data, i), pred)
				tr.dirty(x)
				tr.unpin(x)
				x, key = y, pred[:tr.keySize]
				continue
			}
			z, err := tr.fetch(child(x.Data, i+1)) // child after the key
			if err != nil {
				tr.unpin(y)
				tr.unpin(x)
				return false, err
			}
			if nkeys(z.Data) >= tr.t {
				// case 2b: symmetric, with the successor from z.
				succ, err := tr.extreme(z, false)
				if err != nil {
					tr.unpin(z)
					tr.unpin(y)
					tr.unpin(x)
					return false, err
				}
				copy(kv(x.Data, i), succ)
				tr.dirty(x)
				tr.unpin(y)
				tr.unpin(x)
				x, key = z, succ[:tr.keySize]
				continue
			}
			// case 2c: both have t − 1 keys. Merge y + key + z into y (2t − 1
			// keys), free z, then delete the key from y.
			if err := tr.merge(x, i, y, z); err != nil {
				tr.unpin(y)
				tr.unpin(x)
				return false, err
			}
			if err := tr.shrinkOrUnpin(x); err != nil {
				tr.unpin(y)
				return false, err
			}
			x = y
			continue
		}
		// Key not in x: it can only be in subtree c = child i.
		c, err := tr.fetch(child(x.Data, i))
		if err != nil {
			tr.unpin(x)
			return false, err
		}
		if nkeys(c.Data) < tr.t {
			if c, err = tr.fillChild(x, i, c); err != nil {
				tr.unpin(x)
				return false, err
			}
		} else {
			tr.unpin(x)
		}
		x = c
	}
}

// fillChild gives child c (= child i of x, with ≤ t − 1 keys) an extra key
// before the delete descends into it, then unpins x (or frees it when the
// root shrinks). Returns the node to descend into, pinned.
func (tr *Tree) fillChild(x *bufferpool.Frame, i int, c *bufferpool.Frame) (*bufferpool.Frame, error) {
	n := nkeys(x.Data)
	var l, r *bufferpool.Frame
	var err error
	if i > 0 {
		if l, err = tr.fetch(child(x.Data, i-1)); err != nil {
			tr.unpin(c)
			return nil, err
		}
		if nkeys(l.Data) >= tr.t { // case 3a, left: borrow through the parent
			tr.rotateRight(x, i-1, l, c)
			tr.borrows++
			tr.unpin(l)
			tr.unpin(x)
			return c, nil
		}
	}
	if i < n {
		if r, err = tr.fetch(child(x.Data, i+1)); err != nil {
			if l != nil {
				tr.unpin(l)
			}
			tr.unpin(c)
			return nil, err
		}
		if nkeys(r.Data) >= tr.t { // case 3a, right
			tr.rotateLeft(x, i, c, r)
			tr.borrows++
			tr.unpin(r)
			if l != nil {
				tr.unpin(l)
			}
			tr.unpin(x)
			return c, nil
		}
	}
	// case 3b: every neighbour has t − 1 keys: merge with one of them.
	target := c
	if r != nil {
		if l != nil {
			tr.unpin(l)
		}
		err = tr.merge(x, i, c, r) // c + separator + r → c
	} else {
		err = tr.merge(x, i-1, l, c) // l + separator + c → l
		target = l
	}
	if err != nil {
		return nil, err
	}
	return target, tr.shrinkOrUnpin(x)
}

// merge folds y (= child i of x), separator i of x and z (= child i+1)
// into y. x loses the separator and its pointer to z; z's page is freed.
// y and z are pinned on entry; z is gone on return, y stays pinned.
func (tr *Tree) merge(x *bufferpool.Frame, i int, y, z *bufferpool.Frame) error {
	insertCell(y.Data, nkeys(y.Data), tr.makeCell(pager.PageID(page.Aux1(y.Data)), kv(x.Data, i)))
	for k := 0; k < nkeys(z.Data); k++ {
		insertCell(y.Data, nkeys(y.Data), page.Cell(z.Data, k))
	}
	page.SetAux1(y.Data, page.Aux1(z.Data))
	page.DeleteCell(x.Data, i) // child i now reads the old child i+1 (z) ...
	setChild(x.Data, i, y.ID)  // ... so point it back at y
	tr.dirty(x)
	tr.dirty(y)
	tr.merges++
	return tr.freeNode(z)
}

// shrinkOrUnpin unpins x, unless x is the root and has just lost its last
// key: then its only child becomes the root and the height drops by 1
// (lecture slide 43). This is the only place the height shrinks.
func (tr *Tree) shrinkOrUnpin(x *bufferpool.Frame) error {
	if x.ID == tr.root && nkeys(x.Data) == 0 && !isLeaf(x.Data) {
		tr.root = pager.PageID(page.Aux1(x.Data))
		tr.height--
		return tr.freeNode(x)
	}
	tr.unpin(x)
	return nil
}

// extreme returns a copy of key+value of the largest (pred=true) or
// smallest key in the subtree rooted at f, following the rightmost (or
// leftmost) children down to a leaf. f stays pinned.
func (tr *Tree) extreme(f *bufferpool.Frame, pred bool) ([]byte, error) {
	cur, owned := f, false
	for {
		n := nkeys(cur.Data)
		if isLeaf(cur.Data) {
			i := 0
			if pred {
				i = n - 1
			}
			out := append([]byte(nil), kv(cur.Data, i)...)
			if owned {
				tr.unpin(cur)
			}
			return out, nil
		}
		ci := 0
		if pred {
			ci = n
		}
		next, err := tr.fetch(child(cur.Data, ci))
		if owned {
			tr.unpin(cur)
		}
		if err != nil {
			return nil, err
		}
		cur, owned = next, true
	}
}

// deleteBottomUp deletes, then repairs on the way back up (SPEC §5.0 A7):
// a non-root node with fewer than min keys borrows from a sibling that has
// more than min, or else merges with it (the parent loses a key, so the
// repair may continue one level up). min = t − 1 is DeleteFixUnderflow;
// min = 1 is DeleteLazy (rebalance only when a node becomes empty).
func (tr *Tree) deleteBottomUp(key []byte, min int) (bool, error) {
	var path []pathEntry
	id := tr.root
	hitID, hitIdx := pager.PageID(0), 0
	var f *bufferpool.Frame
	for {
		var err error
		if f, err = tr.fetch(id); err != nil {
			return false, err
		}
		i, found := tr.search(f.Data, key)
		if found && hitID == 0 {
			hitID, hitIdx = id, i
		} else if hitID != 0 {
			// Below the node holding the key: its predecessor is the largest
			// key of the left subtree, so keep going rightmost.
			i = nkeys(f.Data)
		}
		path = append(path, pathEntry{id, i})
		if isLeaf(f.Data) {
			break // the leaf stays pinned
		}
		id = child(f.Data, i)
		tr.unpin(f)
	}
	if hitID == 0 {
		tr.unpin(f)
		return false, nil
	}
	if hitID == f.ID {
		page.DeleteCell(f.Data, hitIdx)
	} else { // the predecessor (last key of this leaf) replaces the key
		last := nkeys(f.Data) - 1
		h, err := tr.fetch(hitID)
		if err != nil {
			tr.unpin(f)
			return false, err
		}
		copy(kv(h.Data, hitIdx), kv(f.Data, last))
		tr.dirty(h)
		tr.unpin(h)
		page.DeleteCell(f.Data, last)
	}
	tr.dirty(f)

	node := f // pinned
	for level := len(path) - 1; level > 0 && nkeys(node.Data) < min; level-- {
		pe := path[level-1]
		parent, err := tr.fetch(pe.id)
		if err != nil {
			tr.unpin(node)
			return true, err
		}
		fixed, err := tr.borrowFromSibling(parent, pe.i, node, min)
		if err != nil || fixed {
			tr.unpin(parent)
			tr.unpin(node)
			return true, err
		}
		// Merge with a sibling; the right node of the pair is freed and the
		// parent loses a key, so the repair continues one level up.
		if pe.i < nkeys(parent.Data) {
			r, err := tr.fetch(child(parent.Data, pe.i+1))
			if err == nil {
				err = tr.merge(parent, pe.i, node, r)
			}
			tr.unpin(node)
			if err != nil {
				tr.unpin(parent)
				return true, err
			}
		} else {
			l, err := tr.fetch(child(parent.Data, pe.i-1))
			if err == nil {
				err = tr.merge(parent, pe.i-1, l, node) // frees node
				tr.unpin(l)
			} else {
				tr.unpin(node)
			}
			if err != nil {
				tr.unpin(parent)
				return true, err
			}
		}
		node = parent
	}
	return true, tr.shrinkOrUnpin(node) // shrinks only an emptied internal root
}

// borrowFromSibling moves one key into node (= child pi of parent) from an
// adjacent sibling that has more than min keys. Reports whether it did.
func (tr *Tree) borrowFromSibling(parent *bufferpool.Frame, pi int, node *bufferpool.Frame, min int) (bool, error) {
	if pi > 0 {
		l, err := tr.fetch(child(parent.Data, pi-1))
		if err != nil {
			return false, err
		}
		if nkeys(l.Data) > min {
			tr.rotateRight(parent, pi-1, l, node)
			tr.unpin(l)
			tr.borrows++
			return true, nil
		}
		tr.unpin(l)
	}
	if pi < nkeys(parent.Data) {
		r, err := tr.fetch(child(parent.Data, pi+1))
		if err != nil {
			return false, err
		}
		if nkeys(r.Data) > min {
			tr.rotateLeft(parent, pi, node, r)
			tr.unpin(r)
			tr.borrows++
			return true, nil
		}
		tr.unpin(r)
	}
	return false, nil
}
