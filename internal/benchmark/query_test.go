package benchmark

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestQueryRegistryFiltersAndOrdersRecords(t *testing.T) {
	dir := t.TempDir()
	registry := filepath.Join(dir, "runs.jsonl")
	for _, item := range []struct{id,domain,version string; at time.Time}{
		{"run-b","retrieval","v1",time.Date(2026,1,2,0,0,0,0,time.UTC)},
		{"run-a","consolidation","v1",time.Date(2026,1,1,0,0,0,0,time.UTC)},
		{"run-c","retrieval","v2",time.Date(2026,1,3,0,0,0,0,time.UTC)},
	} {
		reportPath := filepath.Join(dir, item.id+".json")
		data := []byte("{}")
		if err := os.WriteFile(reportPath, data, 0600); err != nil { t.Fatal(err) }
		record := RunRecord{SchemaVersion:RegistrySchemaVersion,RunID:item.id,Domain:item.domain,DatasetKind:DatasetKindSynthetic,DatasetVersion:item.version,DatasetFingerprint:"fingerprint",RunnerVersion:"runner-v1",RecordedAt:item.at,ReportPath:reportPath,ReportSHA256:SHA256(data)}
		if err := AppendRunRecord(registry, record); err != nil { t.Fatal(err) }
	}
	got, err := QueryRegistry(registry, RunFilter{Domain:"retrieval"})
	if err != nil { t.Fatal(err) }
	if len(got) != 2 || got[0].RunID != "run-b" || got[1].RunID != "run-c" { t.Fatalf("unexpected query result: %+v", got) }
	got, err = QueryRegistry(registry, RunFilter{DatasetVersion:"v1",DatasetKind:DatasetKindSynthetic})
	if err != nil { t.Fatal(err) }
	if len(got) != 2 || got[0].RunID != "run-a" { t.Fatalf("unexpected combined filter result: %+v", got) }
}

func TestInspectRunVerifiesArtifactAndFindRunRejectsMissing(t *testing.T) {
	dir := t.TempDir()
	reportPath := filepath.Join(dir, "report.json")
	data := []byte("{\"metrics\":{}}")
	if err := os.WriteFile(reportPath, data, 0600); err != nil { t.Fatal(err) }
	record := RunRecord{SchemaVersion:RegistrySchemaVersion,RunID:"run-1",Domain:"retrieval",DatasetKind:DatasetKindHumanCurated,DatasetVersion:"v1",DatasetFingerprint:"fp",RunnerVersion:"runner-v1",RecordedAt:time.Now().UTC(),ReportPath:reportPath,ReportSHA256:SHA256(data)}
	registry := filepath.Join(dir, "runs.jsonl")
	if err := AppendRunRecord(registry, record); err != nil { t.Fatal(err) }
	inspection, err := InspectRun(registry, "run-1")
	if err != nil || !inspection.ArtifactVerified { t.Fatalf("inspection failed: %+v %v", inspection, err) }
	if _, err := FindRun(registry, "missing"); err == nil { t.Fatal("expected missing run error") }
	if err := os.WriteFile(reportPath, []byte("tampered"), 0600); err != nil { t.Fatal(err) }
	if _, err := InspectRun(registry, "run-1"); err == nil { t.Fatal("expected artifact tampering to fail inspection") }
}

func TestQueryRegistryRejectsInvalidDatasetKindFilter(t *testing.T) {
	if _, err := QueryRegistry("unused", RunFilter{DatasetKind:"invalid"}); err == nil { t.Fatal("expected invalid dataset kind") }
}
