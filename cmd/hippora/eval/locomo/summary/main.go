// Command hippora eval locomo summary reads LoCoMo per-conversation JSON
// reports (as written by `hippora eval locomo run -out-dir`) and prints a
// comparison table: per conversation, per category, and the aggregate.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

const minReliable = 20

type tally struct {
	Total   int `json:"total"`
	Correct int `json:"correct"`
}

type outcome struct {
	SampleID string `json:"sample_id"`
	Category int    `json:"category"`
	Correct  bool   `json:"correct"`
}

type report struct {
	Total      int              `json:"total"`
	Correct    int              `json:"correct"`
	Accuracy   float64          `json:"accuracy"`
	ByCategory map[string]tally `json:"by_category"`
	Outcomes   []outcome        `json:"outcomes"`
}

var catNames = map[int]string{1: "multi_hop", 2: "temporal", 3: "open_domain", 4: "single_hop"}

func main() {
	dir := flag.String("dir", "data/locomo/results", "directory containing per-conversation *.json reports")
	pattern := flag.String("pattern", "*.json", "glob for report files")
	flag.Parse()
	paths, err := filepath.Glob(filepath.Join(*dir, *pattern))
	if err != nil || len(paths) == 0 {
		fmt.Fprintf(os.Stderr, "summary: no reports matching %s in %s\n", *pattern, *dir)
		os.Exit(1)
	}
	sort.Strings(paths)
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read %s: %v\n", p, err)
			os.Exit(1)
		}
		var r report
		if err := json.Unmarshal(data, &r); err != nil {
			fmt.Fprintf(os.Stderr, "decode %s: %v\n", p, err)
			os.Exit(1)
		}
		fmt.Printf("%-24s accuracy=%.4f (%d/%d)\n", filepath.Base(p), r.Accuracy, r.Correct, r.Total)
		cats := make([]string, 0, len(r.ByCategory))
		for c := range r.ByCategory {
			cats = append(cats, c)
		}
		sort.Strings(cats)
		for _, c := range cats {
			t := r.ByCategory[c]
			fmt.Printf("  %-14s %.4f (%d/%d)\n", c, safeDiv(t.Correct, t.Total), t.Correct, t.Total)
		}
	}
}

func safeDiv(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}
