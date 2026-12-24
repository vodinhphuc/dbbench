package btree

import (
	"github.com/vodinhphuc/dbbench/storage/pager"
)

// TraceStep is one node a lookup visits, as the web UI's on-disk view
// shows it: which page, whether the buffer pool already had it, and which
// slot the in-node binary search landed on.
type TraceStep struct {
	Page  uint64 `json:"page"`
	Leaf  bool   `json:"leaf"`
	Keys  int    `json:"keys"`  // keys in this node
	Slot  int    `json:"slot"`  // index of the match, or of the child taken
	Found bool   `json:"found"` // the key is in this node
	Hit   bool   `json:"hit"`   // served from the buffer pool (no disk read)
	Next  uint64 `json:"next"`  // child page followed; 0 when the walk ends here
}

// Trace runs Get(key) and records every node on the way down. It counts
// I/O exactly like Get, so the trace is what a real lookup costs.
func (tr *Tree) Trace(key []byte) ([]TraceStep, error) {
	var steps []TraceStep
	id := tr.root
	for {
		misses := tr.bp.Stats().Misses
		f, err := tr.fetch(id)
		if err != nil {
			return nil, err
		}
		i, found := tr.search(f.Data, key)
		s := TraceStep{Page: uint64(id), Leaf: isLeaf(f.Data), Keys: nkeys(f.Data),
			Slot: i, Found: found, Hit: tr.bp.Stats().Misses == misses}
		if !found && !s.Leaf {
			s.Next = uint64(child(f.Data, i))
		}
		tr.unpin(f)
		steps = append(steps, s)
		if s.Next == 0 {
			return steps, nil
		}
		id = pager.PageID(s.Next)
	}
}

// PageBytes returns a copy of page id as it is in the buffer pool (or on
// disk), for the byte-level page view. Reading it costs one fetch.
func (tr *Tree) PageBytes(id pager.PageID) ([]byte, error) {
	f, err := tr.fetch(id)
	if err != nil {
		return nil, err
	}
	defer tr.unpin(f)
	return append([]byte(nil), f.Data...), nil
}

// KeySize and ValueSize report the fixed record layout.
func (tr *Tree) KeySize() int   { return tr.keySize }
func (tr *Tree) ValueSize() int { return tr.valueSize }

// PageCount is the file's size in pages (meta and free pages included).
func (tr *Tree) PageCount() uint64 { return tr.pg.NumPages() }

// FreeList reports the free list head and length.
func (tr *Tree) FreeList() (uint64, uint64) {
	h, n := tr.pg.FreeList()
	return uint64(h), n
}
