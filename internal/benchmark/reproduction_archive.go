package benchmark

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"time"
	"os"
	"path/filepath"
	"strings"
)

const ReproductionArchiveSchemaVersion = "reproduction-archive-v1"
const ReproductionArchiveSnapshotSchemaVersion = "reproduction-archive-snapshot-v1"

type ReproductionArchiveRecord struct {
	SchemaVersion string `json:"schema_version"`
	ReproductionID string `json:"reproduction_id"`
	OriginalDecisionID string `json:"original_decision_id"`
	Status ReproductionStatus `json:"status"`
	ReasonCode string `json:"reason_code"`
	ReportFile string `json:"report_file"`
	ReportSHA256 string `json:"report_sha256"`
	RecordedAt string `json:"recorded_at"`
}

type ReproductionArchiveSnapshot struct {
	SchemaVersion string `json:"schema_version"`
	ArchiveID string `json:"archive_id"`
	CreatedAt time.Time `json:"created_at"`
	SourceRegistryPath string `json:"source_registry_path"`
	SourceRegistrySHA256 string `json:"source_registry_sha256"`
	IncludedReproductionIDs []string `json:"included_reproduction_ids"`
	Records []ReproductionArchiveRecord `json:"records"`
}


// decodeStrictArchiveJSON rejects duplicate object keys, unknown struct fields,
// and trailing JSON values. This keeps archive evidence interpretation unambiguous.
func decodeStrictArchiveJSON(data []byte, target any) error {
	if err := rejectDuplicateJSONKeys(data); err != nil {
		return err
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("multiple JSON values")
		}
		return err
	}
	return nil
}

func rejectDuplicateJSONKeys(data []byte) error {
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	if err := consumeArchiveJSONValue(decoder); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return fmt.Errorf("multiple JSON values")
		}
		return err
	}
	return nil
}

func consumeArchiveJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return fmt.Errorf("JSON object key is not a string")
			}
			if _, exists := seen[key]; exists {
				return fmt.Errorf("duplicate JSON object key %q", key)
			}
			seen[key] = struct{}{}
			if err := consumeArchiveJSONValue(decoder); err != nil {
				return err
			}
		}
		closing, err := decoder.Token()
		if err != nil {
			return err
		}
		if closing != json.Delim('}') {
			return fmt.Errorf("invalid JSON object terminator")
		}
	case '[':
		for decoder.More() {
			if err := consumeArchiveJSONValue(decoder); err != nil {
				return err
			}
		}
		closing, err := decoder.Token()
		if err != nil {
			return err
		}
		if closing != json.Delim(']') {
			return fmt.Errorf("invalid JSON array terminator")
		}
	default:
		return fmt.Errorf("unexpected JSON delimiter %q", delim)
	}
	return nil
}

type ReproductionArchiveResult struct {
	Total int `json:"total"`
	Archived int `json:"archived"`
	AlreadyArchived int `json:"already_archived"`
	SnapshotID string `json:"snapshot_id"`
	SnapshotPath string `json:"snapshot_path"`
	SourceRegistrySHA256 string `json:"source_registry_sha256"`
}

type ReproductionArchiveVerification struct {
	Total int `json:"total"`
	Verified int `json:"verified"`
	Failed int `json:"failed"`
	Failures []ReproductionHistoryVerificationFailure `json:"failures,omitempty"`
}

// ArchiveReproductionHistory copies verified reports into an archive directory
// and appends portable relative-path entries to its manifest. Source history
// and reports are never modified.
func ArchiveReproductionHistory(historyPath, archiveDir string) (ReproductionArchiveResult, error) {
	if strings.TrimSpace(archiveDir)=="" { return ReproductionArchiveResult{}, fmt.Errorf("archive directory is required") }
	registryBytes, err := os.ReadFile(historyPath)
	if err != nil { return ReproductionArchiveResult{}, fmt.Errorf("read reproduction history snapshot: %w",err) }
	records, err := LoadReproductionHistory(historyPath)
	if err != nil { return ReproductionArchiveResult{}, fmt.Errorf("load reproduction history: %w",err) }
	if err:=os.MkdirAll(archiveDir,0o755);err!=nil{return ReproductionArchiveResult{},err}
	manifest:=filepath.Join(archiveDir,"manifest.jsonl")
	archived,err:=loadReproductionArchive(manifest)
	if err!=nil{return ReproductionArchiveResult{},err}
	byID:=make(map[string]ReproductionArchiveRecord,len(archived))
	for _,r:=range archived{byID[r.ReproductionID]=r}
	result:=ReproductionArchiveResult{Total:len(records)}
	for _,record:=range records{
		if _,err:=verifyReproductionHistoryRecord(record);err!=nil{return result,fmt.Errorf("verify reproduction %s before archive: %w",record.ReproductionID,err)}
		file:=record.ReproductionID+".json"
		dest:=filepath.Join(archiveDir,file)
		if old,ok:=byID[record.ReproductionID];ok{
			if old.ReportSHA256!=record.ReportSHA256 || old.ReportFile!=file{return result,fmt.Errorf("archive entry conflicts for reproduction %q",record.ReproductionID)}
			data,err:=os.ReadFile(dest);if err!=nil{return result,fmt.Errorf("read archived report: %w",err)}
			if SHA256(data)!=record.ReportSHA256{return result,fmt.Errorf("archived report hash mismatch for %q",record.ReproductionID)}
			result.AlreadyArchived++;continue
		}
		if err:=copyVerifiedReport(record.ReportPath,dest,record.ReportSHA256);err!=nil{return result,fmt.Errorf("archive reproduction %s: %w",record.ReproductionID,err)}
		entry:=ReproductionArchiveRecord{SchemaVersion:ReproductionArchiveSchemaVersion,ReproductionID:record.ReproductionID,OriginalDecisionID:record.OriginalDecisionID,Status:record.Status,ReasonCode:record.ReasonCode,ReportFile:file,ReportSHA256:record.ReportSHA256,RecordedAt:record.RecordedAt.UTC().Format(time.RFC3339Nano)}
		if err:=appendReproductionArchive(manifest,entry);err!=nil{return result,err}
		byID[entry.ReproductionID]=entry
		result.Archived++
	}
	archiveRecords,err:=loadReproductionArchive(manifest)
	if err!=nil{return result,err}
	ids:=make([]string,0,len(records));recordByID:=make(map[string]ReproductionArchiveRecord,len(archiveRecords))
	for _,r:=range archiveRecords{recordByID[r.ReproductionID]=r}
	for _,r:=range records{ids=append(ids,r.ReproductionID);if _,ok:=recordByID[r.ReproductionID];!ok{return result,fmt.Errorf("archive manifest missing reproduction %q",r.ReproductionID)}}
	registryDigest:=SHA256(registryBytes)
	snapshot:=ReproductionArchiveSnapshot{SchemaVersion:ReproductionArchiveSnapshotSchemaVersion,ArchiveID:registryDigest,CreatedAt:time.Now().UTC(),SourceRegistryPath:historyPath,SourceRegistrySHA256:registryDigest,IncludedReproductionIDs:ids,Records:make([]ReproductionArchiveRecord,0,len(ids))}
	for _,id:=range ids{snapshot.Records=append(snapshot.Records,recordByID[id])}
	snapshotData,err:=json.MarshalIndent(snapshot,"","  ");if err!=nil{return result,err}
	snapshotPath:=filepath.Join(archiveDir,"snapshots",registryDigest+".json")
	if err:=os.MkdirAll(filepath.Dir(snapshotPath),0o755);err!=nil{return result,err}
	if err:=writeImmutableFile(snapshotPath,snapshotData);err!=nil{return result,fmt.Errorf("write archive snapshot: %w",err)}
	result.SnapshotID=registryDigest;result.SnapshotPath=snapshotPath;result.SourceRegistrySHA256=registryDigest
	return result,nil
}

func writeImmutableFile(path string,data []byte)error{
	f,err:=os.OpenFile(path,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0o600)
	if err!=nil{
		if !os.IsExist(err){return err}
		existing,e:=os.ReadFile(path);if e!=nil{return e}
		var oldSnapshot,newSnapshot ReproductionArchiveSnapshot
		if e:=decodeStrictArchiveJSON(existing,&oldSnapshot);e!=nil{return fmt.Errorf("decode existing immutable snapshot: %w",e)}
		if e:=decodeStrictArchiveJSON(data,&newSnapshot);e!=nil{return e}
		oldSnapshot.CreatedAt=time.Time{};newSnapshot.CreatedAt=time.Time{}
		oldBytes,_:=json.Marshal(oldSnapshot);newBytes,_:=json.Marshal(newSnapshot)
		if string(oldBytes)!=string(newBytes){return fmt.Errorf("immutable snapshot already exists with different content")}
		return nil
	}
	if _,err:=f.Write(data);err!=nil{_ = f.Close();_ = os.Remove(path);return err};if err:=f.Sync();err!=nil{_ = f.Close();_ = os.Remove(path);return err};return f.Close()
}

func copyVerifiedReport(source,dest,wantHash string) error {
	data,err:=os.ReadFile(source);if err!=nil{return err}
	if SHA256(data)!=wantHash{return fmt.Errorf("source report hash changed before archive copy")}
	f,err:=os.OpenFile(dest,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0o600)
	if err!=nil{
		if !os.IsExist(err){return err}
		existing,e:=os.ReadFile(dest);if e!=nil{return e};if SHA256(existing)!=wantHash{return fmt.Errorf("destination already exists with different content")};return nil
	}
	ok:=false
	defer func(){if !ok{_ = os.Remove(dest)}}()
	if _,err:=f.Write(data);err!=nil{_ = f.Close();return err}
	if err:=f.Sync();err!=nil{_ = f.Close();return err}
	if err:=f.Close();err!=nil{return err}
	ok=true
	return nil
}

func appendReproductionArchive(path string,record ReproductionArchiveRecord)error{
	data,err:=json.Marshal(record);if err!=nil{return err}
	f,err:=os.OpenFile(path,os.O_CREATE|os.O_APPEND|os.O_WRONLY,0o600);if err!=nil{return err}
	defer f.Close()
	if _,err:=f.Write(append(data,'\n'));err!=nil{return err}
	return f.Sync()
}

func loadReproductionArchive(path string) ([]ReproductionArchiveRecord, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return []ReproductionArchiveRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []ReproductionArchiveRecord
	seen := map[string]bool{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	for line := 1; scanner.Scan(); line++ {
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}
		var record ReproductionArchiveRecord
		if err := decodeStrictArchiveJSON([]byte(raw), &record); err != nil {
			return nil, fmt.Errorf("decode archive manifest line %d: %w", line, err)
		}
		if record.SchemaVersion != ReproductionArchiveSchemaVersion ||
			!validReproductionArchiveID(record.ReproductionID) ||
			record.ReportFile != record.ReproductionID+".json" ||
			!validReproductionArchiveID(record.ReportSHA256) ||
			strings.TrimSpace(record.OriginalDecisionID) == "" ||
			strings.TrimSpace(record.ReasonCode) == "" ||
			seen[record.ReproductionID] {
			return nil, fmt.Errorf("invalid or duplicate archive manifest line %d", line)
		}
		switch record.Status {
		case ReproductionIdentical, ReproductionDifferent, ReproductionNotReproducible:
		default:
			return nil, fmt.Errorf("invalid archive reproduction status on line %d", line)
		}
		if _, err := time.Parse(time.RFC3339Nano, record.RecordedAt); err != nil {
			return nil, fmt.Errorf("invalid archive recorded_at on line %d: %w", line, err)
		}
		seen[record.ReproductionID] = true
		out = append(out, record)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// verifyReproductionArchiveDirectory rejects untracked entries and non-regular
// files before any archive content is trusted. Symlinks are never followed.
func verifyReproductionArchiveDirectory(archiveDir string) error {
	rootInfo, err := os.Lstat(archiveDir)
	if err != nil { return err }
	if !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 { return fmt.Errorf("archive path must be a real directory") }
	manifestInfo, err := os.Lstat(filepath.Join(archiveDir, "manifest.jsonl"))
	if err != nil { return fmt.Errorf("archive manifest: %w", err) }
	if !manifestInfo.Mode().IsRegular() { return fmt.Errorf("archive manifest must be a regular file") }
	snapshotDir := filepath.Join(archiveDir, "snapshots")
	snapshotInfo, err := os.Lstat(snapshotDir)
	if err != nil { return fmt.Errorf("archive snapshots directory: %w", err) }
	if !snapshotInfo.IsDir() || snapshotInfo.Mode()&os.ModeSymlink != 0 { return fmt.Errorf("archive snapshots path must be a real directory") }
	rootEntries, err := os.ReadDir(archiveDir)
	if err != nil { return err }
	for _, entry := range rootEntries {
		name := entry.Name()
		if name == "manifest.jsonl" { continue }
		if name == "snapshots" {
			info, err := entry.Info()
			if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 { return fmt.Errorf("archive snapshots entry must be a real directory") }
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() { return fmt.Errorf("archive report entry %q must be a regular file", name) }
		id := strings.TrimSuffix(name, ".json")
		if !validReproductionArchiveID(id) || name != id+".json" { return fmt.Errorf("unexpected archive directory entry %q", name) }
	}
	snapshotEntries, err := os.ReadDir(snapshotDir)
	if err != nil { return err }
	for _, entry := range snapshotEntries {
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() { return fmt.Errorf("archive snapshot entry %q must be a regular file", entry.Name()) }
		id := strings.TrimSuffix(entry.Name(), ".json")
		if !validReproductionArchiveID(id) || entry.Name() != id+".json" { return fmt.Errorf("unexpected archive snapshot entry %q", entry.Name()) }
	}
	return nil
}

func VerifyReproductionArchive(archiveDir string)(ReproductionArchiveVerification,error){
	if err := verifyReproductionArchiveDirectory(archiveDir); err != nil { return ReproductionArchiveVerification{}, err }
	manifest:=filepath.Join(archiveDir,"manifest.jsonl");records,err:=loadReproductionArchive(manifest);if err!=nil{return ReproductionArchiveVerification{},err}
	if err:=verifyReproductionArchiveReportSet(archiveDir,records);err!=nil{return ReproductionArchiveVerification{},err}
	result:=ReproductionArchiveVerification{Total:len(records),Failures:make([]ReproductionHistoryVerificationFailure,0)}
	for _, r := range records {
		data, verifyErr := os.ReadFile(filepath.Join(archiveDir, r.ReportFile))
		if verifyErr == nil && SHA256(data) != r.ReportSHA256 {
			verifyErr = fmt.Errorf("archive report SHA-256 mismatch")
		}
		if verifyErr == nil {
			var report ReproductionReport
			if err := decodeStrictArchiveJSON(data, &report); err != nil {
				verifyErr = err
			} else if report.SchemaVersion != ReproductionReportSchemaVersion ||
				report.OriginalDecisionID != r.OriginalDecisionID ||
				report.Status != r.Status || report.ReasonCode != r.ReasonCode {
				verifyErr = fmt.Errorf("archive report identity or status mismatch")
			}
		}
		if verifyErr == nil {
			recordedAt, err := time.Parse(time.RFC3339Nano, r.RecordedAt)
			if err != nil {
				verifyErr = fmt.Errorf("invalid archive recorded_at: %w", err)
			} else {
				expectedID := SHA256([]byte(r.ReportSHA256 + "\n" + recordedAt.UTC().Format(time.RFC3339Nano)))
				if expectedID != r.ReproductionID {
					verifyErr = fmt.Errorf("archive reproduction ID does not match report digest and recorded_at")
				}
			}
		}
		if verifyErr != nil {
			result.Failed++
			result.Failures = append(result.Failures, ReproductionHistoryVerificationFailure{ReproductionID: r.ReproductionID, Error: verifyErr.Error()})
		} else {
			result.Verified++
		}
	}
	if err:=verifyReproductionArchiveSnapshots(archiveDir,records);err!=nil{return ReproductionArchiveVerification{},err}
	return result,nil
}

// verifyReproductionArchiveReportSet requires the archive's top-level report files
// to match the manifest exactly. Valid-looking but unregistered IDs are not trusted.
func verifyReproductionArchiveReportSet(archiveDir string, records []ReproductionArchiveRecord) error {
	manifestIDs := make(map[string]struct{}, len(records))
	for _, record := range records {
		manifestIDs[record.ReproductionID] = struct{}{}
	}
	entries, err := os.ReadDir(archiveDir)
	if err != nil { return err }
	seen := make(map[string]struct{}, len(records))
	for _, entry := range entries {
		name := entry.Name()
		if name == "manifest.jsonl" || name == "snapshots" { continue }
		id := strings.TrimSuffix(name, ".json")
		if name != id+".json" { return fmt.Errorf("unexpected archive report entry %q", name) }
		if _, ok := manifestIDs[id]; !ok { return fmt.Errorf("archive report %q is not registered in manifest", name) }
		seen[id] = struct{}{}
	}
	for id := range manifestIDs {
		if _, ok := seen[id]; !ok { return fmt.Errorf("archive manifest report %q is missing from archive directory", id+".json") }
	}
	return nil
}

func verifyReproductionArchiveSnapshots(archiveDir string, records []ReproductionArchiveRecord) error {
	dir := filepath.Join(archiveDir, "snapshots")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) { return fmt.Errorf("archive snapshots directory is missing") }
	if err != nil { return err }
	if len(entries) == 0 { return fmt.Errorf("archive must contain at least one registry snapshot") }

	known := make(map[string]ReproductionArchiveRecord, len(records))
	for _, record := range records {
		known[record.ReproductionID] = record
	}
	covered := make(map[string]bool, len(records))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			return fmt.Errorf("invalid archive snapshot entry %q", entry.Name())
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil { return err }
		var snap ReproductionArchiveSnapshot
		if err := decodeStrictArchiveJSON(data, &snap); err != nil {
			return fmt.Errorf("decode archive snapshot %s: %w", entry.Name(), err)
		}
		if snap.SchemaVersion != ReproductionArchiveSnapshotSchemaVersion ||
			!validReproductionArchiveID(snap.ArchiveID) ||
			snap.SourceRegistrySHA256 != snap.ArchiveID ||
			entry.Name() != snap.ArchiveID+".json" ||
			snap.CreatedAt.IsZero() ||
			strings.TrimSpace(snap.SourceRegistryPath) == "" ||
			len(snap.IncludedReproductionIDs) == 0 ||
			len(snap.IncludedReproductionIDs) != len(snap.Records) {
			return fmt.Errorf("invalid archive snapshot %s", entry.Name())
		}
		seen := make(map[string]bool, len(snap.IncludedReproductionIDs))
		for i, id := range snap.IncludedReproductionIDs {
			record := snap.Records[i]
			if id != record.ReproductionID || seen[id] {
				return fmt.Errorf("invalid reproduction IDs in archive snapshot %s", entry.Name())
			}
			seen[id] = true
			covered[id] = true
			current, ok := known[id]
			if !ok || current != record {
				return fmt.Errorf("archive snapshot references missing or conflicting reproduction %q", id)
			}
		}
	}
	for id := range known {
		if !covered[id] {
			return fmt.Errorf("archive reproduction %q is not covered by any registry snapshot", id)
		}
	}
	return nil
}

func validReproductionArchiveID(id string) bool {
	if len(id) != 64 { return false }
	decoded, err := hex.DecodeString(id)
	return err == nil && len(decoded) == 32
}
