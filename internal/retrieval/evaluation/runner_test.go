package evaluation

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/adapters/sqlitecore"
)

type recordingSearcher struct {
	inputs []application.RetrievalInput
	results []application.RetrievalResult
	err error
}

func (s *recordingSearcher) Search(_ context.Context, input application.RetrievalInput) (application.RetrievalResult, error) {
	s.inputs = append(s.inputs, input)
	if s.err != nil { return application.RetrievalResult{}, s.err }
	return s.results[len(s.inputs)-1], nil
}

func TestRunUsesRetrievalServiceAndPreservesConfigurationAndRouteTrace(t *testing.T) {
	scope := domain.Scope{Type:domain.ScopeProject, ID:"project-benchmark"}
	searcher := &recordingSearcher{results:[]application.RetrievalResult{
		{Items:[]application.RetrievalItem{
			{Memory:domain.Memory{ID:"m2"},MatchedRoutes:[]string{"fts5","semantic"}},
			{Memory:domain.Memory{ID:"m1"},MatchedRoutes:[]string{"semantic"},Depth:1},
		}},
		{Items:[]application.RetrievalItem{{Memory:domain.Memory{ID:"m3"},MatchedRoutes:[]string{"fts5"}}}},
	}}
	config := RunnerConfig{VisibleScopes:[]domain.Scope{scope},TopK:7,CandidateLimit:31,RRFConstant:75,MaxGraphDepth:2,MaxNeighborsPerNode:9,TokenBudget:400,IncludeArchived:true}
	result,err:=Run(context.Background(),searcher,fixtureDataset(),DatasetKindSynthetic,config,[]int{1,2})
	if err!=nil { t.Fatal(err) }
	if len(searcher.inputs)!=2 || searcher.inputs[0].Query!=fixtureDataset().Cases[0].Query || searcher.inputs[1].Query!=fixtureDataset().Cases[1].Query {
		t.Fatalf("unexpected retrieval requests: %+v",searcher.inputs)
	}
	got:=searcher.inputs[0]
	if got.TopK!=7 || got.CandidateLimit!=31 || got.RRFConstant!=75 || got.MaxGraphDepth!=2 || got.MaxNeighborsPerNode!=9 || got.TokenBudget!=400 || !got.IncludeArchived {
		t.Fatalf("retrieval config not forwarded: %+v",got)
	}
	if result.Report.Metrics.Queries!=2 || result.Report.DatasetKind!=DatasetKindSynthetic || len(result.Predictions)!=2 {
		t.Fatalf("unexpected benchmark result: %+v",result)
	}
	if strings.Join(result.Predictions[0].RankedMemoryIDs,",")!="m2,m1" { t.Fatalf("rank order not preserved: %+v",result.Predictions[0]) }
	trace:=result.Traces[0]
	if trace.RouteHits["fts5"]!=1 || trace.RouteHits["semantic"]!=2 || trace.GraphExpansionHits!=1 {
		t.Fatalf("route/graph provenance missing: %+v",trace)
	}
}

func TestRunNormalizesServiceDefaults(t *testing.T) {
	searcher:=&recordingSearcher{results:[]application.RetrievalResult{{Items:[]application.RetrievalItem{}},{Items:[]application.RetrievalItem{}}}}
	result,err:=Run(context.Background(),searcher,fixtureDataset(),DatasetKindSynthetic,RunnerConfig{VisibleScopes:[]domain.Scope{{Type:domain.ScopePersonal}}},[]int{1})
	if err!=nil { t.Fatal(err) }
	if result.Config.TopK!=20 || result.Config.CandidateLimit!=100 || result.Config.RRFConstant!=60 || result.Config.MaxGraphDepth!=1 || result.Config.MaxNeighborsPerNode!=5 {
		t.Fatalf("defaults not normalized: %+v",result.Config)
	}
}

func TestRunRejectsInvalidInputsAndPropagatesRetrievalFailure(t *testing.T) {
	if _,err:=Run(context.Background(),nil,fixtureDataset(),DatasetKindSynthetic,RunnerConfig{VisibleScopes:[]domain.Scope{{Type:domain.ScopePersonal}}},[]int{1});err==nil { t.Fatal("expected nil searcher rejection") }
	searcher:=&recordingSearcher{err:errors.New("backend unavailable")}
	_,err:=Run(context.Background(),searcher,fixtureDataset(),DatasetKindSynthetic,RunnerConfig{VisibleScopes:[]domain.Scope{{Type:domain.ScopePersonal}}},[]int{1})
	if err==nil || !strings.Contains(err.Error(),"q1") { t.Fatalf("expected case-scoped error, got %v",err) }
}

func TestLoadManifestValidatesAndNormalizesContract(t *testing.T) {
	manifest,err:=LoadManifest(strings.NewReader(`{"version":"retrieval-runner-v1","dataset_kind":"synthetic","cutoffs":[1,5,10],"retrieval":{"visible_scopes":[{"Type":"project","ID":"p1"}],"top_k":10}}`))
	if err!=nil { t.Fatal(err) }
	if manifest.Version!="retrieval-runner-v1" || manifest.Config.TopK!=10 || len(manifest.Cutoffs)!=3 { t.Fatalf("unexpected manifest: %+v",manifest) }
	for _,raw:=range []string{
		`{"version":"v1","dataset_kind":"other","cutoffs":[1],"retrieval":{"visible_scopes":[{"Type":"personal","ID":""}]}}`,
		`{"version":"v1","dataset_kind":"synthetic","cutoffs":[1,1],"retrieval":{"visible_scopes":[{"Type":"personal","ID":""}]}}`,
		`{"version":"v1","dataset_kind":"synthetic","cutoffs":[1],"retrieval":{"visible_scopes":[]}}`,
		`{"version":"v1","dataset_kind":"synthetic","cutoffs":[1],"retrieval":{"visible_scopes":[{"Type":"personal","ID":""}]},"unknown":true}`,
	} {
		if _,err:=LoadManifest(strings.NewReader(raw));err==nil { t.Fatalf("expected invalid manifest rejection: %s",raw) }
	}
}

func TestRunAgainstRealCoreRetrievalService(t *testing.T) {
	ctx:=context.Background()
	store,err:=sqlitecore.Open(ctx,filepath.Join(t.TempDir(),"retrieval-benchmark.db"))
	if err!=nil { t.Fatal(err) }
	defer store.Close()
	scope:=domain.Scope{Type:domain.ScopeProject,ID:"benchmark-project"}
	memory:=domain.Memory{ID:"benchmark-memory-1",Type:"fact",Content:"Hippora retrieval benchmark integration anchor",Scope:scope,Importance:0.8,Confidence:0.9,Status:domain.MemoryActive}
	if err:=store.CreateMemory(ctx,memory);err!=nil { t.Fatal(err) }
	dataset:=Dataset{Version:"integration-v1",Cases:[]Case{{ID:"integration-q1",Query:"Hippora retrieval benchmark integration",RelevantMemoryIDs:[]string{"benchmark-memory-1"}}}}
	result,err:=Run(ctx,application.NewRetrievalService(store),dataset,DatasetKindSynthetic,RunnerConfig{VisibleScopes:[]domain.Scope{scope},TopK:5,DisableGraphExpansion:true},[]int{1,5})
	if err!=nil { t.Fatal(err) }
	if len(result.Predictions)!=1 || len(result.Predictions[0].RankedMemoryIDs)==0 || result.Predictions[0].RankedMemoryIDs[0]!="benchmark-memory-1" {
		t.Fatalf("real RetrievalService did not return expected memory: %+v",result.Predictions)
	}
	if result.Traces[0].RouteHits["fts5"]!=1 { t.Fatalf("expected FTS5 provenance: %+v",result.Traces[0]) }
}
