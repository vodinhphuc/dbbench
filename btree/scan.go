package btree

import (
	"bytes"

	"github.com/vodinhphuc/dbbench/storage/bufferpool"
	"github.com/vodinhphuc/dbbench/storage/pager"
)

// Scan calls fn for every key in [start, end) in ascending order (end nil
// = to the last key; start nil = from the first). fn returning false stops
// the scan. k and v are only valid during the call: copy them to keep them.
//
// It is an in-order traversal with an explicit stack of pinned nodes (SPEC
// §5.0 A8): in a B-tree, keys live in internal nodes too, so the order is
// child 0, key 0, child 1, key 1, …, child n. At most L nodes are pinned.
func (tr *Tree) Scan(start, end []byte, fn func(k, v []byte) bool) error {
	type frame struct {
		f *bufferpool.Frame
		i int // next: (internal) key i after returning from child i; (leaf) key i
	}
	var stack []frame
	defer func() {
		for _, s := range stack {
			tr.unpin(s.f)
		}
	}()
	pos := func(buf []byte) int {
		if start == nil {
			return 0
		}
		i, _ := tr.search(buf, start)
		return i
	}
	// descend pushes the path from id down to a leaf, entering each node at
	// the first position ≥ start (or 0 once we are past start).
	descend := func(id pager.PageID, useStart bool) error {
		for {
			f, err := tr.fetch(id)
			if err != nil {
				return err
			}
			i := 0
			if useStart {
				i = pos(f.Data)
			}
			stack = append(stack, frame{f, i})
			if isLeaf(f.Data) {
				return nil
			}
			id = child(f.Data, i)
		}
	}
	if err := descend(tr.root, true); err != nil {
		return err
	}
	emit := func(buf []byte, i int) (bool, bool) { // (continue, stop)
		k := tr.key(buf, i)
		if end != nil && bytes.Compare(k, end) >= 0 {
			return false, true
		}
		return fn(k, tr.val(buf, i)), false
	}
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		buf := top.f.Data
		n := nkeys(buf)
		if isLeaf(buf) {
			for ; top.i < n; top.i++ {
				if ok, stop := emit(buf, top.i); !ok || stop {
					return nil
				}
			}
			tr.unpin(top.f)
			stack = stack[:len(stack)-1]
			continue
		}
		if top.i >= n { // returned from the last child
			tr.unpin(top.f)
			stack = stack[:len(stack)-1]
			continue
		}
		if ok, stop := emit(buf, top.i); !ok || stop {
			return nil
		}
		top.i++
		if err := descend(child(buf, top.i), false); err != nil {
			return err
		}
	}
	return nil
}
