// Command repl is an interactive B-tree for the live demo. After every
// command it prints the page I/O that command cost.
//
//	repl -max-keys 5           # t = 3, small nodes like the lecture
//	repl                       # real capacity (K from the page size)
//
// Keys are words (letters, compared alphabetically) or numbers.
package main

import (
	"bufio"
	"encoding/binary"
	"flag"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vodinhphuc/dbbench/btree"
	"github.com/vodinhphuc/dbbench/index"
)

const keySize, valueSize = 16, 16

func key(s string) []byte {
	k := make([]byte, keySize)
	if n, err := strconv.ParseUint(s, 10, 64); err == nil {
		binary.BigEndian.PutUint64(k[keySize-8:], n)
		return k
	}
	copy(k, strings.ToUpper(s))
	return k
}

func value(s string) []byte {
	v := make([]byte, valueSize)
	copy(v, s)
	return v
}

var lectureTree = [][]string{{"G M P X"}, {"A C D E", "J K", "N O", "R S T U V", "Y Z"}}

const help = `commands:
  put <k> [v]     insert or overwrite        get <k>        search
  del <k>         delete                     scan <a> [b]   keys in [a, b)
  tree            print every level (page ids + keys)
  shape           per-level node/key counts (for big trees)
  stats           height, fill, splits, merges, theory bounds
  fill <n>        insert n random numeric keys
  lecture         load the lecture's slide 30 tree (needs -max-keys 5, empty tree)
  options         show the tree options        help, quit`

func main() {
	file := flag.String("file", "", "database file (default: a fresh temp file)")
	pageSize := flag.Int("page-size", 4096, "page size")
	maxKeys := flag.Int("max-keys", 0, "node capacity override (5 = lecture's t=3; 0 = from page size)")
	pool := flag.Int("pool", 64, "buffer pool frames")
	opts := flag.String("options", "", "tree options, e.g. delete=lazy,split_ratio=skewed_90_10")
	flag.Parse()
	path := *file
	if path == "" {
		dir, _ := os.MkdirTemp("", "repl")
		defer os.RemoveAll(dir)
		path = filepath.Join(dir, "demo.db")
	}
	om := map[string]string{}
	for _, kv := range strings.Split(*opts, ",") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			om[k] = v
		}
	}
	to, err := btree.ParseTreeOptions(om)
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	to.MaxKeys = *maxKeys
	tr, err := btree.Open(path, btree.Options{PageSize: *pageSize, KeySize: keySize, ValueSize: valueSize, PoolFrames: *pool, Tree: to})
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	defer tr.Close()
	fmt.Printf("B-tree in %s: page %d B, t = %d (each node holds %d..%d keys)\n%s\n",
		path, *pageSize, tr.T(), tr.T()-1, tr.MaxKeysPerNode(), help)

	in := bufio.NewScanner(os.Stdin)
	rng := rand.New(rand.NewSource(1))
	for fmt.Print("> "); in.Scan(); fmt.Print("> ") {
		f := strings.Fields(in.Text())
		if len(f) == 0 {
			continue
		}
		before := tr.IO()
		var err error
		switch cmd := strings.ToLower(f[0]); {
		case cmd == "quit" || cmd == "exit":
			return
		case cmd == "help":
			fmt.Println(help)
			continue
		case cmd == "put" && len(f) >= 2:
			v := f[1]
			if len(f) > 2 {
				v = f[2]
			}
			err = tr.Put(key(f[1]), value(v))
		case cmd == "get" && len(f) == 2:
			var v []byte
			var ok bool
			if v, ok, err = tr.Get(key(f[1])); err == nil {
				if ok {
					fmt.Printf("found: %s\n", strings.TrimRight(string(v), "\x00"))
				} else {
					fmt.Println("not found")
				}
			}
		case cmd == "del" && len(f) == 2:
			var ok bool
			if ok, err = tr.Delete(key(f[1])); err == nil && !ok {
				fmt.Println("not found")
			}
		case cmd == "scan" && len(f) >= 2:
			var end []byte
			if len(f) > 2 {
				end = key(f[2])
			}
			n := 0
			err = tr.Scan(key(f[1]), end, func(k, _ []byte) bool {
				fmt.Print(btree.FormatKey(k), " ")
				n++
				return n < 200
			})
			fmt.Println()
		case cmd == "tree" || cmd == "shape":
			var s string
			if s, err = tr.Dump(cmd == "tree"); err == nil {
				fmt.Print(s)
			}
		case cmd == "stats":
			st := tr.Stats()
			n, t := float64(st.Records), float64(st.MinDegreeT)
			lo := math.Ceil(math.Log(n+1) / math.Log(2*t))
			hi := math.Floor(math.Log((n+1)/2)/math.Log(t)) + 1
			fmt.Printf("records %d, height L = %d (h = %d edges); theorem: %.0f ≤ L ≤ %.0f\n", st.Records, st.Height, st.Height-1, lo, hi)
			fmt.Printf("t = %d, node pages %d, fill %.1f%% of key slots, splits %d, merges %d, borrows %d, redistributions %d\n",
				st.MinDegreeT, st.DataPages, 100*st.FillFactor, st.Splits, st.Merges, st.Borrows, st.Redistributions)
		case cmd == "fill" && len(f) == 2:
			n, _ := strconv.Atoi(f[1])
			for i := 0; i < n && err == nil; i++ {
				err = tr.Put(key(strconv.FormatUint(rng.Uint64()>>16, 10)), value("x"))
			}
		case cmd == "lecture":
			err = tr.LoadLevels(lectureTree, key, value("x"))
			if err == nil {
				s, _ := tr.Dump(true)
				fmt.Print(s)
			}
		case cmd == "options":
			fmt.Println(tr.Options().Tree)
			continue
		default:
			fmt.Println("?", help)
			continue
		}
		if err != nil {
			fmt.Println("error:", err)
		}
		printIO(tr.IO().Sub(before))
	}
}

func printIO(d index.IOCounters) {
	fmt.Printf("  [page fetches %d (pool hits %d, misses %d) · disk reads %d, writes %d]\n",
		d.Fetches, d.Hits, d.Misses, d.Reads, d.Writes)
}
