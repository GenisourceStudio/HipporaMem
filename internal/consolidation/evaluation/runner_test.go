package evaluation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"hippora/internal/benchmark"
)

func TestRunBenchmarkManifest(t *testing.T) {
	dir:=t.TempDir()
	dataset:=`{"version":"test-v1","case":{"id":"c1","description":"create memory","expected_action":"create"}}`+"\n"
	predictions:=`{"case_id":"c1","action":"create","confidence":0.9}`+"\n"
	if err:=os.WriteFile(filepath.Join(dir,"dataset.jsonl"),[]byte(dataset),0o644);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(dir,"predictions.jsonl"),[]byte(predictions),0o644);err!=nil{t.Fatal(err)}
	manifest:=BenchmarkManifest{Version:"v1",Runs:[]BenchmarkRun{{ID:"baseline",DatasetPath:"dataset.jsonl",DatasetKind:DatasetKindSynthetic,PredictionsPath:"predictions.jsonl",ModelProvider:"fixture",ModelVersion:"test",PromptVersion:"p1"}}}
	raw,err:=json.Marshal(manifest);if err!=nil{t.Fatal(err)}
	manifestPath:=filepath.Join(dir,"manifest.json")
	if err:=os.WriteFile(manifestPath,raw,0o644);err!=nil{t.Fatal(err)}
	outDir:=filepath.Join(dir,"reports")
	registryPath:=filepath.Join(dir,"registry","experiments.jsonl")
	entries,err:=RunBenchmarkManifest(manifestPath,outDir,registryPath)
	if err!=nil{t.Fatal(err)}
	if len(entries)!=1 || entries[0].RunID!="baseline" || entries[0].Overall.ActionAccuracy!=1 {t.Fatalf("unexpected entries: %+v",entries)}
	for _,p:=range []string{entries[0].ReportPath,entries[0].MarkdownPath,registryPath}{
		if _,err:=os.Stat(p);err!=nil{t.Fatalf("expected artifact %s: %v",p,err)}
	}
	if entries[0].DatasetSHA256=="" || entries[0].PredictionsSHA256=="" || entries[0].ReportSHA256=="" {t.Fatalf("missing content hashes: %+v",entries[0])}
}

func TestRunBenchmarkManifestRejectsDuplicateOrUnsafeIDs(t *testing.T) {
	for _,runs:=range [][]BenchmarkRun{
		{{ID:"same",PredictionsPath:"a.jsonl"},{ID:"same",PredictionsPath:"b.jsonl"}},
		{{ID:"../escape",PredictionsPath:"a.jsonl"}},
		{{ID:"",PredictionsPath:"a.jsonl"}},
	}{
		dir:=t.TempDir()
		raw,err:=json.Marshal(BenchmarkManifest{Version:"v1",Runs:runs});if err!=nil{t.Fatal(err)}
		path:=filepath.Join(dir,"manifest.json")
		if err:=os.WriteFile(path,raw,0o644);err!=nil{t.Fatal(err)}
		_,err=RunBenchmarkManifest(path,filepath.Join(dir,"out"),filepath.Join(dir,"registry.jsonl"))
		if err==nil{t.Fatalf("expected invalid manifest error for %+v",runs)}
	}
}

func TestRunBenchmarkManifestRequiresVersionAndRuns(t *testing.T) {
	dir:=t.TempDir()
	for _,manifest:=range []BenchmarkManifest{{Runs:[]BenchmarkRun{{ID:"r",PredictionsPath:"p"}}},{Version:"v1"}}{
		raw,_:=json.Marshal(manifest);path:=filepath.Join(dir,"manifest.json")
		if err:=os.WriteFile(path,raw,0o644);err!=nil{t.Fatal(err)}
		if _,err:=RunBenchmarkManifest(path,filepath.Join(dir,"out"),filepath.Join(dir,"registry.jsonl"));err==nil{t.Fatal("expected manifest validation error")}
	}
}

func TestBenchmarkRunnerRegistryComparisonEndToEnd(t *testing.T) {
	dir:=t.TempDir()
	dataset:=`{"version":"v1","case":{"id":"c1","description":"create memory","expected_action":"create"}}`+"\n"
	predictions:=`{"case_id":"c1","action":"create","confidence":0.9}`+"\n"
	if err:=os.WriteFile(filepath.Join(dir,"dataset.jsonl"),[]byte(dataset),0o644);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(dir,"predictions.jsonl"),[]byte(predictions),0o644);err!=nil{t.Fatal(err)}
	manifest:=BenchmarkManifest{Version:"v1",Runs:[]BenchmarkRun{
		{ID:"baseline",DatasetPath:"dataset.jsonl",DatasetKind:DatasetKindSynthetic,PredictionsPath:"predictions.jsonl"},
		{ID:"candidate",DatasetPath:"dataset.jsonl",DatasetKind:DatasetKindSynthetic,PredictionsPath:"predictions.jsonl"},
	}}
	raw,_:=json.Marshal(manifest)
	manifestPath:=filepath.Join(dir,"manifest.json")
	if err:=os.WriteFile(manifestPath,raw,0o644);err!=nil{t.Fatal(err)}
	registry:=filepath.Join(dir,"registry.jsonl")
	if _,err:=RunBenchmarkManifest(manifestPath,filepath.Join(dir,"reports"),registry);err!=nil{t.Fatal(err)}
	comparison,err:=CompareRegisteredRuns(registry,"baseline","candidate")
	if err!=nil{t.Fatal(err)}
	if comparison.DatasetVersion!="v1" || comparison.Metrics["action_accuracy"].Regression {t.Fatalf("unexpected comparison: %+v",comparison)}
}

func TestRunBenchmarkManifestRequiresKindForExternalDataset(t *testing.T) {
	dir:=t.TempDir()
	_ = os.WriteFile(filepath.Join(dir,"dataset.jsonl"),[]byte(`{"version":"v1","case":{"id":"c1","description":"noop","expected_action":"noop"}}`+"\n"),0o644)
	_ = os.WriteFile(filepath.Join(dir,"predictions.jsonl"),[]byte(`{"case_id":"c1","action":"noop","confidence":1}`+"\n"),0o644)
	raw,_:=json.Marshal(BenchmarkManifest{Version:"v1",Runs:[]BenchmarkRun{{ID:"r",DatasetPath:"dataset.jsonl",PredictionsPath:"predictions.jsonl"}}})
	manifestPath:=filepath.Join(dir,"manifest.json")
	_ = os.WriteFile(manifestPath,raw,0o644)
	if _,err:=RunBenchmarkManifest(manifestPath,filepath.Join(dir,"out"),filepath.Join(dir,"registry.jsonl"));err==nil { t.Fatal("expected external dataset kind to be required") }
}

func TestRunBenchmarkManifestPropagatesHumanCuratedKind(t *testing.T) {
	dir:=t.TempDir()
	_ = os.WriteFile(filepath.Join(dir,"dataset.jsonl"),[]byte(`{"version":"v1","case":{"id":"c1","description":"noop","expected_action":"noop"}}`+"\n"),0o644)
	_ = os.WriteFile(filepath.Join(dir,"predictions.jsonl"),[]byte(`{"case_id":"c1","action":"noop","confidence":1}`+"\n"),0o644)
	raw,_:=json.Marshal(BenchmarkManifest{Version:"v1",Runs:[]BenchmarkRun{{ID:"r",DatasetPath:"dataset.jsonl",DatasetKind:DatasetKindHumanCurated,PredictionsPath:"predictions.jsonl"}}})
	manifestPath:=filepath.Join(dir,"manifest.json")
	_ = os.WriteFile(manifestPath,raw,0o644)
	entries,err:=RunBenchmarkManifest(manifestPath,filepath.Join(dir,"out"),filepath.Join(dir,"registry.jsonl"))
	if err!=nil { t.Fatal(err) }
	if len(entries)!=1 || entries[0].DatasetKind!=DatasetKindHumanCurated { t.Fatalf("dataset kind not propagated: %+v",entries) }
	stored,err:=LoadExperimentRegistry(filepath.Join(dir,"registry.jsonl"))
	if err!=nil { t.Fatal(err) }
	if len(stored)!=1 || stored[0].DatasetKind!=DatasetKindHumanCurated { t.Fatalf("registry dataset kind mismatch: %+v",stored) }
}

func TestRunBenchmarkManifestRejectsInvalidDatasetKind(t *testing.T) {
	dir:=t.TempDir()
	raw,_:=json.Marshal(BenchmarkManifest{Version:"v1",Runs:[]BenchmarkRun{{ID:"r",DatasetKind:DatasetKind("unknown"),PredictionsPath:"predictions.jsonl"}}})
	manifestPath:=filepath.Join(dir,"manifest.json")
	_ = os.WriteFile(manifestPath,raw,0o644)
	if _,err:=RunBenchmarkManifest(manifestPath,filepath.Join(dir,"out"),filepath.Join(dir,"registry.jsonl"));err==nil { t.Fatal("expected invalid dataset kind to fail") }
}

func TestRunBenchmarkManifestRejectsHumanCuratedEmbeddedFixture(t *testing.T) {
	dir:=t.TempDir()
	raw,_:=json.Marshal(BenchmarkManifest{Version:"v1",Runs:[]BenchmarkRun{{ID:"r",DatasetKind:DatasetKindHumanCurated,PredictionsPath:"predictions.jsonl"}}})
	manifestPath:=filepath.Join(dir,"manifest.json")
	_ = os.WriteFile(manifestPath,raw,0o644)
	if _,err:=RunBenchmarkManifest(manifestPath,filepath.Join(dir,"out"),filepath.Join(dir,"registry.jsonl"));err==nil { t.Fatal("expected embedded fixture provenance mismatch to fail") }
}

func TestRunBenchmarkManifestPublishesSharedRegistryRecord(t *testing.T) {
	dir:=t.TempDir()
	_ = os.WriteFile(filepath.Join(dir,"dataset.jsonl"),[]byte(`{"version":"v1","case":{"id":"c1","description":"create memory","expected_action":"create"}}`+"\n"),0o644)
	_ = os.WriteFile(filepath.Join(dir,"predictions.jsonl"),[]byte(`{"case_id":"c1","action":"create","confidence":0.9}`+"\n"),0o644)
	raw,_:=json.Marshal(BenchmarkManifest{Version:"consolidation-runner-v1",Runs:[]BenchmarkRun{{ID:"consolidation-001",DatasetPath:"dataset.jsonl",DatasetKind:DatasetKindSynthetic,PredictionsPath:"predictions.jsonl"}}})
	manifestPath:=filepath.Join(dir,"manifest.json")
	_ = os.WriteFile(manifestPath,raw,0o644)
	sharedPath:=filepath.Join(dir,"shared","registry.jsonl")
	if _,err:=RunBenchmarkManifest(manifestPath,filepath.Join(dir,"reports"),filepath.Join(dir,"legacy.jsonl"),sharedPath);err!=nil{t.Fatal(err)}
	records,err:=benchmark.LoadRegistry(sharedPath)
	if err!=nil{t.Fatal(err)}
	if len(records)!=1 || records[0].Domain!="consolidation" || records[0].RunID!="consolidation-001" {t.Fatalf("unexpected shared registry entry: %+v",records)}
	if err:=benchmark.VerifyReportArtifact(records[0]);err!=nil{t.Fatalf("verify shared report artifact: %v",err)}
}
