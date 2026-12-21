// Command eval-extraction-quality compares extractor predictions against a
// labeled extraction dataset (MEM-001): precision, recall, F1, hallucination
// (extra candidates not in gold), omission (gold candidates missed) and
// type accuracy (among matched candidates).
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"hippora/internal/extractionquality"
)

func main() {
	datasetPath := flag.String("dataset", "", "labeled extraction dataset JSONL (id, event, gold[])")
	predictionsPath := flag.String("predictions", "", "predictions JSONL (case_id, candidates[]) — one line per case")
	out := flag.String("out", "", "optional JSON report output path")
	flag.Parse()
	if *datasetPath == "" || *predictionsPath == "" {
		fmt.Fprintln(os.Stderr, "eval-extraction-quality: -dataset and -predictions are required")
		os.Exit(2)
	}
	m, err := run(*datasetPath, *predictionsPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "eval-extraction-quality:", err)
		os.Exit(1)
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if *out == "" {
		fmt.Println(string(b))
		return
	}
	if err := os.WriteFile(*out, append(b, '\n'), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "wrote", *out)
}

func run(datasetPath, predictionsPath string) (extractionquality.Metrics, error) {
	df, err := os.Open(datasetPath)
	if err != nil {
		return extractionquality.Metrics{}, err
	}
	ds, err := extractionquality.LoadDataset(df)
	_ = df.Close()
	if err != nil {
		return extractionquality.Metrics{}, err
	}
	pf, err := os.Open(predictionsPath)
	if err != nil {
		return extractionquality.Metrics{}, err
	}
	defer pf.Close()
	var preds []extractionquality.Prediction
	sc := bufio.NewScanner(pf)
	sc.Buffer(make([]byte, 0, 64*1024), 64*1024*1024)
	for sc.Scan() {
		if len(sc.Bytes()) == 0 {
			continue
		}
		var p extractionquality.Prediction
		if err := json.Unmarshal(sc.Bytes(), &p); err != nil {
			return extractionquality.Metrics{}, fmt.Errorf("decode prediction: %w", err)
		}
		preds = append(preds, p)
	}
	if err := sc.Err(); err != nil {
		return extractionquality.Metrics{}, err
	}
	return extractionquality.Evaluate(ds, preds)
}
