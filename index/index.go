// Package index defines the interface every storage structure implements
// (SPEC §5.4), so the benchmark and the REPL never depend on one engine.
// Today only the B-tree registers itself; B+tree, hash and LSM (RQ3–RQ5)
// plug in the same way.
package index

import (
	"errors"
	"fmt"
	"sort"
)

// Index is an ordered key-value store over fixed-size keys and values.
type Index interface {
	Get(key []byte) (value []byte, found bool, err error)    // value is a copy
	Put(key, value []byte) error                             // overwrites an existing key
	Delete(key []byte) (found bool, err error)               //
	Scan(start, end []byte, fn func(k, v []byte) bool) error // [start, end) ascending; end nil = to the end
	Flush() error                                            // durable after Flush (DEC-06)
	Stats() Stats                                            //
	IO() IOCounters                                          //
	Check() error                                            // verifies every structural invariant
	Close() error                                            // flushes first
}

// Stats describes the structure (SPEC §5.4; hash/LSM fields omitted).
type Stats struct {
	Engine          string
	Records         uint64
	Height          int // levels L (root = level 1)
	Pages           uint64
	DataPages       uint64
	FillFactor      float64 // Records / (DataPages × max keys per node)
	MinDegreeT      int
	MaxKeys         int // 2t − 1, the most keys a node may hold
	Splits          uint64
	Merges          uint64
	Borrows         uint64
	Redistributions uint64
	FileBytes       int64
	LiveBytes       int64 // Records × (key + value)
}

// IOCounters merges the pager's physical I/O with the buffer pool's
// logical page accesses since the index was opened.
type IOCounters struct {
	Reads, Writes, Syncs, BytesRead, BytesWritten     uint64 // pager (physical)
	Fetches, Hits, Misses, Evictions, DirtyWritebacks uint64 // buffer pool (logical)
	NewPages                                          uint64 // pages allocated (fetches with no read)
}

// Sub returns c − o, the counters for the interval between two snapshots.
func (c IOCounters) Sub(o IOCounters) IOCounters {
	return IOCounters{
		c.Reads - o.Reads, c.Writes - o.Writes, c.Syncs - o.Syncs, c.BytesRead - o.BytesRead, c.BytesWritten - o.BytesWritten,
		c.Fetches - o.Fetches, c.Hits - o.Hits, c.Misses - o.Misses, c.Evictions - o.Evictions, c.DirtyWritebacks - o.DirtyWritebacks,
		c.NewPages - o.NewPages,
	}
}

var (
	ErrNotSupported = errors.New("index: operation not supported")
	ErrKeySize      = errors.New("index: wrong key size")
	ErrValueSize    = errors.New("index: wrong value size")
)

// Config is what every engine needs to open a file. Options holds
// engine-specific settings as strings (e.g. "split_timing": "on_overflow"),
// so the benchmark can pass them through without knowing the engine.
type Config struct {
	Engine     string
	PageSize   int
	KeySize    int
	ValueSize  int
	PoolFrames int
	Options    map[string]string
}

// OpenFunc opens or creates an index file for one engine.
type OpenFunc func(path string, cfg Config) (Index, error)

var registry = map[string]OpenFunc{}

// Register makes an engine available to Open. Engines call it from init().
func Register(engine string, open OpenFunc) { registry[engine] = open }

// Open opens path with the engine named in cfg (REQ-IDX-05).
func Open(path string, cfg Config) (Index, error) {
	open, ok := registry[cfg.Engine]
	if !ok {
		names := make([]string, 0, len(registry))
		for n := range registry {
			names = append(names, n)
		}
		sort.Strings(names)
		return nil, fmt.Errorf("index: unknown engine %q (have %v)", cfg.Engine, names)
	}
	return open(path, cfg)
}
