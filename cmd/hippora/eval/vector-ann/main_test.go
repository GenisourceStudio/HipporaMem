package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"hippora/internal/adapters/hnswvector"
	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitevector"
	"hippora/internal/adapters/vectorbridge"
	"hippora/internal/adapters/vectorroute"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/benchmark"
)

func TestEvaluateRealOllamaNativeEndpointAndHNSWAgainstExact(t *testing.T){
	const digest="sha256:eval-fixture-model-digest"
	var mu sync.Mutex
	embedCalls:=0
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		switch {
		case r.Method==http.MethodGet&&r.URL.Path=="/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"models":[]map[string]string{{"name":"test-embed:latest","digest":digest}}})
		case r.Method==http.MethodPost&&r.URL.Path=="/api/embed":
			var request struct{Model string `json:"model"`;Input string `json:"input"`}
			if err:=json.NewDecoder(r.Body).Decode(&request);err!=nil{http.Error(w,err.Error(),400);return}
			if request.Model!="test-embed"{http.Error(w,"unexpected model",400);return}
			mu.Lock();embedCalls++;mu.Unlock()
			vector:=[]float64{1,0}
			if strings.Contains(request.Input,"beta"){vector=[]float64{0,1}}
			_ = json.NewEncoder(w).Encode(map[string]any{"model":"test-embed","embeddings":[][]float64{vector},"total_duration":int64(1000),"load_duration":int64(100)})
		default:http.NotFound(w,r)
		}
	}))
	defer server.Close()

	ctx:=context.Background()
	dbPath:=filepath.Join(t.TempDir(),"evaluation.db")
	core,err:=sqlitecore.Open(ctx,dbPath);if err!=nil{t.Fatal(err)}
	index,err:=sqlitevector.Open(ctx,dbPath);if err!=nil{_=core.Close();t.Fatal(err)}
	embedder:=ollama.NewEmbedder(ollama.Options{BaseURL:server.URL,Model:"test-embed",Timeout:time.Second})
	if err:=embedder.Initialize(ctx);err!=nil{t.Fatal(err)}
	bridge,err:=vectorbridge.New(embedder);if err!=nil{t.Fatal(err)}
	route,err:=vectorroute.New(bridge,index,core);if err!=nil{t.Fatal(err)}
	memories:=coreapp.NewMemoryService(core,nil,route)
	scope:=domain.Scope{Type:domain.ScopeProject,ID:"eval-project"}
	relevant,err:=memories.Create(ctx,coreapp.CreateMemoryInput{Type:"fact",Content:"alpha relevant memory",Scope:scope,Importance:.8,Confidence:.95,IdempotencyKey:"eval-alpha"})
	if err!=nil{t.Fatal(err)}
	_,err=memories.Create(ctx,coreapp.CreateMemoryInput{Type:"fact",Content:"beta unrelated memory",Scope:scope,Importance:.5,Confidence:.95,IdempotencyKey:"eval-beta"})
	if err!=nil{t.Fatal(err)}
	if err:=index.Close();err!=nil{t.Fatal(err)}
	if err:=core.Close();err!=nil{t.Fatal(err)}

	datasetPath:=filepath.Join(t.TempDir(),"dataset.jsonl")
	datasetLine:=fmt.Sprintf("{\"version\":\"real-ollama-fixture-v1\",\"case\":{\"id\":\"q1\",\"query\":\"alpha query\",\"relevant_memory_ids\":[%q]}}\n",string(relevant.Memory.ID))
	if err:=os.WriteFile(datasetPath,[]byte(datasetLine),0o600);err!=nil{t.Fatal(err)}
	report,err:=evaluate(ctx,options{
		DBPath:dbPath,DatasetPath:datasetPath,DatasetKind:benchmark.DatasetKindHumanCurated,
		OllamaURL:server.URL,Model:"test-embed",
		Scopes:[]domain.Scope{scope},TopK:2,Cutoffs:[]int{1,2},Timeout:time.Second,
		HNSW: structOptions(),
		MinSimilarity:-1,
	})
	if err!=nil{t.Fatal(err)}
	if report.Model.ID!="ollama:test-embed:latest@"+digest{t.Fatalf("model ID=%q",report.Model.ID)}
	if report.Model.Dimensions!=2{t.Fatalf("dimensions=%d",report.Model.Dimensions)}
	if report.Corpus.ModelVectorCount!=2||report.Corpus.VisibleVectorCount!=2{t.Fatalf("corpus=%+v",report.Corpus)}
	if report.Quality.ExactAgainstLabels.AtK[0].Recall!=1||report.Quality.HNSWAgainstLabels.AtK[0].Recall!=1{t.Fatalf("quality exact=%+v hnsw=%+v",report.Quality.ExactAgainstLabels,report.Quality.HNSWAgainstLabels)}
	if report.Quality.HNSWAgainstExact.AtK[0].Recall!=0.5||report.Quality.HNSWAgainstExact.AtK[1].Recall!=1{t.Fatalf("HNSW vs Exact=%+v",report.Quality.HNSWAgainstExact)}
	if report.Timings.Embedding.Samples!=1||report.Timings.ExactSearch.Samples!=1||report.Timings.HNSWSearch.Samples!=1{t.Fatalf("timings=%+v",report.Timings)}
	mu.Lock();calls:=embedCalls;mu.Unlock()
	if calls<4{t.Fatalf("native Ollama embed calls=%d, want seed + warmup + query calls",calls)}
}

func TestParseScopesAndCutoffs(t *testing.T){
	scopes,err:=parseScopes([]string{"project:p1","personal"});if err!=nil{t.Fatal(err)}
	if len(scopes)!=2||scopes[0].ID!="p1"||scopes[1].Type!=domain.ScopePersonal{t.Fatalf("scopes=%+v",scopes)}
	if _,err:=parseScopes([]string{"project:p1","project:p1"});err==nil{t.Fatal("duplicate Scope must be rejected")}
	cutoffs,err:=parseCutoffs("10,1,5");if err!=nil{t.Fatal(err)}
	if fmt.Sprint(cutoffs)!="[1 5 10]"{t.Fatalf("cutoffs=%v",cutoffs)}
	if _,err:=parseCutoffs("1,1");err==nil{t.Fatal("duplicate cutoff must be rejected")}
}

func structOptions() hnswvector.Options {
	return hnswvector.Options{M:16,LevelProbability:.25,EfSearch:128}
}
