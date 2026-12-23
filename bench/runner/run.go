// Package runner executes one benchmark run (SPEC §6.2, REQ-BENCH-*):
// load → Flush → Close → reopen (cold buffer pool) → measure → Flush, with
// every counter snapshotted around each phase, and appends one CSV row.
package runner

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/vodinhphuc/dbbench/bench/workload"
	_ "github.com/vodinhphuc/dbbench/btree" // registers the "btree" engine
	"github.com/vodinhphuc/dbbench/index"
	"github.com/vodinhphuc/dbbench/storage/page"
)

// Config is one run (SPEC §7.1 subset).
type Config struct {
	RunID     string            `json:"run_id"`
	Batch     string            `json:"batch"`
	Engine    string            `json:"engine"`
	Options   map[string]string `json:"options"`
	PageSize  int               `json:"page_size"`
	KeySize   int               `json:"key_size"`
	ValueSize int               `json:"value_size"`
	N         int               `json:"n_records"`  // loaded before measuring
	M         int               `json:"ops"`        // measured operations
	LoadOrder string            `json:"load_order"` // sequential | random
	Workload  string            `json:"workload"`   // W1..W7
	Dist      string            `json:"distribution"`
	Theta     float64           `json:"theta"`
	PoolPct   float64           `json:"pool_pct"`  // buffer pool as % of the data pages (5)
	BatchOps  int               `json:"batch_ops"` // Flush every this many writes (1000)
	Rep       int               `json:"rep"`
	Seed      int64             `json:"seed"`
	Check     bool              `json:"check"` // run the invariant checker at the end
}

// Defaults fills unset fields with SPEC §6.4's standard configuration.
func (c *Config) Defaults() {
	if c.Engine == "" {
		c.Engine = "btree"
	}
	if c.PageSize == 0 {
		c.PageSize = 4096
	}
	if c.KeySize == 0 {
		c.KeySize = 16
	}
	if c.ValueSize == 0 {
		c.ValueSize = 100
	}
	if c.LoadOrder == "" {
		c.LoadOrder = "random"
	}
	if c.Dist == "" {
		c.Dist = "uniform"
	}
	if c.Theta == 0 {
		c.Theta = 0.99
	}
	if c.PoolPct == 0 {
		c.PoolPct = 5
	}
	if c.BatchOps == 0 {
		c.BatchOps = 1000
	}
	if c.Workload == "" {
		c.Workload = "W3"
	}
	if c.Seed == 0 {
		c.Seed = int64(1000 + c.Rep)
	}
}

// PoolFrames sizes the pool as PoolPct of the expected data pages
// (random inserts fill ~69% of each node), at least 16.
func (c Config) PoolFrames() int {
	K := page.BTreeMaxKeys(c.PageSize, c.KeySize, c.ValueSize)
	if mk := c.Options["max_keys"]; mk != "" {
		fmt.Sscan(mk, &K)
	}
	maxKeys := 2*page.MinDegree(K) - 1
	pages := float64(c.N+c.M) / (float64(maxKeys) * 0.69)
	return max(16, int(math.Ceil(pages*c.PoolPct/100)))
}

// Row is one line of runs.csv.
type Row map[string]any

// Columns is the CSV header, in order.
var Columns = []string{
	"run_id", "batch", "engine", "options", "workload", "distribution", "load_order",
	"n_records", "ops", "key_size", "value_size", "page_size", "pool_frames", "batch_ops", "rep", "seed",
	// load phase (building the tree: RQ1)
	"load_secs", "load_inserts_per_sec", "load_reads", "load_writes", "load_fetches", "load_fsyncs",
	"height", "min_degree_t", "max_keys", "data_pages", "fill_factor", "splits",
	// measured phase
	"secs", "ops_per_sec", "p50_us", "p99_us", "p999_us",
	"page_fetches", "page_reads", "page_writes", "fsyncs", "pool_hits", "pool_misses", "new_pages", "hit_rate",
	"reads_per_op", "writes_per_op", "io_per_op", "fetches_per_op", "read_ops",
	"bytes_user", "bytes_disk", "write_amp", "space_amp", "file_bytes", "live_bytes",
	"end_height", "end_fill_factor", "end_splits", "merges", "borrows", "redistributions", "not_found",
	"gc_cycles", "sanity_ok", "sanity_notes", "structure_ok", "started_at", "finished_at",
}

// Run executes cfg in dir (the database file is deleted afterwards).
func Run(cfg Config, dir string) (Row, error) {
	cfg.Defaults()
	path := filepath.Join(dir, cfg.RunID+".db")
	os.Remove(path)
	defer os.Remove(path)
	ic := index.Config{Engine: cfg.Engine, PageSize: cfg.PageSize, KeySize: cfg.KeySize,
		ValueSize: cfg.ValueSize, PoolFrames: cfg.PoolFrames(), Options: cfg.Options}
	row := Row{"started_at": time.Now().UTC().Format(time.RFC3339)}
	for k, v := range map[string]any{
		"run_id": cfg.RunID, "batch": cfg.Batch, "engine": cfg.Engine, "options": optString(cfg.Options),
		"workload": cfg.Workload, "distribution": cfg.Dist, "load_order": cfg.LoadOrder,
		"n_records": cfg.N, "ops": cfg.M, "key_size": cfg.KeySize, "value_size": cfg.ValueSize,
		"page_size": cfg.PageSize, "pool_frames": ic.PoolFrames, "batch_ops": cfg.BatchOps, "rep": cfg.Rep, "seed": cfg.Seed,
	} {
		row[k] = v
	}

	// ---- load ----
	ix, err := index.Open(path, ic)
	if err != nil {
		return nil, err
	}
	ids, err := workload.LoadOrder(cfg.LoadOrder, cfg.N, cfg.Seed)
	if err != nil {
		ix.Close()
		return nil, err
	}
	vrng := rand.New(rand.NewSource(cfg.Seed * 31))
	val := workload.Value(vrng, cfg.ValueSize)
	io0, t0 := ix.IO(), time.Now()
	for i, id := range ids {
		val[0], val[1] = byte(i), byte(i>>8)
		if err := ix.Put(workload.Key(uint64(id)*workload.Stride, cfg.KeySize), val); err != nil {
			ix.Close()
			return nil, fmt.Errorf("load insert %d: %w", i, err)
		}
		if (i+1)%cfg.BatchOps == 0 {
			if err := ix.Flush(); err != nil {
				ix.Close()
				return nil, err
			}
		}
	}
	if err := ix.Flush(); err != nil {
		ix.Close()
		return nil, err
	}
	ld, lsecs := ix.IO().Sub(io0), time.Since(t0).Seconds()
	st := ix.Stats()
	row["load_secs"], row["load_inserts_per_sec"] = lsecs, float64(cfg.N)/math.Max(lsecs, 1e-9)
	row["load_reads"], row["load_writes"], row["load_fetches"], row["load_fsyncs"] = ld.Reads, ld.Writes, ld.Fetches, ld.Syncs
	row["height"], row["min_degree_t"], row["max_keys"] = st.Height, st.MinDegreeT, st.MaxKeys
	row["data_pages"], row["fill_factor"], row["splits"] = st.DataPages, st.FillFactor, st.Splits
	if err := ix.Close(); err != nil {
		return nil, err
	}

	// ---- reopen: the buffer pool starts empty (cold) ----
	// The OS page cache cannot be dropped without root on this machine, so
	// latency may benefit from it; page counts do not (they count pread calls).
	if ix, err = index.Open(path, ic); err != nil {
		return nil, err
	}
	defer ix.Close()
	gen, err := workload.NewGenerator(cfg.Workload, cfg.Dist, cfg.Theta, uint64(cfg.N), cfg.Seed)
	if err != nil {
		return nil, err
	}
	lat := make([]int64, 0, cfg.M)
	var bytesUser, writes, readOps, notFound uint64
	var gc0 runtime.MemStats
	runtime.ReadMemStats(&gc0)
	io0, t0 = ix.IO(), time.Now()
	for i := 0; i < cfg.M; i++ {
		op := gen.Next()
		k := workload.Key(op.Key, cfg.KeySize)
		s := time.Now()
		switch op.Kind {
		case workload.OpGet:
			_, found, e := ix.Get(k)
			err, readOps = e, readOps+1
			if !found {
				notFound++
			}
		case workload.OpUpdate, workload.OpInsert:
			val[0], val[1] = byte(i), byte(i>>8)
			err, writes, bytesUser = ix.Put(k, val), writes+1, bytesUser+uint64(cfg.KeySize+cfg.ValueSize)
		case workload.OpDelete:
			var found bool
			found, err = ix.Delete(k)
			writes, bytesUser = writes+1, bytesUser+uint64(cfg.KeySize)
			if !found {
				notFound++
			}
		case workload.OpScan:
			n := 0
			err = ix.Scan(k, nil, func(_, _ []byte) bool { n++; return n < op.ScanLen })
			readOps++
		}
		lat = append(lat, time.Since(s).Nanoseconds())
		if err != nil {
			return nil, fmt.Errorf("op %d (%v): %w", i, op.Kind, err)
		}
		if op.Kind != workload.OpGet && op.Kind != workload.OpScan && writes%uint64(cfg.BatchOps) == 0 {
			if err := ix.Flush(); err != nil {
				return nil, err
			}
		}
	}
	if err := ix.Flush(); err != nil {
		return nil, err
	}
	d, secs := ix.IO().Sub(io0), time.Since(t0).Seconds()
	var gc1 runtime.MemStats
	runtime.ReadMemStats(&gc1)
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	pct := func(p float64) float64 {
		if len(lat) == 0 {
			return 0
		}
		return float64(lat[min(len(lat)-1, int(p*float64(len(lat))))]) / 1000
	}
	m := float64(max(cfg.M, 1))
	st = ix.Stats()
	row["secs"], row["ops_per_sec"] = secs, m/math.Max(secs, 1e-9)
	row["p50_us"], row["p99_us"], row["p999_us"] = pct(0.50), pct(0.99), pct(0.999)
	row["page_fetches"], row["page_reads"], row["page_writes"], row["fsyncs"] = d.Fetches, d.Reads, d.Writes, d.Syncs
	row["pool_hits"], row["pool_misses"], row["new_pages"] = d.Hits, d.Misses, d.NewPages
	row["hit_rate"] = float64(d.Hits) / math.Max(float64(d.Fetches), 1)
	row["reads_per_op"], row["writes_per_op"] = float64(d.Reads)/m, float64(d.Writes)/m
	row["io_per_op"], row["fetches_per_op"] = float64(d.Reads+d.Writes)/m, float64(d.Fetches)/m
	row["read_ops"], row["not_found"] = readOps, notFound
	row["bytes_user"], row["bytes_disk"] = bytesUser, d.BytesWritten
	row["write_amp"] = float64(d.BytesWritten) / math.Max(float64(bytesUser), 1)
	row["space_amp"] = float64(st.FileBytes) / math.Max(float64(st.LiveBytes), 1)
	row["file_bytes"], row["live_bytes"] = st.FileBytes, st.LiveBytes
	// Structure counters restart at reopen, so end_splits etc. cover the measured phase only.
	row["end_height"], row["end_fill_factor"], row["end_splits"] = st.Height, st.FillFactor, st.Splits
	row["merges"], row["borrows"], row["redistributions"] = st.Merges, st.Borrows, st.Redistributions
	row["gc_cycles"] = gc1.NumGC - gc0.NumGC

	// Sanity (REQ-BENCH-05).
	var notes []string
	if d.Hits+d.Misses+d.NewPages != d.Fetches { // a new page is fetched but never read
		notes = append(notes, "hits+misses+new_pages!=fetches")
	}
	if cfg.Workload == "W3" && float64(d.Reads)/m > float64(st.Height)+1e-9 {
		notes = append(notes, fmt.Sprintf("reads/op %.2f > height %d", float64(d.Reads)/m, st.Height))
	}
	if cfg.Workload == "W3" && notFound != 0 {
		notes = append(notes, fmt.Sprintf("%d gets missed", notFound))
	}
	row["sanity_ok"], row["sanity_notes"] = len(notes) == 0, strings.Join(notes, ";")
	row["structure_ok"] = ""
	if cfg.Check {
		if err := ix.Check(); err != nil {
			row["structure_ok"] = false
			row["sanity_notes"] = strings.TrimPrefix(row["sanity_notes"].(string)+";"+err.Error(), ";")
			row["sanity_ok"] = false
		} else {
			row["structure_ok"] = true
		}
	}
	row["finished_at"] = time.Now().UTC().Format(time.RFC3339)
	return row, nil
}

func optString(o map[string]string) string {
	if len(o) == 0 {
		return "default"
	}
	b, _ := json.Marshal(o) // map keys are sorted: canonical
	return string(b)
}

// AppendCSV appends row to path as one write (header first if the file is new).
func AppendCSV(path string, row Row) error {
	var b strings.Builder
	if fi, err := os.Stat(path); err != nil || fi.Size() == 0 {
		b.WriteString(strings.Join(Columns, ",") + "\n")
	}
	for i, c := range Columns {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(csvField(row[c]))
	}
	b.WriteByte('\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(b.String()); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func csvField(v any) string {
	var s string
	switch x := v.(type) {
	case nil:
		return ""
	case float64:
		s = fmt.Sprintf("%.6g", x)
	default:
		s = fmt.Sprint(x)
	}
	if strings.ContainsAny(s, ",\"\n") {
		s = `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}
