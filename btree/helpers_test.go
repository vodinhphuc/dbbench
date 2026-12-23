package btree

import (
	"encoding/binary"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vodinhphuc/dbbench/storage/page"
	"github.com/vodinhphuc/dbbench/storage/pager"
)

// Letter-key trees (lecture examples) use 4-byte keys and values.
const lks, lvs = 4, 4

// letterKey: the letters, zero-padded, so byte order = alphabetical order.
func letterKey(s string) []byte {
	k := make([]byte, lks)
	copy(k, s)
	return k
}

func letterVal(s string) []byte {
	return []byte(strings.ToLower(s) + strings.Repeat("_", lvs-len(s)))[:lvs]
}

// intKey encodes i big-endian in a keySize-byte key (byte order = numeric order).
func intKey(i uint64, keySize int) []byte {
	k := make([]byte, keySize)
	binary.BigEndian.PutUint64(k[keySize-8:], i)
	return k
}

func openTree(t *testing.T, o Options) *Tree {
	t.Helper()
	if o.PageSize == 0 {
		o.PageSize = 4096
	}
	if o.PoolFrames == 0 {
		o.PoolFrames = 64
	}
	tr, err := Open(filepath.Join(t.TempDir(), "t.db"), o)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { tr.Close() })
	return tr
}

// letterTree opens a small tree for the lecture examples (t from maxKeys).
func letterTree(t *testing.T, maxKeys int, to TreeOptions) *Tree {
	to.MaxKeys = maxKeys
	return openTree(t, Options{KeySize: lks, ValueSize: lvs, Tree: to})
}

// buildTree writes a tree given level by level, each node a space-separated
// list of letter keys, e.g. {{"G M P X"}, {"A C D E", "J K", "N O", "R S T U V", "Y Z"}}.
// Children of level d+1 are handed out left to right: a node with n keys
// takes the next n+1 nodes.
func buildTree(t *testing.T, tr *Tree, levels [][]string) {
	t.Helper()
	old := tr.root
	ids := make([][]uint64, len(levels))
	frames := make([][]*nodeFrame, len(levels))
	records := uint64(0)
	for d, row := range levels {
		for _, spec := range row {
			f, err := tr.newNode(d == len(levels)-1)
			if err != nil {
				t.Fatal(err)
			}
			ids[d] = append(ids[d], uint64(f.ID))
			frames[d] = append(frames[d], &nodeFrame{f.ID, strings.Fields(spec)})
			tr.unpin(f)
		}
	}
	for d, row := range frames {
		next := 0
		for _, nf := range row {
			f, err := tr.fetch(nf.id)
			if err != nil {
				t.Fatal(err)
			}
			for i, k := range nf.keys {
				var c uint64
				if d+1 < len(levels) {
					c = ids[d+1][next]
					next++
				}
				cell := tr.makeCell(0, append(letterKey(k), letterVal(k)...))
				binary.LittleEndian.PutUint64(cell, c)
				insertCell(f.Data, i, cell)
				records++
			}
			if d+1 < len(levels) {
				page.SetAux1(f.Data, ids[d+1][next])
				next++
			}
			tr.dirty(f)
			tr.unpin(f)
		}
		if d+1 < len(levels) && next != len(ids[d+1]) {
			t.Fatalf("buildTree: level %d has %d children for %d nodes below", d, next, len(ids[d+1]))
		}
	}
	tr.root = frames[0][0].id
	tr.height = len(levels)
	tr.records = records
	if err := tr.bp.FreePage(old); err != nil {
		t.Fatal(err)
	}
	if err := tr.Check(); err != nil {
		t.Fatalf("buildTree produced an invalid tree: %v", err)
	}
}

type nodeFrame struct {
	id   pager.PageID
	keys []string
}

// levels reads the tree back in buildTree's format.
func levels(t *testing.T, tr *Tree) [][]string {
	t.Helper()
	ls, err := tr.Levels()
	if err != nil {
		t.Fatal(err)
	}
	out := make([][]string, len(ls))
	for d, row := range ls {
		for _, n := range row {
			ks := make([]string, len(n.Keys))
			for i, k := range n.Keys {
				ks[i] = FormatKey(k)
			}
			out[d] = append(out[d], strings.Join(ks, " "))
		}
	}
	return out
}

func sameLevels(a, b [][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for d := range a {
		if strings.Join(a[d], "|") != strings.Join(b[d], "|") {
			return false
		}
	}
	return true
}
