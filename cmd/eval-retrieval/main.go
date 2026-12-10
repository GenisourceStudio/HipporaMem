// Command eval-retrieval runs a read-only retrieval benchmark against an
// existing HipporaMem SQLite database.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"hippora/internal/benchmark"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/application"
	retrievaleval "hippora/internal/retrieval/evaluation"
)

func main() {
	manifestPath := flag.String("manifest", "", "retrieval benchmark manifest JSON")
	datasetPath := flag.String("dataset", "", "retrieval benchmark dataset JSONL")
	dbPath := flag.String("db", "", "existing HipporaMem SQLite database path")
	outPath := flag.String("out", "", "optional JSON report output path (default stdout)")
	runID := flag.String("run-id", "", "optional unique experiment run ID (requires -registry and -out)")
	registryPath := flag.String("registry", "", "optional shared benchmark registry JSONL path")
	flag.Parse()
	if *manifestPath == "" || *datasetPath == "" || *dbPath == "" {
		fmt.Fprintln(os.Stderr, "-manifest, -dataset, and -db are required")
		os.Exit(2)
	}
	if (*runID == "") != (*registryPath == "") || (*registryPath != "" && *outPath == "") {
		fmt.Fprintln(os.Stderr, "-run-id and -registry must be supplied together, and registry requires -out")
		os.Exit(2)
	}
	if err := run(context.Background(), *manifestPath, *datasetPath, *dbPath, *outPath, *runID, *registryPath); err != nil {
		fmt.Fprintln(os.Stderr, "retrieval evaluation:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, manifestPath, datasetPath, dbPath, outPath, runID, registryPath string) error {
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
	if err:=file.Close();err!=nil{return err}
	if registryPath!="" {
		if runID=="" { _ = os.Remove(outPath); return fmt.Errorf("run ID is required when registering an experiment") }
		entry:=benchmark.RunRecord{
			SchemaVersion:benchmark.RegistrySchemaVersion,
			RunID:runID,
			Domain:"retrieval",
			DatasetKind:manifest.DatasetKind,
			DatasetVersion:result.Report.DatasetVersion,
			DatasetFingerprint:result.Report.DatasetFingerprint,
			RunnerVersion:manifest.Version,
			RecordedAt:time.Now().UTC(),
			ReportPath:outPath,
			ReportSHA256:benchmark.SHA256(append(encoded,'\n')),
		}
		if err:=benchmark.AppendRunRecord(registryPath,entry);err!=nil{return fmt.Errorf("register benchmark run: %w",err)}
	}
	return nil
}
