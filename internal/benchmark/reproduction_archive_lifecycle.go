package benchmark

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type ReproductionArchiveSnapshotInfo struct {
	ArchiveID string `json:"archive_id"`
	CreatedAt string `json:"created_at"`
	SourceRegistryPath string `json:"source_registry_path"`
	SourceRegistrySHA256 string `json:"source_registry_sha256"`
	IncludedReproductions int `json:"included_reproductions"`
}

type ReproductionArchiveInspection struct {
	Total int `json:"total"`
	Verified int `json:"verified"`
	Failed int `json:"failed"`
	Snapshots []ReproductionArchiveSnapshotInfo `json:"snapshots"`
}

type ReproductionArchiveRestoreResult struct {
	Total int `json:"total"`
	Restored int `json:"restored"`
	OutputDirectory string `json:"output_directory"`
	RestoredFiles []string `json:"restored_files"`
}

// InspectReproductionArchive reports manifest and snapshot provenance without
// modifying the archive. It includes the result of a full integrity check.
func InspectReproductionArchive(archiveDir string) (ReproductionArchiveInspection, error) {
	verification, err := VerifyReproductionArchive(archiveDir)
	if err != nil {
		return ReproductionArchiveInspection{}, err
	}
	records, err := loadReproductionArchive(filepath.Join(archiveDir, "manifest.jsonl"))
	if err != nil {
		return ReproductionArchiveInspection{}, err
	}
	result := ReproductionArchiveInspection{
		Total: verification.Total,
		Verified: verification.Verified,
		Failed: verification.Failed,
		Snapshots: make([]ReproductionArchiveSnapshotInfo, 0),
	}
	entries, err := os.ReadDir(filepath.Join(archiveDir, "snapshots"))
	if err != nil {
		return ReproductionArchiveInspection{}, err
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(archiveDir, "snapshots", entry.Name()))
		if err != nil {
			return ReproductionArchiveInspection{}, err
		}
		var snapshot ReproductionArchiveSnapshot
		if err := json.Unmarshal(data, &snapshot); err != nil {
			return ReproductionArchiveInspection{}, fmt.Errorf("decode archive snapshot %s: %w", entry.Name(), err)
		}
		result.Snapshots = append(result.Snapshots, ReproductionArchiveSnapshotInfo{
			ArchiveID: snapshot.ArchiveID,
			CreatedAt: snapshot.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"),
			SourceRegistryPath: snapshot.SourceRegistryPath,
			SourceRegistrySHA256: snapshot.SourceRegistrySHA256,
			IncludedReproductions: len(snapshot.IncludedReproductionIDs),
		})
	}
	sort.Slice(result.Snapshots, func(i, j int) bool {
		return result.Snapshots[i].ArchiveID < result.Snapshots[j].ArchiveID
	})
	_ = records // count and integrity summary are supplied by verification.
	return result, nil
}

// RestoreReproductionArchive restores verified report files into a new
// directory. The destination must not exist; the completed staging directory
// is renamed into place only after every selected report has been written.
func RestoreReproductionArchive(archiveDir, outputDir string, reproductionIDs []string) (ReproductionArchiveRestoreResult, error) {
	if strings.TrimSpace(outputDir) == "" {
		return ReproductionArchiveRestoreResult{}, fmt.Errorf("restore output directory is required")
	}
	verification, err := VerifyReproductionArchive(archiveDir)
	if err != nil {
		return ReproductionArchiveRestoreResult{}, err
	}
	if verification.Failed != 0 {
		return ReproductionArchiveRestoreResult{}, fmt.Errorf("archive contains %d failed report(s); refusing restore", verification.Failed)
	}
	records, err := loadReproductionArchive(filepath.Join(archiveDir, "manifest.jsonl"))
	if err != nil {
		return ReproductionArchiveRestoreResult{}, err
	}
	selected := make(map[string]bool, len(reproductionIDs))
	for _, id := range reproductionIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			return ReproductionArchiveRestoreResult{}, fmt.Errorf("reproduction IDs must not contain empty values")
		}
		if selected[id] {
			return ReproductionArchiveRestoreResult{}, fmt.Errorf("duplicate reproduction ID %q", id)
		}
		selected[id] = true
	}
	byID := make(map[string]ReproductionArchiveRecord, len(records))
	for _, record := range records {
		byID[record.ReproductionID] = record
	}
	chosen := make([]ReproductionArchiveRecord, 0, len(records))
	if len(selected) == 0 {
		chosen = append(chosen, records...)
	} else {
		for id := range selected {
			record, ok := byID[id]
			if !ok {
				return ReproductionArchiveRestoreResult{}, fmt.Errorf("reproduction %q not found in archive", id)
			}
			chosen = append(chosen, record)
		}
		sort.Slice(chosen, func(i, j int) bool {
			return chosen[i].ReproductionID < chosen[j].ReproductionID
		})
	}
	if len(chosen) == 0 {
		return ReproductionArchiveRestoreResult{}, fmt.Errorf("archive contains no reports to restore")
	}
	outputDir = filepath.Clean(outputDir)
	if _, err := os.Lstat(outputDir); err == nil {
		return ReproductionArchiveRestoreResult{}, fmt.Errorf("restore output directory already exists: %s", outputDir)
	} else if !os.IsNotExist(err) {
		return ReproductionArchiveRestoreResult{}, err
	}
	parent := filepath.Dir(outputDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return ReproductionArchiveRestoreResult{}, err
	}
	stage, err := os.MkdirTemp(parent, ".reproduction-restore-*")
	if err != nil {
		return ReproductionArchiveRestoreResult{}, err
	}
	defer os.RemoveAll(stage)
	files := make([]string, 0, len(chosen))
	for _, record := range chosen {
		source := filepath.Join(archiveDir, record.ReportFile)
		data, err := os.ReadFile(source)
		if err != nil {
			return ReproductionArchiveRestoreResult{}, fmt.Errorf("read archived report %s: %w", record.ReproductionID, err)
		}
		if SHA256(data) != record.ReportSHA256 {
			return ReproductionArchiveRestoreResult{}, fmt.Errorf("archived report hash mismatch for %s", record.ReproductionID)
		}
		name := record.ReproductionID + ".json"
		target := filepath.Join(stage, name)
		if err := os.WriteFile(target, data, 0o600); err != nil {
			return ReproductionArchiveRestoreResult{}, err
		}
		files = append(files, name)
	}
	if err := os.Rename(stage, outputDir); err != nil {
		return ReproductionArchiveRestoreResult{}, fmt.Errorf("publish restored directory: %w", err)
	}
	return ReproductionArchiveRestoreResult{
		Total: len(chosen),
		Restored: len(chosen),
		OutputDirectory: outputDir,
		RestoredFiles: files,
	}, nil
}
