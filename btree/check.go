package btree

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/vodinhphuc/dbbench/storage/page"
	"github.com/vodinhphuc/dbbench/storage/pager"
)

// ErrInvariant is wrapped by every Check failure.
var ErrInvariant = errors.New("btree: invariant violated")

// Check verifies the B-tree invariants (SPEC §5.5, CLRS 18.1) by walking
// every node:
//
//	inv 1  keys inside a node are strictly increasing, and lie between the
//	       separators of the parent (the search-tree property)
//	inv 2  every non-root node has ≥ t − 1 keys and every node ≤ 2t − 1
//	       (relaxed: ≥ 1 for DeleteLazy; the rightmost node of a level may be
//	       smaller with the 90/10 split)
//	inv 3  every leaf is at the same depth, equal to the stored height
//	inv 4  an internal node with n keys has n + 1 children; a leaf has none
//	inv 5  every page is reached exactly once and is a B-tree node page
//
// plus: the record count matches, no frame is left pinned, and every page
// of the file is either reachable, free, or the meta page (no leaks).
func (tr *Tree) Check() error {
	if n := tr.bp.PinnedFrames(); n != 0 {
		return fmt.Errorf("%w: %d frames pinned between operations", ErrInvariant, n)
	}
	seen := map[pager.PageID]bool{}
	var keys uint64
	var walk func(id pager.PageID, depth int, lo, hi []byte, rightmost bool) error
	walk = func(id pager.PageID, depth int, lo, hi []byte, rightmost bool) error {
		if id == 0 || seen[id] {
			return fmt.Errorf("%w: inv 5: page %d referenced twice or null", ErrInvariant, id)
		}
		seen[id] = true
		f, err := tr.fetch(id)
		if err != nil {
			return err
		}
		defer tr.unpin(f)
		buf := f.Data
		if page.Type(buf) != page.TypeBTreeNode || pager.PageID(page.ID(buf)) != id {
			return fmt.Errorf("%w: inv 5: page %d has type %d id %d", ErrInvariant, id, page.Type(buf), page.ID(buf))
		}
		n := nkeys(buf)
		keys += uint64(n)
		isRoot := id == tr.root
		min := tr.t - 1
		if tr.opts.Tree.Delete == DeleteLazy {
			min = 1
		}
		if tr.opts.Tree.SplitRatio == Skewed9010 && rightmost {
			min = 1
		}
		if n > tr.maxKeys || (!isRoot && n < min) {
			return fmt.Errorf("%w: inv 2: page %d has %d keys (allowed %d..%d)", ErrInvariant, id, n, min, tr.maxKeys)
		}
		for i := 0; i < n; i++ {
			k := tr.key(buf, i)
			if (i > 0 && bytes.Compare(tr.key(buf, i-1), k) >= 0) ||
				(lo != nil && bytes.Compare(k, lo) <= 0) || (hi != nil && bytes.Compare(k, hi) >= 0) {
				return fmt.Errorf("%w: inv 1: page %d key %d out of order", ErrInvariant, id, i)
			}
		}
		if isLeaf(buf) {
			if depth != tr.height {
				return fmt.Errorf("%w: inv 3: leaf %d at depth %d, height %d", ErrInvariant, id, depth, tr.height)
			}
			for i := 0; i <= n; i++ {
				if child(buf, i) != 0 {
					return fmt.Errorf("%w: inv 4: leaf %d has a child pointer", ErrInvariant, id)
				}
			}
			return nil
		}
		for i := 0; i <= n; i++ {
			clo, chi := lo, hi
			if i > 0 {
				clo = append([]byte(nil), tr.key(buf, i-1)...)
			}
			if i < n {
				chi = append([]byte(nil), tr.key(buf, i)...)
			}
			if err := walk(child(buf, i), depth+1, clo, chi, rightmost && i == n); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(tr.root, 1, nil, nil, true); err != nil {
		return err
	}
	if keys != tr.records {
		return fmt.Errorf("%w: %d keys in the tree, record count %d", ErrInvariant, keys, tr.records)
	}
	_, free := tr.pg.FreeList()
	if total := uint64(len(seen)) + free + 1; total != tr.pg.NumPages() {
		return fmt.Errorf("%w: %d reachable + %d free + meta != %d pages (leak)", ErrInvariant, len(seen), free, tr.pg.NumPages())
	}
	return nil
}
