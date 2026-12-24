package benchmark

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestArchiveReproductionHistoryAndVerify(t *testing.T) {
	dir:=t.TempDir()
	reportPath:=filepath.Join(dir,"source-report.json")
	historyPath:=filepath.Join(dir,"history.jsonl")
	report:=NewReproductionReport("decision-archive",nil,nil,os.ErrNotExist)
	if err:=WriteReproductionReport(reportPath,report);err!=nil{t.Fatal(err)}
	record,err:=NewReproductionHistoryRecord(reportPath,report,time.Date(2026,12,11,1,2,3,0,time.UTC));if err!=nil{t.Fatal(err)}
	if err:=AppendReproductionHistory(historyPath,record);err!=nil{t.Fatal(err)}
	archiveDir:=filepath.Join(dir,"archive")
	first,err:=ArchiveReproductionHistory(historyPath,archiveDir);if err!=nil{t.Fatal(err)}
	if first.Total!=1||first.Archived!=1||first.AlreadyArchived!=0{t.Fatalf("unexpected first archive result: %+v",first)}
	second,err:=ArchiveReproductionHistory(historyPath,archiveDir);if err!=nil{t.Fatal(err)}
	if second.Total!=1||second.Archived!=0||second.AlreadyArchived!=1{t.Fatalf("archive should be idempotent: %+v",second)}
	verified,err:=VerifyReproductionArchive(archiveDir);if err!=nil{t.Fatal(err)}
	if verified.Total!=1||verified.Verified!=1||verified.Failed!=0{t.Fatalf("unexpected archive verification: %+v",verified)}
	snapshotPath:=filepath.Join(archiveDir,"snapshots",first.SnapshotID+".json")
	snapshotBytes,err:=os.ReadFile(snapshotPath);if err!=nil{t.Fatal(err)}
	var snapshot ReproductionArchiveSnapshot
	if err:=json.Unmarshal(snapshotBytes,&snapshot);err!=nil{t.Fatal(err)}
	registryBytes,err:=os.ReadFile(historyPath);if err!=nil{t.Fatal(err)}
	if snapshot.SchemaVersion!=ReproductionArchiveSnapshotSchemaVersion||snapshot.SourceRegistrySHA256!=SHA256(registryBytes)||len(snapshot.IncludedReproductionIDs)!=1||snapshot.IncludedReproductionIDs[0]!=record.ReproductionID{t.Fatalf("unexpected archive snapshot: %+v",snapshot)}
	if _,err:=os.Stat(reportPath);err!=nil{t.Fatalf("source report must remain in place: %v",err)}
}

func TestVerifyReproductionArchiveDetectsTampering(t *testing.T) {
	dir:=t.TempDir()
	reportPath:=filepath.Join(dir,"source-report.json")
	historyPath:=filepath.Join(dir,"history.jsonl")
	report:=NewReproductionReport("decision-tamper",nil,nil,os.ErrNotExist)
	if err:=WriteReproductionReport(reportPath,report);err!=nil{t.Fatal(err)}
	record,err:=NewReproductionHistoryRecord(reportPath,report,time.Now().UTC());if err!=nil{t.Fatal(err)}
	if err:=AppendReproductionHistory(historyPath,record);err!=nil{t.Fatal(err)}
	archiveDir:=filepath.Join(dir,"archive")
	if _,err:=ArchiveReproductionHistory(historyPath,archiveDir);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(archiveDir,record.ReproductionID+".json"),[]byte("{}"),0600);err!=nil{t.Fatal(err)}
	result,err:=VerifyReproductionArchive(archiveDir);if err!=nil{t.Fatal(err)}
	if result.Total!=1||result.Verified!=0||result.Failed!=1{t.Fatalf("expected archive tampering failure: %+v",result)}
}

func TestArchiveReproductionHistoryRejectsInvalidSourceEvidence(t *testing.T) {
	dir:=t.TempDir()
	reportPath:=filepath.Join(dir,"report.json")
	historyPath:=filepath.Join(dir,"history.jsonl")
	report:=NewReproductionReport("decision-invalid",nil,nil,os.ErrNotExist)
	if err:=WriteReproductionReport(reportPath,report);err!=nil{t.Fatal(err)}
	record,err:=NewReproductionHistoryRecord(reportPath,report,time.Now().UTC());if err!=nil{t.Fatal(err)}
	if err:=AppendReproductionHistory(historyPath,record);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(reportPath,[]byte("{}"),0600);err!=nil{t.Fatal(err)}
	if _,err:=ArchiveReproductionHistory(historyPath,filepath.Join(dir,"archive"));err==nil{t.Fatal("expected invalid source evidence to block archive")}
}


func TestReproductionArchiveRestoreAndPortability(t *testing.T) {
	dir := t.TempDir()
	reportPath := filepath.Join(dir, "source-report.json")
	historyPath := filepath.Join(dir, "history.jsonl")
	report := NewReproductionReport("decision-restore", nil, nil, os.ErrNotExist)
	if err := WriteReproductionReport(reportPath, report); err != nil { t.Fatal(err) }
	record, err := NewReproductionHistoryRecord(reportPath, report, time.Date(2026, 12, 11, 1, 2, 3, 0, time.UTC))
	if err != nil { t.Fatal(err) }
	if err := AppendReproductionHistory(historyPath, record); err != nil { t.Fatal(err) }
	archiveDir := filepath.Join(dir, "archive-original")
	if _, err := ArchiveReproductionHistory(historyPath, archiveDir); err != nil { t.Fatal(err) }

	movedArchive := filepath.Join(dir, "moved", "archive")
	if err := os.MkdirAll(filepath.Dir(movedArchive), 0o755); err != nil { t.Fatal(err) }
	if err := os.Rename(archiveDir, movedArchive); err != nil { t.Fatal(err) }
	inspection, err := InspectReproductionArchive(movedArchive)
	if err != nil { t.Fatal(err) }
	if inspection.Total != 1 || inspection.Verified != 1 || inspection.Failed != 0 || len(inspection.Snapshots) != 1 {
		t.Fatalf("unexpected portable archive inspection: %+v", inspection)
	}

	selectedDir := filepath.Join(dir, "restored-selected")
	selected, err := RestoreReproductionArchive(movedArchive, selectedDir, []string{record.ReproductionID})
	if err != nil { t.Fatal(err) }
	if selected.Restored != 1 || len(selected.RestoredFiles) != 1 { t.Fatalf("unexpected selected restore: %+v", selected) }
	if _, err := os.Stat(filepath.Join(selectedDir, record.ReproductionID+".json")); err != nil { t.Fatal(err) }

	if _, err := RestoreReproductionArchive(movedArchive, selectedDir, nil); err == nil {
		t.Fatal("restore must not overwrite an existing destination directory")
	}
	allDir := filepath.Join(dir, "restored-all")
	all, err := RestoreReproductionArchive(movedArchive, allDir, nil)
	if err != nil { t.Fatal(err) }
	if all.Restored != 1 { t.Fatalf("unexpected full restore: %+v", all) }
	verifiedRestore, err := VerifyReproductionRestore(allDir)
	if err != nil { t.Fatal(err) }
	if verifiedRestore.Total != 1 || verifiedRestore.Verified != 1 || verifiedRestore.Failed != 0 {
		t.Fatalf("unexpected restore verification: %+v", verifiedRestore)
	}
	if _, err := os.Stat(filepath.Join(allDir, "restore-manifest.json")); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(allDir, record.ReproductionID+".json"), []byte("{}"), 0o600); err != nil { t.Fatal(err) }
	tamperedRestore, err := VerifyReproductionRestore(allDir)
	if err != nil { t.Fatal(err) }
	if tamperedRestore.Failed != 1 || tamperedRestore.Verified != 0 { t.Fatalf("expected tampered restored report to fail: %+v", tamperedRestore) }
}

func TestRestoreReproductionArchiveRejectsUnknownAndDuplicateIDs(t *testing.T) {
	dir := t.TempDir()
	reportPath := filepath.Join(dir, "report.json")
	historyPath := filepath.Join(dir, "history.jsonl")
	report := NewReproductionReport("decision-restore-validation", nil, nil, os.ErrNotExist)
	if err := WriteReproductionReport(reportPath, report); err != nil { t.Fatal(err) }
	record, err := NewReproductionHistoryRecord(reportPath, report, time.Now().UTC())
	if err != nil { t.Fatal(err) }
	if err := AppendReproductionHistory(historyPath, record); err != nil { t.Fatal(err) }
	archiveDir := filepath.Join(dir, "archive")
	if _, err := ArchiveReproductionHistory(historyPath, archiveDir); err != nil { t.Fatal(err) }
	if _, err := RestoreReproductionArchive(archiveDir, filepath.Join(dir, "unknown"), []string{strings.Repeat("0", 64)}); err == nil {
		t.Fatal("expected unknown reproduction ID to fail")
	}
	if _, err := RestoreReproductionArchive(archiveDir, filepath.Join(dir, "duplicate"), []string{record.ReproductionID, record.ReproductionID}); err == nil {
		t.Fatal("expected duplicate reproduction ID to fail")
	}
}


func TestVerifyReproductionRestoreRejectsManifestIdentityTampering(t *testing.T) {
	dir := t.TempDir()
	reportPath := filepath.Join(dir, "report.json")
	historyPath := filepath.Join(dir, "history.jsonl")
	report := NewReproductionReport("decision-restore-identity", nil, nil, os.ErrNotExist)
	if err := WriteReproductionReport(reportPath, report); err != nil { t.Fatal(err) }
	recordedAt := time.Date(2026, 12, 11, 1, 2, 3, 0, time.UTC)
	record, err := NewReproductionHistoryRecord(reportPath, report, recordedAt)
	if err != nil { t.Fatal(err) }
	if err := AppendReproductionHistory(historyPath, record); err != nil { t.Fatal(err) }
	archiveDir := filepath.Join(dir, "archive")
	if _, err := ArchiveReproductionHistory(historyPath, archiveDir); err != nil { t.Fatal(err) }
	restoreDir := filepath.Join(dir, "restored")
	if _, err := RestoreReproductionArchive(archiveDir, restoreDir, nil); err != nil { t.Fatal(err) }

	manifestPath := filepath.Join(restoreDir, "restore-manifest.json")
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil { t.Fatal(err) }
	var manifest ReproductionRestoreManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil { t.Fatal(err) }
	manifest.Records[0].Status = ReproductionDifferent
	changed, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(manifestPath, changed, 0o600); err != nil { t.Fatal(err) }

	verification, err := VerifyReproductionRestore(restoreDir)
	if err != nil { t.Fatal(err) }
	if verification.Failed != 1 || verification.Verified != 0 {
		t.Fatalf("expected altered provenance metadata to fail verification: %+v", verification)
	}
}


func TestVerifyReproductionRestoreRejectsUnexpectedFilesAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	reportPath := filepath.Join(dir, "report.json")
	historyPath := filepath.Join(dir, "history.jsonl")
	report := NewReproductionReport("decision-restore-directory", nil, nil, os.ErrNotExist)
	if err := WriteReproductionReport(reportPath, report); err != nil { t.Fatal(err) }
	record, err := NewReproductionHistoryRecord(reportPath, report, time.Date(2026, 12, 11, 1, 2, 3, 0, time.UTC))
	if err != nil { t.Fatal(err) }
	if err := AppendReproductionHistory(historyPath, record); err != nil { t.Fatal(err) }
	archiveDir := filepath.Join(dir, "archive")
	if _, err := ArchiveReproductionHistory(historyPath, archiveDir); err != nil { t.Fatal(err) }
	restoreDir := filepath.Join(dir, "restored")
	if _, err := RestoreReproductionArchive(archiveDir, restoreDir, nil); err != nil { t.Fatal(err) }

	if err := os.WriteFile(filepath.Join(restoreDir, "untracked.json"), []byte("{}"), 0o600); err != nil { t.Fatal(err) }
	unexpected, err := VerifyReproductionRestore(restoreDir)
	if err != nil { t.Fatal(err) }
	if unexpected.Failed != 1 { t.Fatalf("expected untracked file to fail verification: %+v", unexpected) }
	if err := os.Remove(filepath.Join(restoreDir, "untracked.json")); err != nil { t.Fatal(err) }

	restoredReport := filepath.Join(restoreDir, record.ReproductionID+".json")
	if err := os.Remove(restoredReport); err != nil { t.Fatal(err) }
	external := filepath.Join(dir, "external-report.json")
	if err := os.WriteFile(external, []byte("{}"), 0o600); err != nil { t.Fatal(err) }
	if err := os.Symlink(external, restoredReport); err != nil { t.Skipf("symlinks unavailable: %v", err) }
	symlinkResult, err := VerifyReproductionRestore(restoreDir)
	if err != nil { t.Fatal(err) }
	if symlinkResult.Failed != 1 { t.Fatalf("expected symlink report to fail verification: %+v", symlinkResult) }
}


func TestVerifyReproductionArchiveRejectsUnexpectedEntriesAndSymlinks(t *testing.T) {
	newArchive := func(t *testing.T) (string, string) {
		t.Helper()
		dir := t.TempDir()
		reportPath := filepath.Join(dir, "report.json")
		historyPath := filepath.Join(dir, "history.jsonl")
		report := NewReproductionReport("decision-archive-directory", nil, nil, os.ErrNotExist)
		if err := WriteReproductionReport(reportPath, report); err != nil { t.Fatal(err) }
		record, err := NewReproductionHistoryRecord(reportPath, report, time.Date(2026, 12, 11, 1, 2, 3, 0, time.UTC))
		if err != nil { t.Fatal(err) }
		if err := AppendReproductionHistory(historyPath, record); err != nil { t.Fatal(err) }
		archiveDir := filepath.Join(dir, "archive")
		if _, err := ArchiveReproductionHistory(historyPath, archiveDir); err != nil { t.Fatal(err) }
		return archiveDir, dir
	}
	t.Run("untracked root file", func(t *testing.T) {
		archiveDir, _ := newArchive(t)
		if err := os.WriteFile(filepath.Join(archiveDir, "untracked.txt"), []byte("extra"), 0o600); err != nil { t.Fatal(err) }
		if _, err := VerifyReproductionArchive(archiveDir); err == nil { t.Fatal("expected untracked root entry to fail") }
	})
	t.Run("symlinked report", func(t *testing.T) {
		archiveDir, dir := newArchive(t)
		entries, err := os.ReadDir(archiveDir)
		if err != nil { t.Fatal(err) }
		var reportName string
		for _, entry := range entries { if strings.HasSuffix(entry.Name(), ".json") { reportName = entry.Name(); break } }
		if reportName == "" { t.Fatal("archive report not found") }
		reportPath := filepath.Join(archiveDir, reportName)
		if err := os.Remove(reportPath); err != nil { t.Fatal(err) }
		external := filepath.Join(dir, "external.json")
		if err := os.WriteFile(external, []byte("{}"), 0o600); err != nil { t.Fatal(err) }
		if err := os.Symlink(external, reportPath); err != nil { t.Skipf("symlinks unavailable: %v", err) }
		if _, err := VerifyReproductionArchive(archiveDir); err == nil { t.Fatal("expected symlinked report to fail") }
	})
	t.Run("unexpected snapshot entry", func(t *testing.T) {
		archiveDir, _ := newArchive(t)
		if err := os.WriteFile(filepath.Join(archiveDir, "snapshots", "extra.txt"), []byte("extra"), 0o600); err != nil { t.Fatal(err) }
		if _, err := VerifyReproductionArchive(archiveDir); err == nil { t.Fatal("expected unexpected snapshot entry to fail") }
	})
}


func TestVerifyReproductionArchiveRequiresExactManifestReportSet(t *testing.T) {
	dir := t.TempDir()
	reportPath := filepath.Join(dir, "report.json")
	historyPath := filepath.Join(dir, "history.jsonl")
	report := NewReproductionReport("decision-archive-exact-set", nil, nil, os.ErrNotExist)
	if err := WriteReproductionReport(reportPath, report); err != nil { t.Fatal(err) }
	record, err := NewReproductionHistoryRecord(reportPath, report, time.Date(2026, 12, 11, 1, 2, 3, 0, time.UTC))
	if err != nil { t.Fatal(err) }
	if err := AppendReproductionHistory(historyPath, record); err != nil { t.Fatal(err) }
	archiveDir := filepath.Join(dir, "archive")
	if _, err := ArchiveReproductionHistory(historyPath, archiveDir); err != nil { t.Fatal(err) }

	t.Run("unregistered valid-looking report", func(t *testing.T) {
		unregisteredID := strings.Repeat("a", 64)
		if unregisteredID == record.ReproductionID { t.Fatal("unexpected test ID collision") }
		if err := os.WriteFile(filepath.Join(archiveDir, unregisteredID+".json"), []byte("{}"), 0o600); err != nil { t.Fatal(err) }
		if _, err := VerifyReproductionArchive(archiveDir); err == nil { t.Fatal("expected unregistered report to fail") }
		if err := os.Remove(filepath.Join(archiveDir, unregisteredID+".json")); err != nil { t.Fatal(err) }
	})

	t.Run("manifest report missing", func(t *testing.T) {
		if err := os.Remove(filepath.Join(archiveDir, record.ReproductionID+".json")); err != nil { t.Fatal(err) }
		if _, err := VerifyReproductionArchive(archiveDir); err == nil { t.Fatal("expected missing manifest report to fail") }
	})
}


func TestVerifyReproductionArchiveRejectsSnapshotProvenanceTampering(t *testing.T) {
	dir := t.TempDir()
	reportPath := filepath.Join(dir, "report.json")
	historyPath := filepath.Join(dir, "history.jsonl")
	report := NewReproductionReport("decision-archive-snapshot-provenance", nil, nil, os.ErrNotExist)
	if err := WriteReproductionReport(reportPath, report); err != nil { t.Fatal(err) }
	record, err := NewReproductionHistoryRecord(reportPath, report, time.Date(2026, 12, 11, 1, 2, 3, 0, time.UTC))
	if err != nil { t.Fatal(err) }
	if err := AppendReproductionHistory(historyPath, record); err != nil { t.Fatal(err) }
	archiveDir := filepath.Join(dir, "archive")
	result, err := ArchiveReproductionHistory(historyPath, archiveDir)
	if err != nil { t.Fatal(err) }

	t.Run("identity metadata tampering", func(t *testing.T) {
		snapshotPath := filepath.Join(archiveDir, "snapshots", result.SnapshotID+".json")
		data, err := os.ReadFile(snapshotPath)
		if err != nil { t.Fatal(err) }
		var snapshot ReproductionArchiveSnapshot
		if err := json.Unmarshal(data, &snapshot); err != nil { t.Fatal(err) }
		snapshot.Records[0].OriginalDecisionID = "tampered-decision-id"
		changed, err := json.MarshalIndent(snapshot, "", "  ")
		if err != nil { t.Fatal(err) }
		if err := os.WriteFile(snapshotPath, changed, 0o600); err != nil { t.Fatal(err) }
		if _, err := VerifyReproductionArchive(archiveDir); err == nil { t.Fatal("expected snapshot identity tampering to fail") }
	})

	t.Run("missing snapshot", func(t *testing.T) {
		snapshotPath := filepath.Join(archiveDir, "snapshots", result.SnapshotID+".json")
		data, err := os.ReadFile(snapshotPath)
		if err != nil { t.Fatal(err) }
		var snapshot ReproductionArchiveSnapshot
		if err := json.Unmarshal(data, &snapshot); err != nil { t.Fatal(err) }
		snapshot.Records[0].OriginalDecisionID = record.OriginalDecisionID
		restored, err := json.MarshalIndent(snapshot, "", "  ")
		if err != nil { t.Fatal(err) }
		if err := os.WriteFile(snapshotPath, restored, 0o600); err != nil { t.Fatal(err) }
		if err := os.Remove(snapshotPath); err != nil { t.Fatal(err) }
		if _, err := VerifyReproductionArchive(archiveDir); err == nil { t.Fatal("expected archive without snapshots to fail") }
	})
}


func TestVerifyReproductionArchiveRejectsRecordedAtIdentityTampering(t *testing.T) {
	dir := t.TempDir()
	reportPath := filepath.Join(dir, "report.json")
	historyPath := filepath.Join(dir, "history.jsonl")
	report := NewReproductionReport("decision-archive-recorded-at", nil, nil, os.ErrNotExist)
	if err := WriteReproductionReport(reportPath, report); err != nil {
		t.Fatal(err)
	}
	recordedAt := time.Date(2026, 12, 11, 1, 2, 3, 0, time.UTC)
	record, err := NewReproductionHistoryRecord(reportPath, report, recordedAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := AppendReproductionHistory(historyPath, record); err != nil {
		t.Fatal(err)
	}
	archiveDir := filepath.Join(dir, "archive")
	archived, err := ArchiveReproductionHistory(historyPath, archiveDir)
	if err != nil {
		t.Fatal(err)
	}

	// Change RecordedAt in both the manifest and snapshot so their fields
	// remain mutually consistent, while the derived ReproductionID is stale.
	manifestPath := filepath.Join(archiveDir, "manifest.jsonl")
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifestRecord ReproductionArchiveRecord
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(manifestBytes))), &manifestRecord); err != nil {
		t.Fatal(err)
	}
	manifestRecord.RecordedAt = recordedAt.Add(time.Minute).Format(time.RFC3339Nano)
	changedManifest, err := json.Marshal(manifestRecord)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, append(changedManifest, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}

	snapshotPath := filepath.Join(archiveDir, "snapshots", archived.SnapshotID+".json")
	snapshotBytes, err := os.ReadFile(snapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot ReproductionArchiveSnapshot
	if err := json.Unmarshal(snapshotBytes, &snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot.Records[0].RecordedAt = manifestRecord.RecordedAt
	changedSnapshot, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, changedSnapshot, 0o600); err != nil {
		t.Fatal(err)
	}

	verification, err := VerifyReproductionArchive(archiveDir)
	if err != nil {
		t.Fatal(err)
	}
	if verification.Total != 1 || verification.Verified != 0 || verification.Failed != 1 {
		t.Fatalf("expected RecordedAt identity tampering to fail: %+v", verification)
	}
	if len(verification.Failures) != 1 || !strings.Contains(verification.Failures[0].Error, "reproduction ID") {
		t.Fatalf("expected reproduction ID derivation failure, got: %+v", verification.Failures)
	}
}


func TestVerifyReproductionRestoreRejectsInvalidRootAndEmptyManifest(t *testing.T) {
	newRestore := func(t *testing.T) (string, string) {
		t.Helper()
		dir := t.TempDir()
		reportPath := filepath.Join(dir, "report.json")
		historyPath := filepath.Join(dir, "history.jsonl")
		report := NewReproductionReport("decision-restore-root-integrity", nil, nil, os.ErrNotExist)
		if err := WriteReproductionReport(reportPath, report); err != nil {
			t.Fatal(err)
		}
		record, err := NewReproductionHistoryRecord(reportPath, report, time.Date(2026, 12, 11, 1, 2, 3, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		if err := AppendReproductionHistory(historyPath, record); err != nil {
			t.Fatal(err)
		}
		archiveDir := filepath.Join(dir, "archive")
		if _, err := ArchiveReproductionHistory(historyPath, archiveDir); err != nil {
			t.Fatal(err)
		}
		restoreDir := filepath.Join(dir, "restored")
		if _, err := RestoreReproductionArchive(archiveDir, restoreDir, nil); err != nil {
			t.Fatal(err)
		}
		return restoreDir, dir
	}

	t.Run("empty output path", func(t *testing.T) {
		if _, err := VerifyReproductionRestore(" "); err == nil {
			t.Fatal("expected empty output path to fail")
		}
	})
	t.Run("symlinked root directory", func(t *testing.T) {
		restoreDir, dir := newRestore(t)
		link := filepath.Join(dir, "restore-link")
		if err := os.Symlink(restoreDir, link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if _, err := VerifyReproductionRestore(link); err == nil {
			t.Fatal("expected symlinked restore root to fail")
		}
	})
	t.Run("empty records", func(t *testing.T) {
		restoreDir, _ := newRestore(t)
		manifestPath := filepath.Join(restoreDir, "restore-manifest.json")
		data, err := os.ReadFile(manifestPath)
		if err != nil {
			t.Fatal(err)
		}
		var manifest ReproductionRestoreManifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			t.Fatal(err)
		}
		manifest.Records = []ReproductionRestoreManifestRecord{}
		changed, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(manifestPath, changed, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := VerifyReproductionRestore(restoreDir); err == nil {
			t.Fatal("expected empty restore manifest records to fail")
		}
	})
	t.Run("zero created at", func(t *testing.T) {
		restoreDir, _ := newRestore(t)
		manifestPath := filepath.Join(restoreDir, "restore-manifest.json")
		data, err := os.ReadFile(manifestPath)
		if err != nil {
			t.Fatal(err)
		}
		var manifest ReproductionRestoreManifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			t.Fatal(err)
		}
		manifest.CreatedAt = time.Time{}
		changed, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(manifestPath, changed, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := VerifyReproductionRestore(restoreDir); err == nil {
			t.Fatal("expected zero restore manifest created_at to fail")
		}
	})
}


func TestVerifyReproductionArchiveRejectsInvalidManifestRecordSchema(t *testing.T) {
	newArchive := func(t *testing.T) (string, ReproductionArchiveRecord) {
		t.Helper()
		dir := t.TempDir()
		reportPath := filepath.Join(dir, "report.json")
		historyPath := filepath.Join(dir, "history.jsonl")
		report := NewReproductionReport("decision-archive-manifest-schema", nil, nil, os.ErrNotExist)
		if err := WriteReproductionReport(reportPath, report); err != nil {
			t.Fatal(err)
		}
		record, err := NewReproductionHistoryRecord(reportPath, report, time.Date(2026, 12, 11, 1, 2, 3, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		if err := AppendReproductionHistory(historyPath, record); err != nil {
			t.Fatal(err)
		}
		archiveDir := filepath.Join(dir, "archive")
		if _, err := ArchiveReproductionHistory(historyPath, archiveDir); err != nil {
			t.Fatal(err)
		}
		return archiveDir, ReproductionArchiveRecord{
			SchemaVersion: ReproductionArchiveSchemaVersion,
			ReproductionID: record.ReproductionID,
			OriginalDecisionID: record.OriginalDecisionID,
			Status: record.Status,
			ReasonCode: record.ReasonCode,
			ReportFile: record.ReproductionID + ".json",
			ReportSHA256: record.ReportSHA256,
			RecordedAt: record.RecordedAt.Format(time.RFC3339Nano),
		}
	}

	tests := []struct {
		name   string
		mutate func(*ReproductionArchiveRecord)
	}{
		{name: "malformed report digest", mutate: func(r *ReproductionArchiveRecord) { r.ReportSHA256 = strings.Repeat("z", 64) }},
		{name: "empty original decision", mutate: func(r *ReproductionArchiveRecord) { r.OriginalDecisionID = " " }},
		{name: "empty reason code", mutate: func(r *ReproductionArchiveRecord) { r.ReasonCode = " " }},
		{name: "unknown status", mutate: func(r *ReproductionArchiveRecord) { r.Status = ReproductionStatus("UNKNOWN") }},
		{name: "invalid recorded at", mutate: func(r *ReproductionArchiveRecord) { r.RecordedAt = "not-a-timestamp" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			archiveDir, _ := newArchive(t)
			manifestPath := filepath.Join(archiveDir, "manifest.jsonl")
			data, err := os.ReadFile(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			var record ReproductionArchiveRecord
			if err := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &record); err != nil {
				t.Fatal(err)
			}
			test.mutate(&record)
			changed, err := json.Marshal(record)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifestPath, append(changed, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := VerifyReproductionArchive(archiveDir); err == nil {
				t.Fatal("expected invalid manifest record to fail archive verification")
			}
		})
	}
}


func TestVerifyReproductionArchiveRejectsSnapshotCoverageGaps(t *testing.T) {
	dir := t.TempDir()
	historyPath := filepath.Join(dir, "history.jsonl")
	for i, decisionID := range []string{"decision-snapshot-coverage-a", "decision-snapshot-coverage-b"} {
		reportPath := filepath.Join(dir, fmt.Sprintf("report-%d.json", i))
		report := NewReproductionReport(decisionID, nil, nil, os.ErrNotExist)
		if err := WriteReproductionReport(reportPath, report); err != nil {
			t.Fatal(err)
		}
		recordedAt := time.Date(2026, 12, 11, 1, 2, 3+i, 0, time.UTC)
		record, err := NewReproductionHistoryRecord(reportPath, report, recordedAt)
		if err != nil {
			t.Fatal(err)
		}
		if err := AppendReproductionHistory(historyPath, record); err != nil {
			t.Fatal(err)
		}
	}
	archiveDir := filepath.Join(dir, "archive")
	archived, err := ArchiveReproductionHistory(historyPath, archiveDir)
	if err != nil {
		t.Fatal(err)
	}

	snapshotPath := filepath.Join(archiveDir, "snapshots", archived.SnapshotID+".json")
	data, err := os.ReadFile(snapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot ReproductionArchiveSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Records) != 2 || len(snapshot.IncludedReproductionIDs) != 2 {
		t.Fatalf("expected two snapshot records before tampering: %+v", snapshot)
	}
	snapshot.Records = snapshot.Records[1:]
	snapshot.IncludedReproductionIDs = snapshot.IncludedReproductionIDs[1:]
	changed, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, changed, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := VerifyReproductionArchive(archiveDir); err == nil || !strings.Contains(err.Error(), "not covered by any registry snapshot") {
		t.Fatalf("expected snapshot coverage gap to fail, got: %v", err)
	}
}


func TestVerifyReproductionArchiveRejectsAmbiguousArchiveJSON(t *testing.T) {
	newArchive := func(t *testing.T) (string, string) {
		t.Helper()
		dir := t.TempDir()
		reportPath := filepath.Join(dir, "report.json")
		historyPath := filepath.Join(dir, "history.jsonl")
		report := NewReproductionReport("decision-archive-strict-json", nil, nil, os.ErrNotExist)
		if err := WriteReproductionReport(reportPath, report); err != nil { t.Fatal(err) }
		record, err := NewReproductionHistoryRecord(reportPath, report, time.Date(2026, 12, 11, 1, 2, 3, 0, time.UTC))
		if err != nil { t.Fatal(err) }
		if err := AppendReproductionHistory(historyPath, record); err != nil { t.Fatal(err) }
		archiveDir := filepath.Join(dir, "archive")
		archived, err := ArchiveReproductionHistory(historyPath, archiveDir)
		if err != nil { t.Fatal(err) }
		return archiveDir, filepath.Join(archiveDir, "snapshots", archived.SnapshotID+".json")
	}
	appendField := func(data []byte, field, value string) []byte {
		trimmed := strings.TrimSpace(string(data))
		if !strings.HasSuffix(trimmed, "}") { t.Fatalf("expected JSON object: %s", trimmed) }
		return []byte(strings.TrimSuffix(trimmed, "}") + `,"` + field + `":` + value + `}`)
	}
	tests := []struct {
		name string
		target string
		field string
		value string
	}{
		{name: "manifest duplicate key", target: "manifest", field: "reason_code", value: `"DUPLICATE"`},
		{name: "manifest unknown field", target: "manifest", field: "unexpected_field", value: `true`},
		{name: "snapshot duplicate key", target: "snapshot", field: "archive_id", value: `"duplicate"`},
		{name: "snapshot unknown field", target: "snapshot", field: "unexpected_field", value: `true`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			archiveDir, snapshotPath := newArchive(t)
			path := snapshotPath
			if tc.target == "manifest" { path = filepath.Join(archiveDir, "manifest.jsonl") }
			data, err := os.ReadFile(path)
			if err != nil { t.Fatal(err) }
			changed := appendField(data, tc.field, tc.value)
			if err := os.WriteFile(path, changed, 0o600); err != nil { t.Fatal(err) }
			if _, err := VerifyReproductionArchive(archiveDir); err == nil {
				t.Fatal("expected strict archive JSON validation to reject malformed input")
			}
		})
	}
}

func TestDecodeStrictArchiveJSONRejectsTrailingValues(t *testing.T) {
	var record ReproductionArchiveRecord
	if err := decodeStrictArchiveJSON([]byte(`{"schema_version":"x"} {}`), &record); err == nil {
		t.Fatal("expected trailing JSON value to be rejected")
	}
}


func TestDecodeStrictArchiveJSONRejectsAmbiguousReproductionReports(t *testing.T) {
	base := ReproductionReport{
		SchemaVersion: ReproductionReportSchemaVersion,
		OriginalDecisionID: "decision-strict-report",
		Status: ReproductionIdentical,
		ReasonCode: "REPLAY_MATCHED",
	}
	valid, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	duplicateKey := strings.TrimSuffix(string(valid), "}") + ",\"reason_code\":\"OVERRIDE\"}"
	unknownField := strings.TrimSuffix(string(valid), "}") + ",\"unexpected_field\":true}"
	trailingValue := string(valid) + ` {}`
	tests := []struct {
		name string
		data []byte
	}{
		{name: "duplicate key", data: []byte(duplicateKey)},
		{name: "unknown field", data: []byte(unknownField)},
		{name: "trailing JSON value", data: []byte(trailingValue)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var report ReproductionReport
			if err := decodeStrictArchiveJSON(tc.data, &report); err == nil {
				t.Fatal("expected strict reproduction report parsing to reject ambiguous JSON")
			}
		})
	}
}


func TestVerifyReproductionRestoreRejectsAmbiguousJSON(t *testing.T) {
	newRestore := func(t *testing.T) (string, ReproductionHistoryRecord) {
		t.Helper()
		dir := t.TempDir()
		reportPath := filepath.Join(dir, "source-report.json")
		historyPath := filepath.Join(dir, "history.jsonl")
		report := NewReproductionReport("decision-restore-strict-json", nil, nil, os.ErrNotExist)
		if err := WriteReproductionReport(reportPath, report); err != nil { t.Fatal(err) }
		record, err := NewReproductionHistoryRecord(reportPath, report, time.Date(2026, 12, 11, 1, 2, 3, 0, time.UTC))
		if err != nil { t.Fatal(err) }
		if err := AppendReproductionHistory(historyPath, record); err != nil { t.Fatal(err) }
		archiveDir := filepath.Join(dir, "archive")
		if _, err := ArchiveReproductionHistory(historyPath, archiveDir); err != nil { t.Fatal(err) }
		restoreDir := filepath.Join(dir, "restored")
		if _, err := RestoreReproductionArchive(archiveDir, restoreDir, nil); err != nil { t.Fatal(err) }
		return restoreDir, record
	}

	for _, tc := range []struct {
		name string
		mutate func([]byte) []byte
	}{
		{name: "manifest duplicate key", mutate: func(data []byte) []byte {
			return append([]byte(strings.TrimSpace(string(data))[:len(strings.TrimSpace(string(data)))-1]), []byte(",\"schema_version\":\"duplicate\"}")...)
		}},
		{name: "manifest unknown field", mutate: func(data []byte) []byte {
			return append([]byte(strings.TrimSpace(string(data))[:len(strings.TrimSpace(string(data)))-1]), []byte(",\"unexpected_field\":true}")...)
		}},
		{name: "manifest trailing value", mutate: func(data []byte) []byte {
			return append(data, []byte(` {}`)...)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restoreDir, _ := newRestore(t)
			path := filepath.Join(restoreDir, "restore-manifest.json")
			data, err := os.ReadFile(path)
			if err != nil { t.Fatal(err) }
			if err := os.WriteFile(path, tc.mutate(data), 0o600); err != nil { t.Fatal(err) }
			if _, err := VerifyReproductionRestore(restoreDir); err == nil {
				t.Fatal("expected strict restore manifest parsing to reject ambiguous JSON")
			}
		})
	}

	t.Run("restored report duplicate key", func(t *testing.T) {
		restoreDir, record := newRestore(t)
		reportPath := filepath.Join(restoreDir, record.ReproductionID+".json")
		reportData, err := os.ReadFile(reportPath)
		if err != nil { t.Fatal(err) }
		ambiguous := append([]byte(strings.TrimSpace(string(reportData))[:len(strings.TrimSpace(string(reportData)))-1]), []byte(",\"reason_code\":\"OVERRIDE\"}")...)
		if err := os.WriteFile(reportPath, ambiguous, 0o600); err != nil { t.Fatal(err) }

		manifestPath := filepath.Join(restoreDir, "restore-manifest.json")
		manifestData, err := os.ReadFile(manifestPath)
		if err != nil { t.Fatal(err) }
		var manifest ReproductionRestoreManifest
		if err := json.Unmarshal(manifestData, &manifest); err != nil { t.Fatal(err) }
		manifest.Records[0].SHA256 = SHA256(ambiguous)
		updated, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil { t.Fatal(err) }
		if err := os.WriteFile(manifestPath, updated, 0o600); err != nil { t.Fatal(err) }

		result, err := VerifyReproductionRestore(restoreDir)
		if err != nil { t.Fatal(err) }
		if result.Failed != 1 || result.Verified != 0 {
			t.Fatalf("expected ambiguous restored report to fail strict parsing: %+v", result)
		}
	})
}

func TestVerifyReproductionRestoreRejectsInvalidManifestRecordSchema(t *testing.T) {
	dir := t.TempDir()
	reportPath := filepath.Join(dir, "source-report.json")
	historyPath := filepath.Join(dir, "history.jsonl")
	report := NewReproductionReport("decision-restore-manifest-schema", nil, nil, os.ErrNotExist)
	if err := WriteReproductionReport(reportPath, report); err != nil {
		t.Fatal(err)
	}
	record, err := NewReproductionHistoryRecord(reportPath, report, time.Date(2026, 12, 11, 1, 2, 3, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if err := AppendReproductionHistory(historyPath, record); err != nil {
		t.Fatal(err)
	}
	archiveDir := filepath.Join(dir, "archive")
	if _, err := ArchiveReproductionHistory(historyPath, archiveDir); err != nil {
		t.Fatal(err)
	}
	restoreDir := filepath.Join(dir, "restored")
	if _, err := RestoreReproductionArchive(archiveDir, restoreDir, nil); err != nil {
		t.Fatal(err)
	}

	manifestPath := filepath.Join(restoreDir, "restore-manifest.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest ReproductionRestoreManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	for _, reasonCode := range []struct {
		name  string
		value string
	}{
		{name: "empty", value: ""},
		{name: "whitespace-only", value: "  \t\n"},
	} {
		t.Run(reasonCode.name, func(t *testing.T) {
			manifest.Records[0].ReasonCode = reasonCode.value
			changed, err := json.MarshalIndent(manifest, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifestPath, changed, 0o600); err != nil {
				t.Fatal(err)
			}

			result, err := VerifyReproductionRestore(restoreDir)
			if err != nil {
				t.Fatal(err)
			}
			if result.Failed != 1 || result.Verified != 0 {
				t.Fatalf("expected %s restore reason code to fail schema validation: %+v", reasonCode.name, result)
			}
		})
	}
}

