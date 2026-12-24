package benchmark

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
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

const ReproductionRestoreManifestSchemaVersion = "reproduction-restore-manifest-v1"

type ReproductionRestoreManifestRecord struct {
	ReproductionID string `json:"reproduction_id"`
	OriginalDecisionID string `json:"original_decision_id"`
	Status ReproductionStatus `json:"status"`
	ReasonCode string `json:"reason_code"`
	RecordedAt string `json:"recorded_at"`
	File string `json:"file"`
	SHA256 string `json:"sha256"`
}

type ReproductionRestoreManifest struct {
	SchemaVersion string `json:"schema_version"`
	CreatedAt time.Time `json:"created_at"`
	SourceArchiveManifestSHA256 string `json:"source_archive_manifest_sha256"`
	Records []ReproductionRestoreManifestRecord `json:"records"`
}

type ReproductionArchiveRestoreResult struct {
	Total int `json:"total"`
	Restored int `json:"restored"`
	OutputDirectory string `json:"output_directory"`
	RestoreManifestPath string `json:"restore_manifest_path"`
	RestoredFiles []string `json:"restored_files"`
}

type ReproductionRestoreVerification struct {
	Total int `json:"total"`
	Verified int `json:"verified"`
	Failed int `json:"failed"`
	Failures []string `json:"failures"`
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
		if err := decodeStrictArchiveJSON(data, &snapshot); err != nil {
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
	archiveManifestBytes, err := os.ReadFile(filepath.Join(archiveDir, "manifest.jsonl"))
	if err != nil { return ReproductionArchiveRestoreResult{}, err }
	restoreManifest := ReproductionRestoreManifest{
		SchemaVersion: ReproductionRestoreManifestSchemaVersion,
		CreatedAt: time.Now().UTC(),
		SourceArchiveManifestSHA256: SHA256(archiveManifestBytes),
		Records: make([]ReproductionRestoreManifestRecord, 0, len(chosen)),
	}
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
		restoreManifest.Records = append(restoreManifest.Records, ReproductionRestoreManifestRecord{
			ReproductionID: record.ReproductionID,
			OriginalDecisionID: record.OriginalDecisionID,
			Status: record.Status,
			ReasonCode: record.ReasonCode,
			RecordedAt: record.RecordedAt,
			File: name,
			SHA256: SHA256(data),
		})
	}
	manifestBytes, err := json.MarshalIndent(restoreManifest, "", "  ")
	if err != nil { return ReproductionArchiveRestoreResult{}, err }
	manifestBytes = append(manifestBytes, '\n')
	if err := os.WriteFile(filepath.Join(stage, "restore-manifest.json"), manifestBytes, 0o600); err != nil {
		return ReproductionArchiveRestoreResult{}, err
	}
	if err := os.Rename(stage, outputDir); err != nil {
		return ReproductionArchiveRestoreResult{}, fmt.Errorf("publish restored directory: %w", err)
	}
	return ReproductionArchiveRestoreResult{
		Total: len(chosen),
		Restored: len(chosen),
		OutputDirectory: outputDir,
		RestoreManifestPath: filepath.Join(outputDir, "restore-manifest.json"),
		RestoredFiles: files,
	}, nil
}


// VerifyReproductionRestore validates the restore manifest and every restored
// report without consulting the source archive.
func VerifyReproductionRestore(outputDir string) (ReproductionRestoreVerification, error) {
	if strings.TrimSpace(outputDir) == "" {
		return ReproductionRestoreVerification{}, fmt.Errorf("restore output directory is required")
	}
	rootInfo, err := os.Lstat(outputDir)
	if err != nil {
		return ReproductionRestoreVerification{}, err
	}
	if !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return ReproductionRestoreVerification{}, fmt.Errorf("restore output path must be a real directory")
	}
	manifestPath := filepath.Join(outputDir, "restore-manifest.json")
	manifestInfo, err := os.Lstat(manifestPath)
	if err != nil { return ReproductionRestoreVerification{}, err }
	if !manifestInfo.Mode().IsRegular() { return ReproductionRestoreVerification{}, fmt.Errorf("restore manifest must be a regular file") }
	data, err := os.ReadFile(manifestPath)
	if err != nil { return ReproductionRestoreVerification{}, err }
	var manifest ReproductionRestoreManifest
	if err := decodeStrictArchiveJSON(data, &manifest); err != nil { return ReproductionRestoreVerification{}, fmt.Errorf("decode restore manifest: %w", err) }
	if manifest.SchemaVersion != ReproductionRestoreManifestSchemaVersion ||
		!validReproductionArchiveID(manifest.SourceArchiveManifestSHA256) ||
		manifest.CreatedAt.IsZero() || len(manifest.Records) == 0 {
		return ReproductionRestoreVerification{}, fmt.Errorf("invalid restore manifest")
	}
	entries, err := os.ReadDir(outputDir)
	if err != nil { return ReproductionRestoreVerification{}, err }
	allowed := map[string]bool{"restore-manifest.json": true}
	for _, record := range manifest.Records {
		if record.File != "" { allowed[record.File] = true }
	}
	result := ReproductionRestoreVerification{Total: len(manifest.Records), Failures: make([]string, 0)}
	invalidEntries := make(map[string]bool)
	for _, entry := range entries {
		if !allowed[entry.Name()] {
			result.Failed++
			result.Failures = append(result.Failures, fmt.Sprintf("unexpected restore directory entry: %s", entry.Name()))
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			invalidEntries[entry.Name()] = true
			result.Failed++
			result.Failures = append(result.Failures, fmt.Sprintf("restore entry is not a regular file: %s", entry.Name()))
		}
	}
	seen := make(map[string]bool, len(manifest.Records))
	for _, record := range manifest.Records {
		if !validReproductionArchiveID(record.ReproductionID) || strings.TrimSpace(record.OriginalDecisionID) == "" || strings.TrimSpace(record.ReasonCode) == "" || record.File != record.ReproductionID+".json" || seen[record.ReproductionID] || !validReproductionArchiveID(record.SHA256) || record.RecordedAt == "" {
			result.Failed++
			result.Failures = append(result.Failures, "invalid or duplicate restore manifest record")
			continue
		}
		seen[record.ReproductionID] = true
		recordedAt, err := time.Parse(time.RFC3339Nano, record.RecordedAt)
		if err != nil {
			result.Failed++
			result.Failures = append(result.Failures, fmt.Sprintf("%s: invalid recorded_at", record.ReproductionID))
			continue
		}
		switch record.Status {
		case ReproductionIdentical, ReproductionDifferent, ReproductionNotReproducible:
		default:
			result.Failed++
			result.Failures = append(result.Failures, fmt.Sprintf("%s: invalid status", record.ReproductionID))
			continue
		}
		// A non-regular directory entry has already been counted above.
		// Do not count the same symlink/device violation again while checking
		// the manifest record that references it.
		if invalidEntries[record.File] {
			continue
		}
		filePath := filepath.Join(outputDir, record.File)
		fileInfo, statErr := os.Lstat(filePath)
		if statErr != nil || !fileInfo.Mode().IsRegular() {
			result.Failed++
			result.Failures = append(result.Failures, fmt.Sprintf("%s: restored report is missing or not a regular file", record.ReproductionID))
			continue
		}
		fileData, err := os.ReadFile(filePath)
		if err != nil {
			result.Failed++
			result.Failures = append(result.Failures, fmt.Sprintf("%s: %v", record.ReproductionID, err))
			continue
		}
		digest := SHA256(fileData)
		if digest != record.SHA256 {
			result.Failed++
			result.Failures = append(result.Failures, fmt.Sprintf("%s: SHA-256 mismatch", record.ReproductionID))
			continue
		}
		var report ReproductionReport
		if err := decodeStrictArchiveJSON(fileData, &report); err != nil || report.SchemaVersion != ReproductionReportSchemaVersion ||
			report.OriginalDecisionID != record.OriginalDecisionID || report.Status != record.Status || report.ReasonCode != record.ReasonCode {
			result.Failed++
			result.Failures = append(result.Failures, fmt.Sprintf("%s: report identity mismatch", record.ReproductionID))
			continue
		}
		expectedID := SHA256([]byte(digest + "\n" + recordedAt.UTC().Format(time.RFC3339Nano)))
		if expectedID != record.ReproductionID {
			result.Failed++
			result.Failures = append(result.Failures, fmt.Sprintf("%s: reproduction ID mismatch", record.ReproductionID))
			continue
		}
		result.Verified++
	}
	return result, nil
}
