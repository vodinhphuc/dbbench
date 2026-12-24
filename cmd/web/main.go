// Command web is the demo UI: a local web page over the real B-tree.
//
//	go run ./cmd/web            # then open http://localhost:8080
//
// It holds one live tree (the "playground") that the page edits command by
// command and inspects page by page, runs single benchmark runs in-process,
// and serves the RQ1/RQ2 result CSVs for the theory charts. Every number
// it shows comes from the engine; nothing is simulated in the browser
// except the closed-form theory formulas.
package main

import (
	"embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"math"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vodinhphuc/dbbench/bench/runner"
	"github.com/vodinhphuc/dbbench/btree"
	"github.com/vodinhphuc/dbbench/index"
	"github.com/vodinhphuc/dbbench/storage/page"
	"github.com/vodinhphuc/dbbench/storage/pager"
)

//go:embed static
var static embed.FS

// lectureTree is the tree on the lecture's slide 30 (t = 3).
var lectureTree = [][]string{{"G M P X"}, {"A C D E", "J K", "N O", "R S T U V", "Y Z"}}

// TreeConfig is what the page sends to (re)create the playground tree.
type TreeConfig struct {
	PageSize  int               `json:"page_size"`
	KeySize   int               `json:"key_size"`
	ValueSize int               `json:"value_size"`
	MaxKeys   int               `json:"max_keys"` // 0 = from the page size; 5 = lecture (t = 3)
	Pool      int               `json:"pool"`     // buffer pool frames
	Options   map[string]string `json:"options"`  // TreeOptions knobs, as in experiments/*.json
}

// server owns the playground tree. One mutex serialises every request:
// the tree is single-writer by design (SPEC assumption).
type server struct {
	mu      sync.Mutex
	dir     string
	path    string
	cfg     TreeConfig
	tr      *btree.Tree
	rng     *rand.Rand
	results string // folder holding rq1.csv / rq2.csv
	running bool   // a benchmark run is in progress
}

func main() {
	addr := flag.String("addr", "localhost:8080", "listen address")
	results := flag.String("results", "results", "folder with rq1.csv and rq2.csv")
	flag.Parse()

	dir, err := os.MkdirTemp("", "dbbench-web")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	s := &server{dir: dir, path: filepath.Join(dir, "playground.db"), results: *results, rng: rand.New(rand.NewSource(1))}
	if err := s.reset(TreeConfig{PageSize: 4096, KeySize: 16, ValueSize: 16, MaxKeys: 5, Pool: 64}); err != nil {
		log.Fatal(err)
	}

	sub, _ := fs.Sub(static, "static")
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(sub)))
	mux.HandleFunc("/api/state", s.handle(s.apiState))
	mux.HandleFunc("/api/reset", s.handle(s.apiReset))
	mux.HandleFunc("/api/cmd", s.handle(s.apiCmd))
	mux.HandleFunc("/api/trace", s.handle(s.apiTrace))
	mux.HandleFunc("/api/page", s.handle(s.apiPage))
	mux.HandleFunc("/api/run", s.apiRun) // long: does not hold the tree lock
	mux.HandleFunc("/api/results/", s.apiResults)
	log.Printf("dbbench UI on http://%s  (results from %s/)", *addr, *results)
	log.Fatal(http.ListenAndServe(*addr, mux))
}

// handle wraps an API function: lock, decode, encode JSON, report errors.
func (s *server) handle(f func(r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		out, err := f(r)
		s.mu.Unlock()
		writeJSON(w, out, err)
	}
}

func writeJSON(w http.ResponseWriter, out any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		out = map[string]string{"error": err.Error()}
	}
	json.NewEncoder(w).Encode(out)
}

// reset closes the current tree and creates an empty one with cfg.
func (s *server) reset(cfg TreeConfig) error {
	if cfg.PageSize == 0 {
		cfg.PageSize = 4096
	}
	if cfg.KeySize < 8 {
		cfg.KeySize = 16
	}
	if cfg.ValueSize == 0 {
		cfg.ValueSize = 16
	}
	if cfg.Pool < 8 {
		cfg.Pool = 64
	}
	to, err := btree.ParseTreeOptions(cfg.Options)
	if err != nil {
		return err
	}
	to.MaxKeys = cfg.MaxKeys
	if s.tr != nil {
		s.tr.Close()
		s.tr = nil
	}
	os.Remove(s.path)
	tr, err := btree.Open(s.path, btree.Options{PageSize: cfg.PageSize, KeySize: cfg.KeySize,
		ValueSize: cfg.ValueSize, PoolFrames: cfg.Pool, Tree: to})
	if err != nil {
		return err
	}
	s.tr, s.cfg = tr, cfg
	s.rng = rand.New(rand.NewSource(1))
	return nil
}

// reopen flushes and reopens the tree, which empties the buffer pool:
// the next accesses are "cold", as in the benchmark's measured phase.
func (s *server) reopen() error {
	if err := s.tr.Close(); err != nil {
		return err
	}
	to, _ := btree.ParseTreeOptions(s.cfg.Options)
	to.MaxKeys = s.cfg.MaxKeys
	tr, err := btree.Open(s.path, btree.Options{PageSize: s.cfg.PageSize, KeySize: s.cfg.KeySize,
		ValueSize: s.cfg.ValueSize, PoolFrames: s.cfg.Pool, Tree: to})
	s.tr = tr
	return err
}

// key encodes a typed key: a number goes big-endian into the last 8 bytes
// (so numeric order = byte order), a word is upper-cased letters.
func (s *server) key(text string) []byte {
	k := make([]byte, s.cfg.KeySize)
	if n, err := strconv.ParseUint(text, 10, 64); err == nil {
		binary.BigEndian.PutUint64(k[len(k)-8:], n)
		return k
	}
	copy(k, strings.ToUpper(text))
	return k
}

func (s *server) value(text string) []byte {
	v := make([]byte, s.cfg.ValueSize)
	copy(v, text)
	return v
}

// ---- state ------------------------------------------------------------

// Node is one tree node for drawing.
type Node struct {
	ID   uint64   `json:"id"`
	Leaf bool     `json:"leaf"`
	Keys []string `json:"keys"`
}

// LevelShape summarises one level of a big tree.
type LevelShape struct {
	Nodes   int     `json:"nodes"`
	Keys    int     `json:"keys"`
	AvgKeys float64 `json:"avg_keys"`
}

// State is everything the page needs to redraw.
type State struct {
	Config    TreeConfig   `json:"config"`
	Options   string       `json:"options"`
	T         int          `json:"t"`
	MaxKeys   int          `json:"max_keys"`
	Stats     index.Stats  `json:"stats"`
	LMin      int          `json:"l_min"` // theorem bounds on the number of levels
	LMax      int          `json:"l_max"`
	Pages     uint64       `json:"pages"`
	FileBytes uint64       `json:"file_bytes"`
	FreeHead  uint64       `json:"free_head"`
	FreeCount uint64       `json:"free_count"`
	PoolSize  int          `json:"pool_size"`
	Levels    [][]Node     `json:"levels,omitempty"` // only for small trees (drawable)
	Shape     []LevelShape `json:"shape"`
	Running   bool         `json:"running"`
}

// bounds returns ⌈log_2t(n+1)⌉ ≤ L ≤ ⌊log_t((n+1)/2)⌋ + 1.
func bounds(n uint64, t int) (int, int) {
	if n == 0 {
		return 1, 1
	}
	fn, ft := float64(n), float64(t)
	return int(math.Ceil(math.Log(fn+1)/math.Log(2*ft) - 1e-9)),
		int(math.Floor(math.Log((fn+1)/2)/math.Log(ft)+1e-9)) + 1
}

func (s *server) state() (State, error) {
	st := s.tr.Stats()
	lo, hi := bounds(st.Records, s.tr.T())
	h, c := s.tr.FreeList()
	out := State{Config: s.cfg, Options: s.tr.Options().Tree.String(), T: s.tr.T(), MaxKeys: s.tr.MaxKeysPerNode(),
		Stats: st, LMin: lo, LMax: hi, Pages: s.tr.PageCount(), FileBytes: s.tr.PageCount() * uint64(s.cfg.PageSize),
		FreeHead: h, FreeCount: c, PoolSize: s.cfg.Pool, Running: s.running}
	levels, err := s.tr.Levels()
	if err != nil {
		return out, err
	}
	total := 0
	for _, row := range levels {
		ls := LevelShape{Nodes: len(row)}
		for _, n := range row {
			ls.Keys += len(n.Keys)
		}
		ls.AvgKeys = float64(ls.Keys) / float64(ls.Nodes)
		out.Shape = append(out.Shape, ls)
		total += len(row)
	}
	if total <= 120 { // small enough to draw node by node
		for _, row := range levels {
			var r []Node
			for _, n := range row {
				nd := Node{ID: uint64(n.ID), Leaf: n.Leaf, Keys: []string{}}
				for _, k := range n.Keys {
					nd.Keys = append(nd.Keys, btree.FormatKey(k))
				}
				r = append(r, nd)
			}
			out.Levels = append(out.Levels, r)
		}
	}
	return out, nil
}

func (s *server) apiState(r *http.Request) (any, error) { return s.state() }

func (s *server) apiReset(r *http.Request) (any, error) {
	var cfg TreeConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		return nil, err
	}
	if err := s.reset(cfg); err != nil {
		return nil, err
	}
	return s.state()
}

// ---- commands ---------------------------------------------------------

// Cmd is one playground command.
type Cmd struct {
	Op    string `json:"op"` // put | get | del | fill | lecture | scan | cold
	Key   string `json:"key"`
	Key2  string `json:"key2"`
	Value string `json:"value"`
	N     int    `json:"n"`
	Order string `json:"order"` // fill: random | sequential
}

// CmdResult reports what a command did and what it cost.
type CmdResult struct {
	Message string            `json:"message"`
	IO      index.IOCounters  `json:"io"`
	Trace   []btree.TraceStep `json:"trace,omitempty"`
	Changed []uint64          `json:"changed,omitempty"` // pages whose content changed
	Millis  float64           `json:"millis"`
	State   State             `json:"state"`
}

func (s *server) apiCmd(r *http.Request) (any, error) {
	var c Cmd
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		return nil, err
	}
	snap := s.snapshot() // before the I/O window: walking the tree costs fetches
	before := s.tr.IO()
	start := time.Now()
	res := CmdResult{}
	var err error
	switch c.Op {
	case "put":
		v := c.Value
		if v == "" {
			v = c.Key
		}
		err = s.tr.Put(s.key(c.Key), s.value(v))
		res.Message = "put " + c.Key
	case "get":
		if res.Trace, err = s.tr.Trace(s.key(c.Key)); err == nil {
			if res.Trace[len(res.Trace)-1].Found {
				res.Message = fmt.Sprintf("get %s: tìm thấy ở page %d", c.Key, res.Trace[len(res.Trace)-1].Page)
			} else {
				res.Message = fmt.Sprintf("get %s: không có (dừng ở leaf page %d)", c.Key, res.Trace[len(res.Trace)-1].Page)
			}
		}
	case "del":
		var ok bool
		if ok, err = s.tr.Delete(s.key(c.Key)); err == nil {
			res.Message = "delete " + c.Key
			if !ok {
				res.Message += ": không có key này"
			}
		}
	case "fill":
		if c.N <= 0 || c.N > 2_000_000 {
			return nil, errors.New("fill: n must be 1..2,000,000")
		}
		base := s.tr.Stats().Records
		// Random keys come from [1, 50 × final size]: small enough to read in
		// the drawing (3-4 digits for a lecture-sized tree), sparse enough
		// that few collide. A collision is an overwrite, so report the real
		// number of new keys.
		span := int64(max(99, 50*(base+uint64(c.N))))
		for i := 0; i < c.N && err == nil; i++ {
			var k uint64
			if c.Order == "sequential" {
				k = (base + uint64(i) + 1) * 10
			} else {
				k = uint64(s.rng.Int63n(span)) + 1
			}
			err = s.tr.Put(s.key(strconv.FormatUint(k, 10)), s.value("v"))
		}
		res.Message = fmt.Sprintf("fill %d (%s): %d key mới", c.N, c.Order, s.tr.Stats().Records-base)
	case "lecture":
		if s.tr.Stats().Records != 0 || s.tr.MaxKeysPerNode() != 5 {
			return nil, errors.New("lecture tree cần cây rỗng với max keys = 5 (t = 3): bấm Reset với preset Lecture")
		}
		err = s.tr.LoadLevels(lectureTree, s.key, s.value("x"))
		res.Message = "nạp cây slide 30 (t = 3)"
	case "scan":
		var end []byte
		if c.Key2 != "" {
			end = s.key(c.Key2)
		}
		var ks []string
		err = s.tr.Scan(s.key(c.Key), end, func(k, _ []byte) bool {
			ks = append(ks, btree.FormatKey(k))
			return len(ks) < 100
		})
		res.Message = "scan: " + strings.Join(ks, " ")
	case "cold":
		err = s.reopen()
		res.Message = "flush + mở lại: buffer pool rỗng (cold)"
	case "flush":
		err = s.tr.Flush()
		res.Message = "flush: ghi mọi dirty page xuống đĩa"
	default:
		return nil, fmt.Errorf("unknown op %q", c.Op)
	}
	if err != nil {
		return nil, err
	}
	res.Millis = float64(time.Since(start).Microseconds()) / 1000
	if c.Op != "cold" {
		res.IO = s.tr.IO().Sub(before) // measured before diff/state walk the tree
	}
	res.Changed = s.diff(snap)
	res.State, err = s.state()
	return res, err
}

// snapshot records each small-tree node's keys, so a command can report
// which pages it changed (the page highlights them).
func (s *server) snapshot() map[uint64]string {
	if s.tr.PageCount() > 200 {
		return nil
	}
	levels, err := s.tr.Levels()
	if err != nil {
		return nil
	}
	m := map[uint64]string{}
	for _, row := range levels {
		for _, n := range row {
			var b strings.Builder
			for _, k := range n.Keys {
				b.WriteString(btree.FormatKey(k) + " ")
			}
			m[uint64(n.ID)] = b.String()
		}
	}
	return m
}

func (s *server) diff(old map[uint64]string) []uint64 {
	if old == nil {
		return nil
	}
	var out []uint64
	for id, v := range s.snapshot() {
		if o, ok := old[id]; !ok || o != v {
			out = append(out, id)
		}
	}
	return out
}

// ---- on-disk inspection -----------------------------------------------

func (s *server) apiTrace(r *http.Request) (any, error) {
	text := r.URL.Query().Get("key")
	if text == "" {
		k, err := s.sampleKey()
		if err != nil {
			return nil, err
		}
		text = btree.FormatKey(k)
	}
	// Reopen after sampling: the sample walk would otherwise warm the very
	// path the trace follows.
	if r.URL.Query().Get("cold") == "1" {
		if err := s.reopen(); err != nil {
			return nil, err
		}
	}
	before := s.tr.IO()
	steps, err := s.tr.Trace(s.key(text))
	if err != nil {
		return nil, err
	}
	return map[string]any{"key": text, "steps": steps, "io": s.tr.IO().Sub(before), "page_size": s.cfg.PageSize}, nil
}

// sampleKey picks an existing key by a random walk from the root to a leaf
// (done before the measured trace, so its fetches are not counted there).
func (s *server) sampleKey() ([]byte, error) {
	id := pager.PageID(s.tr.Root())
	for {
		buf, err := s.tr.PageBytes(id)
		if err != nil {
			return nil, err
		}
		n := page.CellCount(buf)
		if n == 0 {
			return nil, errors.New("cây rỗng")
		}
		if page.IsLeaf(buf) {
			c := page.Cell(buf, s.rng.Intn(n))
			return append([]byte(nil), c[8:8+s.cfg.KeySize]...), nil
		}
		i := s.rng.Intn(n + 1)
		if i == n {
			id = pager.PageID(page.Aux1(buf))
		} else {
			id = pager.PageID(binary.LittleEndian.Uint64(page.Cell(buf, i)))
		}
	}
}

// Field is one decoded header field.
type Field struct {
	Name  string `json:"name"`
	From  int    `json:"from"`
	To    int    `json:"to"` // inclusive
	Value string `json:"value"`
}

// Slot is one slot-array entry and the cell it points to.
type Slot struct {
	Index  int    `json:"index"`
	At     int    `json:"at"`     // byte offset of the slot itself
	Offset int    `json:"offset"` // where its cell starts
	Child  uint64 `json:"child"`
	Key    string `json:"key"`
	KeyHex string `json:"key_hex"`
}

func (s *server) apiPage(r *http.Request) (any, error) {
	id, err := strconv.ParseUint(r.URL.Query().Get("id"), 10, 64)
	if err != nil {
		return nil, err
	}
	if id >= s.tr.PageCount() {
		return nil, fmt.Errorf("page %d does not exist (file has %d pages)", id, s.tr.PageCount())
	}
	buf, err := s.tr.PageBytes(pager.PageID(id))
	if err != nil {
		return nil, err
	}
	u16 := func(o int) int { return int(binary.LittleEndian.Uint16(buf[o:])) }
	out := map[string]any{"id": id, "page_size": len(buf), "offset": id * uint64(len(buf)),
		"header_hex": hex.EncodeToString(buf[:page.HeaderSize])}
	typ := page.Type(buf)
	names := map[uint8]string{page.TypeFree: "free", page.TypeMeta: "meta", page.TypeBTreeNode: "btree_node", page.TypeFreelist: "freelist"}
	out["type"] = names[typ]
	if id == 0 {
		// The meta page is rewritten on Flush; flush so it shows the live tree.
		if err := s.tr.Flush(); err != nil {
			return nil, err
		}
		if buf, err = s.tr.PageBytes(0); err != nil {
			return nil, err
		}
		m, err := page.DecodeMeta(buf)
		if err != nil {
			return nil, err
		}
		out["meta"] = m
		out["meta_hex"] = hex.EncodeToString(buf[40:104])
		return out, nil
	}
	if typ != page.TypeBTreeNode {
		out["fields"] = []Field{{"page_type", 0, 0, fmt.Sprint(typ)}, {"aux1 (next free)", 16, 23, fmt.Sprint(page.Aux1(buf))}}
		return out, nil
	}
	n := page.CellCount(buf)
	out["fields"] = []Field{
		{"page_type", 0, 0, fmt.Sprintf("%d = btree_node", typ)},
		{"flags", 1, 1, fmt.Sprintf("%d (bit 0: leaf = %v)", buf[1], page.IsLeaf(buf))},
		{"cell_count", 2, 3, fmt.Sprint(n)},
		{"free_start", 4, 5, fmt.Sprintf("%d (end of slot array)", u16(4))},
		{"free_end", 6, 7, fmt.Sprintf("%d (start of cell area)", u16(6))},
		{"page_id", 8, 15, fmt.Sprint(page.ID(buf))},
		{"aux1", 16, 23, fmt.Sprintf("%d (rightmost child)", page.Aux1(buf))},
		{"aux2", 24, 31, fmt.Sprint(page.Aux2(buf))},
		{"checksum", 32, 35, fmt.Sprintf("0x%08X (CRC32C, set on write-back)", binary.LittleEndian.Uint32(buf[32:]))},
		{"frag_bytes", 36, 37, fmt.Sprint(u16(36))},
		{"cell_size", 38, 39, fmt.Sprintf("%d = 8 child + %d key + %d value", page.CellSize(buf), s.cfg.KeySize, s.cfg.ValueSize)},
	}
	var slots []Slot
	for i := 0; i < n; i++ {
		off := u16(page.HeaderSize + 2*i)
		cell := page.Cell(buf, i)
		k := cell[8 : 8+s.cfg.KeySize]
		slots = append(slots, Slot{Index: i, At: page.HeaderSize + 2*i, Offset: off,
			Child: binary.LittleEndian.Uint64(cell), Key: btree.FormatKey(k), KeyHex: hex.EncodeToString(k)})
	}
	out["slots"] = slots
	out["leaf"] = page.IsLeaf(buf)
	out["free_start"], out["free_end"] = u16(4), u16(6)
	out["cell_size"] = page.CellSize(buf)
	out["free_space"] = page.FreeSpace(buf)
	return out, nil
}

// ---- benchmark runs ---------------------------------------------------

func (s *server) apiRun(w http.ResponseWriter, r *http.Request) {
	var cfg runner.Config
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, nil, err)
		return
	}
	if cfg.N <= 0 || cfg.N > 2_000_000 || cfg.M <= 0 || cfg.M > 1_000_000 {
		writeJSON(w, nil, errors.New("demo limits: 1 ≤ N ≤ 2,000,000 and 1 ≤ ops ≤ 1,000,000 (bigger runs: cmd/runall)"))
		return
	}
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		writeJSON(w, nil, errors.New("a run is already in progress"))
		return
	}
	s.running = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.running = false; s.mu.Unlock() }()

	cfg.RunID = fmt.Sprintf("ui-%d", time.Now().UnixNano())
	cfg.Batch, cfg.Check = "ui", true
	row, err := runner.Run(cfg, s.dir)
	writeJSON(w, row, err)
}

func (s *server) apiResults(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/results/")
	if name != "rq1" && name != "rq2" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/csv")
	http.ServeFile(w, r, filepath.Join(s.results, name+".csv"))
}
