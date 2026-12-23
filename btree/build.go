package btree

import (
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/vodinhphuc/dbbench/storage/page"
	"github.com/vodinhphuc/dbbench/storage/pager"
)

// LoadLevels replaces an empty tree with the tree given level by level,
// each node a space-separated key list, e.g. the lecture's slide 30 tree
// {{"G M P X"}, {"A C D E", "J K", "N O", "R S T U V", "Y Z"}}. A node with
// n keys takes the next n + 1 nodes of the level below as children. Used
// by tests and by the REPL's `lecture` command. The result is checked.
func (tr *Tree) LoadLevels(levels [][]string, key func(string) []byte, value []byte) error {
	if tr.records != 0 {
		return fmt.Errorf("btree: LoadLevels needs an empty tree")
	}
	old := tr.root
	ids := make([][]pager.PageID, len(levels))
	for d, row := range levels {
		for range row {
			f, err := tr.newNode(d == len(levels)-1)
			if err != nil {
				return err
			}
			ids[d] = append(ids[d], f.ID)
			tr.unpin(f)
		}
	}
	for d, row := range levels {
		next := 0
		for j, spec := range row {
			f, err := tr.fetch(ids[d][j])
			if err != nil {
				return err
			}
			for i, k := range strings.Fields(spec) {
				var c pager.PageID
				if d+1 < len(levels) {
					c = ids[d+1][next]
					next++
				}
				cell := tr.makeCell(0, append(key(k), value...))
				binary.LittleEndian.PutUint64(cell, uint64(c))
				insertCell(f.Data, i, cell)
				tr.records++
			}
			if d+1 < len(levels) {
				page.SetAux1(f.Data, uint64(ids[d+1][next]))
				next++
			}
			tr.dirty(f)
			tr.unpin(f)
		}
		if d+1 < len(levels) && next != len(ids[d+1]) {
			return fmt.Errorf("btree: level %d needs %d children, level %d has %d nodes", d+1, next, d+2, len(ids[d+1]))
		}
	}
	tr.root, tr.height = ids[0][0], len(levels)
	if err := tr.bp.FreePage(old); err != nil {
		return err
	}
	return tr.Check()
}
