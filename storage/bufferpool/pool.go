// Package bufferpool caches pages in a fixed number of memory frames
// (SPEC §5.3). Every page the B-tree touches goes through Fetch/Unpin, so
// PoolStats counts logical page accesses while the pager's IOStats counts
// the physical reads and writes the pool could not avoid.
package bufferpool

import (
	"errors"
	"fmt"

	"github.com/vodinhphuc/dbbench/storage/page"
	"github.com/vodinhphuc/dbbench/storage/pager"
)

// ErrNoFreeFrame is returned when every frame is pinned, so nothing can be
// evicted to make room. With correct pin discipline it means the pool is
// smaller than the deepest path an operation pins at once.
var ErrNoFreeFrame = errors.New("bufferpool: all frames pinned")

// Frame is one page-sized slot of memory. Data is the page's bytes; while
// the frame is pinned the caller may read and modify it in place.
type Frame struct {
	ID   pager.PageID
	Data []byte

	pin   int  // users currently holding the frame; >0 means not evictable
	dirty bool // Data differs from disk and must be written before reuse
	ref   bool // Clock's second-chance bit, set on every access
	used  bool // frame holds a page at all
}

// PoolStats counts page accesses through the pool.
type PoolStats struct {
	Fetches         uint64 // Fetch + NewPage calls (logical page accesses)
	NewPages        uint64 // NewPage calls: neither hit nor miss (nothing is read)
	Hits            uint64 // Fetches served from memory
	Misses          uint64 // Fetches that read the page from the pager
	Evictions       uint64 // frames reused for another page
	DirtyWritebacks uint64 // evictions or flushes that wrote a page
}

// Pool is a page cache with Clock (second-chance) eviction.
// It is not safe for concurrent use.
type Pool struct {
	pg     *pager.Pager
	frames []Frame
	table  map[pager.PageID]int // page id → frame index
	hand   int                  // Clock hand
	stats  PoolStats
}

// New creates a pool of n frames over p, all carved from one arena so the
// frames sit next to each other in memory. n must be at least 3.
func New(p *pager.Pager, n int) (*Pool, error) {
	if n < 3 {
		return nil, fmt.Errorf("bufferpool: %d frames, need at least 3", n)
	}
	ps := p.PageSize()
	arena := make([]byte, n*ps)
	bp := &Pool{pg: p, frames: make([]Frame, n), table: make(map[pager.PageID]int, n)}
	for i := range bp.frames {
		bp.frames[i].Data = arena[i*ps : (i+1)*ps : (i+1)*ps]
	}
	return bp, nil
}

// Fetch returns the frame holding page id, pinned. A hit costs no I/O; a
// miss evicts a victim (writing it back if dirty), reads the page and
// verifies its checksum. Every Fetch must be matched by one Unpin.
func (bp *Pool) Fetch(id pager.PageID) (*Frame, error) {
	bp.stats.Fetches++
	if i, ok := bp.table[id]; ok {
		bp.stats.Hits++
		f := &bp.frames[i]
		f.pin++
		f.ref = true
		return f, nil
	}
	bp.stats.Misses++
	i, err := bp.victim()
	if err != nil {
		return nil, err
	}
	f := &bp.frames[i]
	if err := bp.pg.ReadPage(id, f.Data); err != nil {
		return nil, err
	}
	if err := page.VerifyChecksum(f.Data); err != nil {
		return nil, fmt.Errorf("page %d: %w", id, err)
	}
	bp.install(i, id, false)
	return f, nil
}

// NewPage allocates a new page in the file and returns its frame pinned,
// zeroed and dirty. It does not read the disk: the content is whatever
// the caller formats into it.
func (bp *Pool) NewPage() (*Frame, error) {
	bp.stats.Fetches++
	bp.stats.NewPages++
	i, err := bp.victim()
	if err != nil {
		return nil, err
	}
	id, err := bp.pg.Alloc()
	if err != nil {
		return nil, err
	}
	f := &bp.frames[i]
	clear(f.Data)
	bp.install(i, id, true)
	return f, nil
}

// Unpin releases one pin on f. dirty=true records that the caller changed
// the page; the flag sticks until the page is written back.
func (bp *Pool) Unpin(f *Frame, dirty bool) {
	if f.pin <= 0 {
		panic(fmt.Sprintf("bufferpool: unpin of unpinned page %d", f.ID))
	}
	f.pin--
	if dirty {
		f.dirty = true
	}
}

// MarkDirty records that the caller changed f's page. It must be called
// while f is pinned; the page is written back before its frame is reused.
func (bp *Pool) MarkDirty(f *Frame) { f.dirty = true }

// FreePage drops page id from the pool (discarding any unwritten changes)
// and returns it to the pager's free list. The page must not be pinned.
func (bp *Pool) FreePage(id pager.PageID) error {
	if i, ok := bp.table[id]; ok {
		f := &bp.frames[i]
		if f.pin > 0 {
			return fmt.Errorf("bufferpool: free of pinned page %d", id)
		}
		delete(bp.table, id)
		*f = Frame{Data: f.Data}
	}
	return bp.pg.Free(id)
}

// FlushAll writes every dirty frame to the pager (pages stay cached).
func (bp *Pool) FlushAll() error {
	for i := range bp.frames {
		if err := bp.writeBack(&bp.frames[i]); err != nil {
			return err
		}
	}
	return nil
}

// Stats returns a copy of the pool counters.
func (bp *Pool) Stats() PoolStats { return bp.stats }

// PinnedFrames returns how many frames are pinned right now. After any
// complete B-tree operation it must be 0; anything else is a leaked pin.
func (bp *Pool) PinnedFrames() int {
	n := 0
	for i := range bp.frames {
		if bp.frames[i].pin > 0 {
			n++
		}
	}
	return n
}

// Pager returns the underlying pager (for its I/O counters and free list).
func (bp *Pool) Pager() *pager.Pager { return bp.pg }

// Size returns the number of frames.
func (bp *Pool) Size() int { return len(bp.frames) }

// install records that frame i now holds page id, pinned once.
func (bp *Pool) install(i int, id pager.PageID, dirty bool) {
	f := &bp.frames[i]
	f.ID, f.pin, f.dirty, f.ref, f.used = id, 1, dirty, true, true
	bp.table[id] = i
}

// victim picks a frame to reuse with the Clock algorithm: an empty frame
// if there is one, otherwise the first unpinned frame whose reference bit
// is clear, clearing bits as the hand passes (a "second chance"). Two full
// sweeps without a candidate mean every frame is pinned.
func (bp *Pool) victim() (int, error) {
	n := len(bp.frames)
	for step := 0; step < 2*n+1; step++ {
		i := bp.hand
		bp.hand = (bp.hand + 1) % n
		f := &bp.frames[i]
		if !f.used {
			return i, nil
		}
		if f.pin > 0 {
			continue
		}
		if f.ref {
			f.ref = false
			continue
		}
		if err := bp.writeBack(f); err != nil {
			return 0, err
		}
		delete(bp.table, f.ID)
		bp.stats.Evictions++
		*f = Frame{Data: f.Data}
		return i, nil
	}
	return 0, ErrNoFreeFrame
}

// writeBack writes f to disk if it is dirty, setting its checksum first.
func (bp *Pool) writeBack(f *Frame) error {
	if !f.used || !f.dirty {
		return nil
	}
	page.SetChecksum(f.Data)
	if err := bp.pg.WritePage(f.ID, f.Data); err != nil {
		return err
	}
	f.dirty = false
	bp.stats.DirtyWritebacks++
	return nil
}
