// Command eval-retrieval runs a read-only retrieval benchmark against an
// existing HipporaMem SQLite database.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/application"
	retrievaleval "hippora/internal/retrieval/evaluation"
)

func main() {
	manifestPath := flag.String("manifest", "", "retrieval benchmark manifest JSON")
	datasetPath := flag.String("dataset", "", "retrieval benchmark dataset JSONL")
	dbPath := flag.String("db", "", "existing HipporaMem SQLite database path")
	outPath := flag.String("out", "", "optional JSON report output path (default stdout)")
	flag.Parse()
	if *manifestPath == "" || *datasetPath == "" || *dbPath == "" {
		fmt.Fprintln(os.Stderr, "-manifest, -dataset, and -db are required")
		os.Exit(2)
	}
	if err := run(context.Background(), *manifestPath, *datasetPath, *dbPath, *outPath); err != nil {
		fmt.Fprintln(os.Stderr, "retrieval evaluation:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, manifestPath, datasetPath, dbPath, outPath string) error {
	manifestFile, err := os.Open(manifestPath)
	if err != nil { return fmt.Errorf("open manifest: %w", err) }
	defer manifestFile.Close()
	manifest, err := retrievaleval.LoadManifest(manifestFile)
	if err != nil { return err }

	datasetFile, err := os.Open(datasetPath)
	if err != nil { return fmt.Errorf("open dataset: %w", err) }
	defer datasetFile.Close()
	dataset, err := retrievaleval.LoadJSONL(datasetFile)
	if err != nil { return err }

	info, err := os.Stat(dbPath)
	if err != nil { return fmt.Errorf("stat existing database: %w", err) }
	if !info.Mode().IsRegular() { return fmt.Errorf("database path must be an existing regular file") }
	store, err := sqlitecore.OpenReadOnly(ctx, dbPath)
	if err != nil { return fmt.Errorf("open existing database: %w", err) }
	defer store.Close()

	service := application.NewRetrievalService(store)
	result, err := retrievaleval.Run(ctx, service, dataset, manifest.DatasetKind, manifest.Config, manifest.Cutoffs)
	if err != nil { return err }
	result.Report.RunnerVersion = manifest.Version
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil { return err }
	if outPath == "" {
		_, err = os.Stdout.Write(append(encoded, '\n'))
		return err
	}
	if _, err := os.Stat(outPath); err == nil { return fmt.Errorf("refusing to overwrite existing report %q", outPath) } else if !os.IsNotExist(err) { return err }
	file, err := os.OpenFile(outPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil { return fmt.Errorf("create report: %w", err) }
	if _, err := file.Write(append(encoded, '\n')); err != nil { _ = file.Close(); _ = os.Remove(outPath); return err }
	return file.Close()
}
