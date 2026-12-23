// Command runall expands an experiment matrix and runs every configuration
// as its own bin/bench process (REQ-ENV-01..04): fresh memory per run, run
// order shuffled by seed so slow drift in the machine does not line up
// with one variable, and runs already in the CSV are skipped (resume).
//
//	runall -spec experiments/rq1.json -out results/rq1.csv
package main

import (
	"bufio"
	"crypto/sha1"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Spec: each matrix is base ∪ one value from every axis, repeated reps times.
type Spec struct {
	Batch    string   `json:"batch"`
	Seed     int64    `json:"seed"`
	Base     Obj      `json:"base"`
	Matrices []Matrix `json:"matrices"`
}

type Matrix struct {
	Name string           `json:"name"`
	Base Obj              `json:"base"`
	Axes map[string][]any `json:"axes"` // key "options.delete" sets an option
	Reps int              `json:"reps"`
}

type Obj = map[string]any

func main() {
	specPath := flag.String("spec", "", "experiment spec JSON")
	out := flag.String("out", "results/runs.csv", "CSV to append to")
	bench := flag.String("bench", "bin/bench", "bench binary")
	dir := flag.String("dir", os.TempDir(), "directory for database files")
	dry := flag.Bool("dry", false, "only list the runs")
	flag.Parse()
	b, err := os.ReadFile(*specPath)
	check(err)
	var spec Spec
	check(json.Unmarshal(b, &spec))

	runs := expand(spec)
	done := doneRuns(*out)
	rand.New(rand.NewSource(spec.Seed)).Shuffle(len(runs), func(i, j int) { runs[i], runs[j] = runs[j], runs[i] })
	todo := runs[:0:0]
	for _, r := range runs {
		if !done[r["run_id"].(string)] {
			todo = append(todo, r)
		}
	}
	fmt.Printf("%s: %d runs, %d already done, %d to run\n", spec.Batch, len(runs), len(runs)-len(todo), len(todo))
	if *dry {
		for _, r := range todo {
			fmt.Println(r["run_id"])
		}
		return
	}
	check(os.MkdirAll("runs", 0o755))
	start := time.Now()
	for i, r := range todo {
		cfgPath := filepath.Join("runs", r["run_id"].(string)+".json")
		jb, _ := json.MarshalIndent(r, "", "  ")
		check(os.WriteFile(cfgPath, jb, 0o644))
		cmd := exec.Command(*bench, "-config", cfgPath, "-out", *out, "-dir", *dir)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		fmt.Printf("[%d/%d %s] ", i+1, len(todo), time.Since(start).Round(time.Second))
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "run %s failed: %v\n", r["run_id"], err)
		}
	}
}

func expand(spec Spec) []Obj {
	var out []Obj
	for _, m := range spec.Matrices {
		keys := make([]string, 0, len(m.Axes))
		for k := range m.Axes {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		combos := []Obj{{}}
		for _, k := range keys {
			var next []Obj
			for _, c := range combos {
				for _, v := range m.Axes[k] {
					n := Obj{}
					for a, b := range c {
						n[a] = b
					}
					n[k] = v
					next = append(next, n)
				}
			}
			combos = next
		}
		reps := max(m.Reps, 1)
		for _, c := range combos {
			for rep := 0; rep < reps; rep++ {
				cfg := Obj{"options": Obj{}}
				for _, src := range []Obj{spec.Base, m.Base, c} {
					for k, v := range src {
						set(cfg, k, v)
					}
				}
				cfg["rep"] = rep
				cfg["seed"] = spec.Seed*1000 + int64(rep)
				cfg["batch"] = spec.Batch + "/" + m.Name
				var parts []string
				for _, k := range keys {
					parts = append(parts, fmt.Sprintf("%s=%v", k, c[k]))
				}
				h := sha1.Sum([]byte(spec.Batch + m.Name + strings.Join(parts, ",") + fmt.Sprint(m.Base)))
				cfg["run_id"] = fmt.Sprintf("%s-%s-%x-r%d", spec.Batch, m.Name, h[:4], rep)
				out = append(out, cfg)
			}
		}
	}
	return out
}

// set assigns k = v, where "options.x" goes into the options object.
func set(cfg Obj, k string, v any) {
	if o, ok := strings.CutPrefix(k, "options."); ok {
		if s, isStr := v.(string); isStr && s == "default" {
			return
		}
		cfg["options"].(Obj)[o] = fmt.Sprint(v)
		return
	}
	if k == "options" {
		for a, b := range v.(Obj) {
			cfg["options"].(Obj)[a] = fmt.Sprint(b)
		}
		return
	}
	cfg[k] = v
}

func doneRuns(csvPath string) map[string]bool {
	done := map[string]bool{}
	f, err := os.Open(csvPath)
	if err != nil {
		return done
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		if id, _, ok := strings.Cut(sc.Text(), ","); ok {
			done[id] = true
		}
	}
	return done
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "runall:", err)
		os.Exit(1)
	}
}
