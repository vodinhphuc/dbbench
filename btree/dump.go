package btree

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/vodinhphuc/dbbench/storage/pager"
)

// NodeInfo describes one node for printing (REPL `tree` command, tests).
type NodeInfo struct {
	ID   pager.PageID
	Leaf bool
	Keys [][]byte // copies
}

// Levels returns the tree level by level, left to right (breadth-first).
func (tr *Tree) Levels() ([][]NodeInfo, error) {
	var out [][]NodeInfo
	level := []pager.PageID{tr.root}
	for len(level) > 0 {
		var row []NodeInfo
		var next []pager.PageID
		for _, id := range level {
			f, err := tr.fetch(id)
			if err != nil {
				return nil, err
			}
			ni := NodeInfo{ID: id, Leaf: isLeaf(f.Data)}
			n := nkeys(f.Data)
			for i := 0; i < n; i++ {
				ni.Keys = append(ni.Keys, append([]byte(nil), tr.key(f.Data, i)...))
			}
			if !ni.Leaf {
				for i := 0; i <= n; i++ {
					next = append(next, child(f.Data, i))
				}
			}
			tr.unpin(f)
			row = append(row, ni)
		}
		out = append(out, row)
		level = next
	}
	return out, nil
}

// FormatKey prints a key readably: letter keys (letters + zero padding)
// as text, integer keys (big-endian in the last 8 bytes) as numbers.
func FormatKey(k []byte) string {
	t := bytes.TrimRight(k, "\x00")
	printable := len(t) > 0
	for _, c := range t {
		if c < 0x21 || c > 0x7e {
			printable = false
		}
	}
	if printable {
		return string(t)
	}
	var v uint64
	for _, c := range k[max(0, len(k)-8):] {
		v = v<<8 | uint64(c)
	}
	return fmt.Sprint(v)
}

// Dump renders the tree with page ids, one line per level, e.g.
//
//	L1  p5[P]
//	L2  p3[C G M]  p6[T X]
func (tr *Tree) Dump(showKeys bool) (string, error) {
	levels, err := tr.Levels()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for d, row := range levels {
		fmt.Fprintf(&b, "L%d ", d+1)
		if !showKeys {
			total := 0
			for _, n := range row {
				total += len(n.Keys)
			}
			fmt.Fprintf(&b, " %d nodes, %d keys, avg %.1f keys/node (max %d)\n", len(row), total, float64(total)/float64(len(row)), tr.maxKeys)
			continue
		}
		for _, n := range row {
			ks := make([]string, len(n.Keys))
			for i, k := range n.Keys {
				ks[i] = FormatKey(k)
			}
			fmt.Fprintf(&b, " p%d[%s]", n.ID, strings.Join(ks, " "))
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}
