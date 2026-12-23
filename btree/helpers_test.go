package btree

import (
	"encoding/binary"
	"path/filepath"
	"strings"
	"testing"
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

// buildTree writes a tree given level by level (see LoadLevels).
func buildTree(t *testing.T, tr *Tree, levels [][]string) {
	t.Helper()
	if err := tr.LoadLevels(levels, letterKey, letterVal("x")); err != nil {
		t.Fatalf("buildTree: %v", err)
	}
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
