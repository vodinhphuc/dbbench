package btree

import (
	"errors"
	"fmt"

	"github.com/vodinhphuc/dbbench/index"
	"github.com/vodinhphuc/dbbench/storage/bufferpool"
	"github.com/vodinhphuc/dbbench/storage/page"
	"github.com/vodinhphuc/dbbench/storage/pager"
)

// Tree is a B-tree stored in one file. It is not safe for concurrent use.
type Tree struct {
	pg   *pager.Pager
	bp   *bufferpool.Pool
	opts Options

	keySize, valueSize, cellSize int
	t, maxKeys                   int // minimum degree t; a node holds ≤ 2t − 1 keys

	root    pager.PageID
	height  int // levels L: a lone root leaf is 1
	records uint64

	splits, merges, borrows, redistributions uint64

	held []*bufferpool.Frame // nodes pinned by the running operation (see node.go)
}

func init() {
	index.Register("btree", func(path string, cfg index.Config) (index.Index, error) {
		to, err := ParseTreeOptions(cfg.Options)
		if err != nil {
			return nil, err
		}
		return Open(path, Options{PageSize: cfg.PageSize, KeySize: cfg.KeySize, ValueSize: cfg.ValueSize,
			PoolFrames: cfg.PoolFrames, Tree: to})
	})
}

// Open opens the tree in path, creating it if the file is new. A new tree
// follows B-TREE-CREATE (lecture slide 19): one empty leaf as the root.
// An existing file must have been created with the same page size, key
// size, value size and tree options, or Open returns page.ErrBadMeta.
func Open(path string, opts Options) (*Tree, error) {
	if err := opts.Tree.validate(); err != nil {
		return nil, err
	}
	if opts.KeySize < 1 || opts.ValueSize < 0 {
		return nil, fmt.Errorf("btree: key size %d / value size %d", opts.KeySize, opts.ValueSize)
	}
	if opts.PoolFrames < 8 {
		return nil, fmt.Errorf("btree: pool_frames %d, need ≥ 8", opts.PoolFrames)
	}
	pg, err := pager.Open(path, pager.Options{PageSize: opts.PageSize})
	if err != nil {
		return nil, err
	}
	bp, err := bufferpool.New(pg, opts.PoolFrames)
	if err != nil {
		pg.Close()
		return nil, err
	}
	tr := &Tree{pg: pg, bp: bp, opts: opts, keySize: opts.KeySize, valueSize: opts.ValueSize,
		cellSize: 8 + opts.KeySize + opts.ValueSize}

	K := page.BTreeMaxKeys(opts.PageSize, opts.KeySize, opts.ValueSize)
	if opts.Tree.MaxKeys > 0 {
		if opts.Tree.MaxKeys > K {
			pg.Close()
			return nil, fmt.Errorf("btree: max_keys %d exceeds page capacity %d", opts.Tree.MaxKeys, K)
		}
		K = opts.Tree.MaxKeys
	}
	if K < 3 {
		pg.Close()
		return nil, fmt.Errorf("btree: a %d-byte page holds only %d keys of %d+%d bytes", opts.PageSize, K, opts.KeySize, opts.ValueSize)
	}
	tr.t = page.MinDegree(K)
	tr.maxKeys = 2*tr.t - 1

	// A file is new only if page 0 was never written. Checking NumPages()==1
	// is not enough: a 2-page 4 KB file looks like a 1-page 8 KB file, and
	// treating it as new would overwrite it.
	fresh, err := tr.metaIsEmpty()
	if err == nil {
		if fresh && pg.NumPages() == 1 {
			err = tr.create()
		} else {
			err = tr.load()
		}
	}
	if err != nil {
		pg.Close()
		return nil, err
	}
	return tr, nil
}

func (tr *Tree) metaIsEmpty() (bool, error) {
	buf := make([]byte, tr.opts.PageSize)
	if err := tr.pg.ReadPage(0, buf); err != nil {
		return false, err
	}
	for _, b := range buf {
		if b != 0 {
			return false, nil
		}
	}
	return true, nil
}

// create makes the empty root leaf and writes the first meta page.
func (tr *Tree) create() error {
	f, err := tr.newNode(true)
	if err != nil {
		return err
	}
	tr.root, tr.height = f.ID, 1
	tr.unpin(f)
	return tr.Flush()
}

// load reads the meta page of an existing file and checks it matches.
func (tr *Tree) load() error {
	buf := make([]byte, tr.opts.PageSize)
	if err := tr.pg.ReadPage(0, buf); err != nil {
		return err
	}
	m, err := page.DecodeMeta(buf)
	if err != nil {
		return err
	}
	switch {
	case m.Engine != page.EngineBTree:
		return fmt.Errorf("%w: engine %d is not a B-tree", page.ErrBadMeta, m.Engine)
	case int(m.PageSize) != tr.opts.PageSize:
		return fmt.Errorf("%w: file page size %d, config %d", page.ErrBadMeta, m.PageSize, tr.opts.PageSize)
	case int(m.KeySize) != tr.keySize || int(m.ValueSize) != tr.valueSize:
		return fmt.Errorf("%w: file key/value %d/%d, config %d/%d", page.ErrBadMeta, m.KeySize, m.ValueSize, tr.keySize, tr.valueSize)
	case m.OptionsHash != tr.opts.Tree.hash():
		return fmt.Errorf("%w: file was built with different tree options", page.ErrBadMeta)
	}
	tr.root, tr.height, tr.records = pager.PageID(m.RootPage), int(m.Height), m.RecordCount
	tr.pg.RestoreFreeList(pager.PageID(m.FreelistHead), m.FreelistCount)
	return nil
}

// Flush makes everything durable: dirty pages, then the meta page, then fsync.
func (tr *Tree) Flush() error {
	if err := tr.bp.FlushAll(); err != nil {
		return err
	}
	head, count := tr.pg.FreeList()
	buf := make([]byte, tr.opts.PageSize)
	page.EncodeMeta(buf, page.Meta{
		Engine: page.EngineBTree, PageSize: uint32(tr.opts.PageSize),
		KeySize: uint16(tr.keySize), ValueSize: uint16(tr.valueSize),
		RootPage: uint64(tr.root), Height: uint32(tr.height), RecordCount: tr.records,
		FreelistHead: uint64(head), FreelistCount: count, OptionsHash: tr.opts.Tree.hash(),
	})
	if err := tr.pg.WritePage(0, buf); err != nil {
		return err
	}
	return tr.pg.Sync()
}

// Close flushes and closes the file.
func (tr *Tree) Close() error {
	err := tr.Flush()
	return errors.Join(err, tr.pg.Close())
}

// Get returns a copy of key's value (B-TREE-SEARCH, lecture slide 17): at
// each node, search its keys; stop if found, give up at a leaf, otherwise
// descend into the child between the two neighbouring keys. Cost: one page
// fetch per level visited, at most L.
func (tr *Tree) Get(key []byte) (value []byte, found bool, err error) {
	if len(key) != tr.keySize {
		return nil, false, index.ErrKeySize
	}
	defer tr.catch(len(tr.held), &err)

	x := tr.read(tr.root)
	for {
		i, found := tr.search(x.Data, key)
		if found {
			value = append(value, tr.val(x.Data, i)...) // copy: the frame may be reused (REQ-IDX-06)
		}
		if found || isLeaf(x.Data) {
			tr.unpin(x)
			return value, found, nil
		}
		x = tr.goDown(x, i)
	}
}

// Stats describes the tree. FillFactor = Records / (DataPages × (2t − 1)):
// the share of key slots in use (SPEC §5.0 A9 compares this with ~50% for
// ascending inserts and ~69% for random ones).
func (tr *Tree) Stats() index.Stats {
	_, free := tr.pg.FreeList()
	pages := tr.pg.NumPages()
	data := pages - 1 - free
	fill := 0.0
	if data > 0 {
		fill = float64(tr.records) / float64(data*uint64(tr.maxKeys))
	}
	return index.Stats{
		Engine: "btree", Records: tr.records, Height: tr.height, Pages: pages, DataPages: data,
		FillFactor: fill, MinDegreeT: tr.t, MaxKeys: tr.maxKeys,
		Splits: tr.splits, Merges: tr.merges, Borrows: tr.borrows, Redistributions: tr.redistributions,
		FileBytes: tr.pg.FileBytes(), LiveBytes: int64(tr.records) * int64(tr.keySize+tr.valueSize),
	}
}

// IO returns the pager and pool counters since Open.
func (tr *Tree) IO() index.IOCounters {
	s, p := tr.pg.IOStats(), tr.bp.Stats()
	return index.IOCounters{
		Reads: s.Reads, Writes: s.Writes, Syncs: s.Syncs, BytesRead: s.BytesRead, BytesWritten: s.BytesWritten,
		Fetches: p.Fetches, Hits: p.Hits, Misses: p.Misses, Evictions: p.Evictions, DirtyWritebacks: p.DirtyWritebacks,
		NewPages: p.NewPages,
	}
}

// T returns the minimum degree t; MaxKeysPerNode returns 2t − 1.
func (tr *Tree) T() int              { return tr.t }
func (tr *Tree) MaxKeysPerNode() int { return tr.maxKeys }
func (tr *Tree) Root() pager.PageID  { return tr.root }
func (tr *Tree) Options() Options    { return tr.opts }

func (tr *Tree) checkKV(key, value []byte) error {
	if len(key) != tr.keySize {
		return index.ErrKeySize
	}
	if value != nil && len(value) != tr.valueSize {
		return index.ErrValueSize
	}
	return nil
}
