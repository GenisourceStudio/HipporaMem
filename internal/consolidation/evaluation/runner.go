package evaluation

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hippora/internal/benchmark"
)

type BenchmarkManifest struct {
	Version string `json:"version"`
	Runs []BenchmarkRun `json:"runs"`
}

type BenchmarkRun struct {
	ID string `json:"id"`
	DatasetKind DatasetKind `json:"dataset_kind,omitempty"`
	DatasetPath string `json:"dataset_path,omitempty"`
	PredictionsPath string `json:"predictions_path"`
	ModelProvider string `json:"model_provider,omitempty"`
	ModelVersion string `json:"model_version,omitempty"`
	PromptVersion string `json:"prompt_version,omitempty"`
	SchemaVersion string `json:"schema_version,omitempty"`
	CalibrationBins int `json:"calibration_bins,omitempty"`
}

type RegistryEntry struct {
	RunID string `json:"run_id"`
	DatasetKind DatasetKind `json:"dataset_kind"`
	RecordedAt time.Time `json:"recorded_at"`
	DatasetVersion string `json:"dataset_version"`
	DatasetFingerprint string `json:"dataset_fingerprint"`
	DatasetSHA256 string `json:"dataset_sha256"`
	PredictionsSHA256 string `json:"predictions_sha256"`
	ReportSHA256 string `json:"report_sha256"`
	ReportPath string `json:"report_path"`
	MarkdownPath string `json:"markdown_path"`
	Experiment Experiment `json:"experiment"`
	Overall Metrics `json:"overall"`
}

// RunBenchmarkManifest executes each manifest entry sequentially. Paths in the
// manifest are resolved relative to the manifest file; outputs are written
// beneath outDir. Registry records are append-only JSONL entries.
func RunBenchmarkManifest(manifestPath, outDir, registryPath string, sharedRegistryPaths ...string) ([]RegistryEntry, error) {
	if len(sharedRegistryPaths) > 1 { return nil, fmt.Errorf("at most one shared benchmark registry path may be supplied") }
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil { return nil, fmt.Errorf("read manifest: %w", err) }
	var manifest BenchmarkManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil { return nil, fmt.Errorf("decode manifest: %w", err) }
	if manifest.Version == "" { return nil, fmt.Errorf("manifest version is required") }
	if len(manifest.Runs) == 0 { return nil, fmt.Errorf("manifest must contain at least one run") }
	base := filepath.Dir(manifestPath)
	seen := map[string]bool{}
	for _, run := range manifest.Runs {
		if strings.TrimSpace(run.ID) == "" { return nil, fmt.Errorf("run ID is required") }
		if seen[run.ID] { return nil, fmt.Errorf("duplicate run ID %q", run.ID) }
		seen[run.ID] = true
		if strings.ContainsAny(run.ID, "/\\\\") || run.ID == "." || run.ID == ".." { return nil, fmt.Errorf("run ID %q must be a filename-safe identifier", run.ID) }
		if strings.TrimSpace(run.PredictionsPath) == "" { return nil, fmt.Errorf("run %q predictions_path is required", run.ID) }
		if run.DatasetPath == "" {
			if run.DatasetKind != "" && run.DatasetKind != DatasetKindSynthetic { return nil, fmt.Errorf("run %q uses the embedded synthetic dataset and cannot declare dataset_kind %q", run.ID, run.DatasetKind) }
		} else if !validDatasetKind(run.DatasetKind) {
			return nil, fmt.Errorf("run %q must declare dataset_kind as %q or %q when dataset_path is set", run.ID, DatasetKindSynthetic, DatasetKindHumanCurated)
		}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil { return nil, fmt.Errorf("create output directory: %w", err) }
	if err := os.MkdirAll(filepath.Dir(registryPath), 0o755); err != nil { return nil, fmt.Errorf("create registry directory: %w", err) }

	registry, err := os.OpenFile(registryPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil { return nil, fmt.Errorf("open registry: %w", err) }
	defer registry.Close()
	writer := bufio.NewWriter(registry)
	entries := make([]RegistryEntry, 0, len(manifest.Runs))
	for _, run := range manifest.Runs {
		var dataset Dataset
		var datasetBytes []byte
		if run.DatasetPath == "" {
			dataset, err = LoadBuiltinDataset()
			if err != nil { return nil, fmt.Errorf("run %q load builtin dataset: %w", run.ID, err) }
			datasetBytes, err = json.Marshal(dataset)
		} else {
			path := resolveManifestPath(base, run.DatasetPath)
			datasetBytes, err = os.ReadFile(path)
			if err == nil { dataset, err = LoadJSONL(strings.NewReader(string(datasetBytes))) }
		}
		if err != nil { return nil, fmt.Errorf("run %q load dataset: %w", run.ID, err) }

		predictionPath := resolveManifestPath(base, run.PredictionsPath)
		predictionBytes, readErr := os.ReadFile(predictionPath)
		if readErr != nil { return nil, fmt.Errorf("run %q read predictions: %w", run.ID, readErr) }
		predictions, parseErr := LoadPredictionsJSONL(strings.NewReader(string(predictionBytes)))
		if parseErr != nil { return nil, fmt.Errorf("run %q load predictions: %w", run.ID, parseErr) }

		bins := run.CalibrationBins
		if bins == 0 { bins = 10 }
		experiment := Experiment{DatasetVersion:dataset.Version,ModelProvider:run.ModelProvider,ModelVersion:run.ModelVersion,PromptVersion:run.PromptVersion,SchemaVersion:run.SchemaVersion}
		datasetKind := run.DatasetKind
		if datasetKind == "" { datasetKind = DatasetKindSynthetic }
		report, buildErr := BuildReportWithDatasetKind(dataset,predictions,experiment,bins,datasetKind)
		if buildErr != nil { return nil, fmt.Errorf("run %q evaluate: %w", run.ID, buildErr) }
		reportBytes, marshalErr := json.MarshalIndent(report,"","  ")
		if marshalErr != nil { return nil, fmt.Errorf("run %q encode report: %w", run.ID, marshalErr) }
		reportPath := filepath.Join(outDir,run.ID+".json")
		markdownPath := filepath.Join(outDir,run.ID+".md")
		if err := writeFileAtomic(reportPath,reportBytes,0o644); err != nil { return nil, fmt.Errorf("run %q write report: %w",run.ID,err) }
		var markdown strings.Builder
		if err := RenderMarkdown(&markdown,report); err != nil { return nil, fmt.Errorf("run %q render markdown: %w",run.ID,err) }
		if err := writeFileAtomic(markdownPath,[]byte(markdown.String()),0o644); err != nil { return nil, fmt.Errorf("run %q write markdown: %w",run.ID,err) }

		entry := RegistryEntry{
			RunID:run.ID,DatasetKind:datasetKind,RecordedAt:time.Now().UTC(),DatasetVersion:dataset.Version,
			DatasetFingerprint:report.DatasetFingerprint,DatasetSHA256:hashBytes(datasetBytes),
			PredictionsSHA256:hashBytes(predictionBytes),ReportSHA256:hashBytes(reportBytes),
			ReportPath:reportPath,MarkdownPath:markdownPath,Experiment:experiment,Overall:report.Overall,
		}
		if len(sharedRegistryPaths) == 1 && strings.TrimSpace(sharedRegistryPaths[0]) != "" {
			shared := benchmark.RunRecord{SchemaVersion:benchmark.RegistrySchemaVersion, RunID:run.ID, Domain:"consolidation", DatasetKind:datasetKind, DatasetVersion:dataset.Version, DatasetFingerprint:report.DatasetFingerprint, RunnerVersion:manifest.Version, RecordedAt:entry.RecordedAt, ReportPath:reportPath, ReportSHA256:benchmark.SHA256(reportBytes)}
			if err := benchmark.AppendRunRecord(sharedRegistryPaths[0], shared); err != nil { return nil, fmt.Errorf("run %q append shared benchmark registry: %w", run.ID, err) }
		}
		line, marshalErr := json.Marshal(entry)
		if marshalErr != nil { return nil, fmt.Errorf("run %q encode registry entry: %w",run.ID,marshalErr) }
		if _, err := writer.Write(append(line,'\n')); err != nil { return nil, fmt.Errorf("run %q append registry: %w",run.ID,err) }
		entries = append(entries,entry)
	}
	if err := writer.Flush(); err != nil { return nil, fmt.Errorf("flush registry: %w",err) }
	if err := registry.Sync(); err != nil { return nil, fmt.Errorf("sync registry: %w",err) }
	return entries,nil
}

func resolveManifestPath(base, path string) string {
	if filepath.IsAbs(path) { return path }
	return filepath.Join(base,path)
}

func hashBytes(data []byte) string {
	sum:=sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	if err:=os.MkdirAll(filepath.Dir(path),0o755);err!=nil{return err}
	f,err:=os.CreateTemp(filepath.Dir(path),".benchmark-*")
	if err!=nil{return err}
	tmp:=f.Name()
	defer os.Remove(tmp)
	if _,err=f.Write(data);err!=nil{_ = f.Close();return err}
	if err=f.Sync();err!=nil{_ = f.Close();return err}
	if err=f.Chmod(mode);err!=nil{_ = f.Close();return err}
	if err=f.Close();err!=nil{return err}
	return os.Rename(tmp,path)
}
