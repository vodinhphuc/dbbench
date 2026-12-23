// Command bench runs one benchmark configuration and appends a row to a CSV.
//
//	bench -config runs/x.json -out results/runs.csv
//	bench -n 100000 -ops 100000 -workload W3 -load-order random   (quick manual run)
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/vodinhphuc/dbbench/bench/runner"
)

func main() {
	var cfg runner.Config
	configPath := flag.String("config", "", "JSON run config (overrides the flags below)")
	out := flag.String("out", "results/runs.csv", "CSV file to append to")
	dir := flag.String("dir", os.TempDir(), "directory for the temporary database file")
	opts := flag.String("options", "", "tree options, e.g. split_ratio=skewed_90_10,delete=lazy")
	flag.IntVar(&cfg.N, "n", 100000, "records loaded before measuring")
	flag.IntVar(&cfg.M, "ops", 100000, "measured operations")
	flag.IntVar(&cfg.PageSize, "page-size", 4096, "page size")
	flag.IntVar(&cfg.KeySize, "key-size", 16, "key size")
	flag.IntVar(&cfg.ValueSize, "value-size", 100, "value size")
	flag.StringVar(&cfg.Workload, "workload", "W3", "W1..W7")
	flag.StringVar(&cfg.Dist, "dist", "uniform", "uniform | zipf")
	flag.StringVar(&cfg.LoadOrder, "load-order", "random", "sequential | random")
	flag.IntVar(&cfg.Rep, "rep", 0, "repetition number (also picks the seed)")
	flag.BoolVar(&cfg.Check, "check", true, "run the invariant checker at the end")
	flag.Parse()
	if *configPath != "" {
		b, err := os.ReadFile(*configPath)
		if err == nil {
			cfg = runner.Config{}
			err = json.Unmarshal(b, &cfg)
		}
		if err != nil {
			fail(err)
		}
	} else {
		cfg.RunID = fmt.Sprintf("manual-%s-n%d-r%d", cfg.Workload, cfg.N, cfg.Rep)
		cfg.Options = map[string]string{}
		for _, kv := range strings.Split(*opts, ",") {
			if k, v, ok := strings.Cut(kv, "="); ok {
				cfg.Options[k] = v
			}
		}
	}
	row, err := runner.Run(cfg, *dir)
	if err != nil {
		fail(err)
	}
	if err := runner.AppendCSV(*out, row); err != nil {
		fail(err)
	}
	fmt.Printf("%s: load %.1fs (L=%v fill=%.3f) | %s %.0f ops/s reads/op=%.3f writes/op=%.3f hit=%.3f sanity=%v %v\n",
		row["run_id"], row["load_secs"], row["height"], row["fill_factor"], row["workload"], row["ops_per_sec"],
		row["reads_per_op"], row["writes_per_op"], row["hit_rate"], row["sanity_ok"], row["sanity_notes"])
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "bench:", err)
	os.Exit(1)
}
