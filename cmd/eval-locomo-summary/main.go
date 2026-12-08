// Command eval-summary reads LoCoMo per-conversation JSON reports (as written
// by `eval-locomo -out-dir`) and prints a comparison table: per conversation,
// per category, and the aggregate. See docs 18 §10.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// minReliable is mirrored from internal/eval; kept local so this reporting tool
// stays a plain reader of the JSON reports.
const minReliable = 20

// report mirrors eval.LoCoMoReport's JSON shape (only the fields we summarise).
type report struct {
	Total      int                `json:"total"`
	Correct    int                `json:"correct"`
	Accuracy   float64            `json:"accuracy"`
	ByCategory map[string]tally   `json:"by_category"`
	Outcomes   []outcome          `json:"outcomes"`
}

type tally struct {
	Total   int `json:"total"`
	Correct int `json:"correct"`
}

type outcome struct {
	SampleID string `json:"sample_id"`
	Category int    `json:"category"`
	Correct  bool   `json:"correct"`
}

var catNames = map[int]string{1: "multi_hop", 2: "temporal", 3: "open_domain", 4: "single_hop"}

func main() {
	dir := flag.String("dir", "data/locomo/results", "directory containing per-conversation *.json reports")
	pattern := flag.String("pattern", "*.json", "glob for report files")
	flag.Parse()

	paths, err := filepath.Glob(filepath.Join(*dir, *pattern))
	if err != nil {
		fmt.Fprintln(os.Stderr, "glob:", err)
		os.Exit(1)
	}
	if len(paths) == 0 {
		fmt.Fprintf(os.Stderr, "no reports matching %s in %s\n", *pattern, *dir)
		os.Exit(1)
	}
	sort.Strings(paths)

	type row struct {
		name     string
		rep      report
		bySample map[string]*report
	}

	var rows []row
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

		// Split a possibly-aggregated report into per-sample buckets.
		bySample := map[string]*report{}
		for _, o := range r.Outcomes {
			b := bySample[o.SampleID]
			if b == nil {
				b = &report{ByCategory: map[string]tally{}}
				bySample[o.SampleID] = b
			}
			b.Total++
			name := catNames[o.Category]
			t := b.ByCategory[name]
			t.Total++
			if o.Correct {
				b.Correct++
				t.Correct++
			}
			b.ByCategory[name] = t
		}
		for _, b := range bySample {
			if b.Total > 0 {
				b.Accuracy = float64(b.Correct) / float64(b.Total)
			}
		}
		rows = append(rows, row{name: filepath.Base(p), rep: r, bySample: bySample})
	}

	// Per-sample comparison across reports.
	samples := map[string]bool{}
	for _, r := range rows {
		for s := range r.bySample {
			samples[s] = true
		}
	}
	names := make([]string, 0, len(samples))
	for s := range samples {
		names = append(names, s)
	}
	sort.Strings(names)

	fmt.Printf("Per conversation\n")
	header := fmt.Sprintf("%-10s", "sample")
	for _, r := range rows {
		header += fmt.Sprintf(" %-22s", r.name)
	}
	fmt.Println(header)

	aggByReport := make([]*report, len(rows))
	for _, s := range names {
		line := fmt.Sprintf("%-10s", s)
		for i, r := range rows {
			b := r.bySample[s]
			if b == nil {
				line += fmt.Sprintf(" %-22s", "-")
				continue
			}
			line += fmt.Sprintf(" %5.2f%% (%3d/%-3d)     ", b.Accuracy*100, b.Correct, b.Total)
			if aggByReport[i] == nil {
				aggByReport[i] = &report{ByCategory: map[string]tally{}}
			}
			aggByReport[i].Total += b.Total
			aggByReport[i].Correct += b.Correct
			for k, t := range b.ByCategory {
				a := aggByReport[i].ByCategory[k]
				a.Total += t.Total
				a.Correct += t.Correct
				aggByReport[i].ByCategory[k] = a
			}
		}
		fmt.Println(line)
	}

	// Aggregate + per-category comparison.
	fmt.Printf("\nAggregate\n")
	fmt.Printf("%-22s", "category")
	for _, r := range rows {
		fmt.Printf(" %-14s", r.name)
	}
	fmt.Println()
	fmt.Printf("%-22s", "overall")
	for _, a := range aggByReport {
		acc := 0.0
		if a.Total > 0 {
			acc = float64(a.Correct) / float64(a.Total)
		}
		fmt.Printf(" %5.2f%% (%-4d)  ", acc*100, a.Total)
	}
	fmt.Println()
	for _, cat := range []int{1, 2, 3, 4} {
		cn := catNames[cat]
		fmt.Printf("%-22s", cn)
		for _, a := range aggByReport {
			t := a.ByCategory[cn]
			// No questions => "-" (not 0.00%, which would read as a score).
			// Fewer than minReliable questions => "*" because one answer moves
			// the percentage by several points.
			switch {
			case t.Total == 0:
				fmt.Printf(" %-14s", "-")
			case t.Total < minReliable:
				fmt.Printf(" %5.2f%%* (%-2d/%-3d)", float64(t.Correct)/float64(t.Total)*100, t.Correct, t.Total)
			default:
				fmt.Printf(" %5.2f%%  (%-2d/%-3d)", float64(t.Correct)/float64(t.Total)*100, t.Correct, t.Total)
			}
		}
		fmt.Println()
	}
	fmt.Printf("\n* = fewer than %d questions in that category; the percentage is dominated\n  by one or two answers and should not be compared across conversations.\n", minReliable)
}
