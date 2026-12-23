// Package btree is a disk-based B-tree (CLRS ch. 18 / course Lecture 6)
// over the pager → slotted page → buffer pool stack. Every node is one
// page; keys and values live in the nodes (internal keys are records too).
package btree

import (
	"crypto/sha256"
	"fmt"
	"strconv"
)

// SplitTiming chooses when a full node is split during insert.
type SplitTiming uint8

const (
	// SplitPreemptive is the lecture's one-pass B-TREE-INSERT: any full
	// node met on the way down is split before descending into it.
	SplitPreemptive SplitTiming = iota
	// SplitOnOverflow is bottom-up: insert into the leaf, then split nodes
	// that actually overflow, walking back up the recorded path.
	SplitOnOverflow
)

// SplitRatio chooses how a full node's keys are divided.
type SplitRatio uint8

const (
	Even5050   SplitRatio = iota // median split (the lecture)
	Skewed9010                   // rightmost-path splits keep ~90% left: good for ascending keys
)

// Overflow chooses what to do with a full node before splitting it.
type Overflow uint8

const (
	SplitNow          Overflow = iota // always split (the lecture)
	RedistributeFirst                 // first try to shift one key to a sibling with room (B*-tree idea)
)

// DeletePolicy chooses how deletes keep nodes from underflowing.
type DeletePolicy uint8

const (
	// DeletePreemptive is the lecture's one-pass B-TREE-DELETE (cases 1,
	// 2a–c, 3a–b): every node entered on the way down has ≥ t keys.
	DeletePreemptive DeletePolicy = iota
	// DeleteFixUnderflow deletes, then walks up fixing nodes with fewer than
	// t − 1 keys by borrowing from a sibling or merging.
	DeleteFixUnderflow
	// DeleteLazy only rebalances a node when it becomes completely empty, so
	// non-root nodes may hold as few as 1 key.
	DeleteLazy
)

// NodeSearch chooses how a key is located inside one node.
type NodeSearch uint8

const (
	Binary NodeSearch = iota // O(log K) comparisons per node
	Linear                   // O(K) comparisons per node
)

// TreeOptions are the RQ2 knobs. The zero value is the lecture's B-tree.
type TreeOptions struct {
	SplitTiming SplitTiming
	SplitRatio  SplitRatio
	Overflow    Overflow
	Delete      DeletePolicy
	NodeSearch  NodeSearch
	// MaxKeys overrides the node capacity for tests and the demo (3 → t = 2,
	// 5 → t = 3 as in the lecture's examples). 0 uses the page-size formula.
	MaxKeys int
}

// Options configure Open.
type Options struct {
	PageSize   int // 4096, 8192 or 16384
	KeySize    int // bytes, fixed per file
	ValueSize  int // bytes, fixed per file
	PoolFrames int // buffer pool size in pages (≥ 8)
	Tree       TreeOptions
}

func (o TreeOptions) validate() error {
	if o.Overflow == RedistributeFirst && o.SplitTiming != SplitPreemptive {
		return fmt.Errorf("btree: overflow=redistribute is implemented for split_timing=preemptive only")
	}
	if o.MaxKeys != 0 && o.MaxKeys < 3 {
		return fmt.Errorf("btree: max_keys %d, need ≥ 3 (t ≥ 2)", o.MaxKeys)
	}
	return nil
}

// hash identifies the options a file was built with (stored in the meta page).
func (o TreeOptions) hash() [32]byte {
	return sha256.Sum256([]byte(fmt.Sprintf("btree-v1 %+v", o)))
}

// String renders the options in the benchmark's option vocabulary.
func (o TreeOptions) String() string {
	return fmt.Sprintf("split_timing=%s split_ratio=%s overflow=%s delete=%s node_search=%s max_keys=%d",
		[]string{"preemptive", "on_overflow"}[o.SplitTiming],
		[]string{"even", "skewed_90_10"}[o.SplitRatio],
		[]string{"split", "redistribute"}[o.Overflow],
		[]string{"preemptive", "fix_underflow", "lazy"}[o.Delete],
		[]string{"binary", "linear"}[o.NodeSearch], o.MaxKeys)
}

// ParseTreeOptions reads the benchmark's string options (unknown keys or
// values are errors, so a typo in an experiment file cannot go unnoticed).
func ParseTreeOptions(m map[string]string) (TreeOptions, error) {
	var o TreeOptions
	pick := func(key, val string, names ...string) (uint8, error) {
		for i, n := range names {
			if n == val {
				return uint8(i), nil
			}
		}
		return 0, fmt.Errorf("btree: option %s=%q, want one of %v", key, val, names)
	}
	for k, v := range m {
		var x uint8
		var err error
		switch k {
		case "split_timing":
			x, err = pick(k, v, "preemptive", "on_overflow")
			o.SplitTiming = SplitTiming(x)
		case "split_ratio":
			x, err = pick(k, v, "even", "skewed_90_10")
			o.SplitRatio = SplitRatio(x)
		case "overflow":
			x, err = pick(k, v, "split", "redistribute")
			o.Overflow = Overflow(x)
		case "delete":
			x, err = pick(k, v, "preemptive", "fix_underflow", "lazy")
			o.Delete = DeletePolicy(x)
		case "node_search":
			x, err = pick(k, v, "binary", "linear")
			o.NodeSearch = NodeSearch(x)
		case "max_keys":
			o.MaxKeys, err = strconv.Atoi(v)
		default:
			err = fmt.Errorf("btree: unknown option %q", k)
		}
		if err != nil {
			return o, err
		}
	}
	return o, o.validate()
}
