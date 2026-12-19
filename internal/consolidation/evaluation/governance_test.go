package evaluation

import (
	"testing"
	consolidation "hippora/internal/consolidation/domain"
)

func governanceFixture() Dataset {
	return Dataset{Version:"v1",Cases:[]Case{
		{ID:"a",Description:"Create a memory",ExpectedAction:consolidation.ActionCreate,Labels:[]string{"create"}},
		{ID:"b",Description:"Update a memory",ExpectedAction:consolidation.ActionUpdate,ExpectedTargetIDs:[]string{"m1"},Labels:[]string{"update"}},
		{ID:"c",Description:"Keep memory unchanged",ExpectedAction:consolidation.ActionNoop},
		{ID:"d",Description:"Merge duplicate memories",ExpectedAction:consolidation.ActionMerge,ExpectedTargetIDs:[]string{"m1","m2"},ExpectedSurvivorID:"m1",Labels:[]string{"merge"}},
	}}
}

func TestValidateDatasetReportsDistributionAndFingerprint(t *testing.T) {
	got,err:=ValidateDataset(governanceFixture());if err!=nil{t.Fatal(err)}
	if got.CaseCount!=4||got.ActionCounts[string(consolidation.ActionCreate)]!=1||got.LabelCounts["merge"]!=1||len(got.Fingerprint)!=64{t.Fatalf("unexpected validation: %+v",got)}
}

func TestValidateDatasetRejectsDuplicateIDsAndLabels(t *testing.T) {
	d:=governanceFixture();d.Cases=append(d.Cases,d.Cases[0])
	if _,err:=ValidateDataset(d);err==nil{t.Fatal("expected duplicate ID error")}
	d=governanceFixture();d.Cases[0].Labels=[]string{"x","x"}
	if _,err:=ValidateDataset(d);err==nil{t.Fatal("expected duplicate label error")}
}

func TestDiffDatasets(t *testing.T) {
	a:=governanceFixture();b:=governanceFixture();b.Version="v2";b.Cases[0].Description="Create a new memory";b.Cases=b.Cases[1:];b.Cases=append(b.Cases,Case{ID:"e",Description:"Relate memories",ExpectedAction:consolidation.ActionRelate,ExpectedTargetIDs:[]string{"m1"}})
	d,err:=DiffDatasets(a,b);if err!=nil{t.Fatal(err)}
	if len(d.Added)!=1||d.Added[0]!="e"||len(d.Removed)!=1||d.Removed[0]!="a"||len(d.Changed)!=0{t.Fatalf("unexpected diff: %+v",d)}
}

func TestSplitDatasetIsDeterministicAndDisjoint(t *testing.T) {
	d:=governanceFixture();a,err:=SplitDataset(d,"fixed-seed",.5,.25,.25);if err!=nil{t.Fatal(err)}
	b,err:=SplitDataset(d,"fixed-seed",.5,.25,.25);if err!=nil{t.Fatal(err)}
	if len(a.Train.Cases)!=len(b.Train.Cases)||len(a.Validation.Cases)!=len(b.Validation.Cases)||len(a.Test.Cases)!=len(b.Test.Cases){t.Fatal("split is not deterministic")}
	seen:=map[string]bool{};for _,part:=range []Dataset{a.Train,a.Validation,a.Test}{for _,c:=range part.Cases{if seen[c.ID]{t.Fatalf("case %q appears in multiple splits",c.ID)};seen[c.ID]=true}}
	if len(seen)!=len(d.Cases){t.Fatalf("lost cases: got %d",len(seen))}
}
