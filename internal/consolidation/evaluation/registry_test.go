package evaluation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	consolidation "hippora/internal/consolidation/domain"
)

func TestCompareRegisteredRuns(t *testing.T) {
	dir:=t.TempDir()
	dataset:=Dataset{Version:"v1",Cases:[]Case{
		{ID:"a",Description:"create",ExpectedAction:consolidation.ActionCreate},
		{ID:"b",Description:"noop",ExpectedAction:consolidation.ActionNoop},
	}}
	baselinePred:=[]Prediction{{CaseID:"a",Action:consolidation.ActionCreate,Confidence:.9},{CaseID:"b",Action:consolidation.ActionNoop,Confidence:.9}}
	candidatePred:=[]Prediction{{CaseID:"a",Action:consolidation.ActionCreate,Confidence:.9},{CaseID:"b",Action:consolidation.ActionCreate,Confidence:.9}}
	baseline,err:=BuildReport(dataset,baselinePred,Experiment{ModelVersion:"model-a"},10);if err!=nil{t.Fatal(err)}
	candidate,err:=BuildReport(dataset,candidatePred,Experiment{ModelVersion:"model-b"},10);if err!=nil{t.Fatal(err)}
	makeEntry:=func(id string,report Report)RegistryEntry{
		raw,err:=json.Marshal(report);if err!=nil{t.Fatal(err)}
		path:=filepath.Join(dir,id+".json")
		if err:=os.WriteFile(path,raw,0o644);err!=nil{t.Fatal(err)}
		return RegistryEntry{RunID:id,DatasetKind:report.DatasetKind,DatasetVersion:report.Experiment.DatasetVersion,DatasetFingerprint:report.DatasetFingerprint,ReportSHA256:hashBytes(raw),ReportPath:path}
	}
	entries:=[]RegistryEntry{makeEntry("base",baseline),makeEntry("candidate",candidate)}
	registry:=filepath.Join(dir,"registry.jsonl")
	f,err:=os.Create(registry);if err!=nil{t.Fatal(err)}
	for _,entry:=range entries{raw,_:=json.Marshal(entry);if _,err:=f.Write(append(raw,'\n'));err!=nil{t.Fatal(err)}}
	if err:=f.Close();err!=nil{t.Fatal(err)}
	comparison,err:=CompareRegisteredRuns(registry,"base","candidate")
	if err!=nil{t.Fatal(err)}
	if !comparison.Metrics["action_accuracy"].Regression{t.Fatal("expected action accuracy regression")}
}

func TestCompareRegisteredRunsRejectsTamperedReport(t *testing.T) {
	dir:=t.TempDir()
	report:=Report{Experiment:Experiment{DatasetVersion:"v1"},DatasetFingerprint:"fingerprint",CalibrationBins:10}
	raw,_:=json.Marshal(report)
	reportPath:=filepath.Join(dir,"report.json")
	if err:=os.WriteFile(reportPath,[]byte("{}"),0o644);err!=nil{t.Fatal(err)}
	entry:=RegistryEntry{RunID:"run",DatasetKind:DatasetKindSynthetic,DatasetVersion:"v1",DatasetFingerprint:"fingerprint",ReportSHA256:hashBytes(raw),ReportPath:reportPath}
	registry:=filepath.Join(dir,"registry.jsonl")
	line,_:=json.Marshal(entry)
	if err:=os.WriteFile(registry,append(line,'\n'),0o644);err!=nil{t.Fatal(err)}
	if _,err:=CompareRegisteredRuns(registry,"run","run");err==nil{t.Fatal("expected report integrity error")}
}

func TestFindExperimentRunRejectsMissingAndAmbiguousIDs(t *testing.T) {
	entries:=[]RegistryEntry{{RunID:"same"},{RunID:"same"}}
	if _,err:=FindExperimentRun(entries,"missing");err==nil{t.Fatal("expected missing run error")}
	if _,err:=FindExperimentRun(entries,"same");err==nil{t.Fatal("expected ambiguous run error")}
}

func TestCompareRegisteredRunsRejectsRegistryDatasetKindTampering(t *testing.T) {
	dir:=t.TempDir()
	report:=Report{DatasetKind:DatasetKindSynthetic,Experiment:Experiment{DatasetVersion:"v1"},DatasetFingerprint:"fp",CalibrationBins:10}
	raw,_:=json.Marshal(report)
	reportPath:=filepath.Join(dir,"report.json")
	if err:=os.WriteFile(reportPath,raw,0o644);err!=nil { t.Fatal(err) }
	entry:=RegistryEntry{RunID:"run",DatasetKind:DatasetKindHumanCurated,DatasetVersion:"v1",DatasetFingerprint:"fp",ReportSHA256:hashBytes(raw),ReportPath:reportPath}
	registry:=filepath.Join(dir,"registry.jsonl")
	line,_:=json.Marshal(entry)
	if err:=os.WriteFile(registry,append(line,'\\n'),0o644);err!=nil { t.Fatal(err) }
	if _,err:=CompareRegisteredRuns(registry,"run","run");err==nil { t.Fatal("expected registry/report dataset kind mismatch to fail") }
}
