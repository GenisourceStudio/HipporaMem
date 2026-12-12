// Command eval-vector-ann compares Exact SQLite Vector Route with the
// filter-aware HNSW route using a real, manifest-pinned Ollama Embedder.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hippora/internal/adapters/hnswvector"
	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitevector"
	"hippora/internal/adapters/vectorbridge"
	"hippora/internal/adapters/vectorroute"
	"hippora/internal/benchmark"
	"hippora/internal/core/domain"
	retrievaleval "hippora/internal/retrieval/evaluation"
)

type stringList []string
func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(value string) error {
	if strings.TrimSpace(value)=="" { return errors.New("scope value cannot be empty") }
	*s=append(*s,value)
	return nil
}

type options struct {
	DBPath string
	DatasetPath string
	DatasetKind benchmark.DatasetKind
	OllamaURL string
	Model string
	Scopes []domain.Scope
	IncludeArchived bool
	TopK int
	Cutoffs []int
	Timeout time.Duration
	HNSW hnswvector.Options
	MinSimilarity float64
}

type latencySummary struct {
	Samples int `json:"samples"`
	MeanMS float64 `json:"mean_ms"`
	P50MS float64 `json:"p50_ms"`
	P95MS float64 `json:"p95_ms"`
	P99MS float64 `json:"p99_ms"`
	MinMS float64 `json:"min_ms"`
	MaxMS float64 `json:"max_ms"`
}

type memorySnapshot struct {
	HeapAllocBytes uint64 `json:"heap_alloc_bytes"`
	HeapInuseBytes uint64 `json:"heap_inuse_bytes"`
	HeapSysBytes uint64 `json:"heap_sys_bytes"`
	TotalAllocBytes uint64 `json:"total_alloc_bytes"`
	SysBytes uint64 `json:"sys_bytes"`
	MaxRSSBytes uint64 `json:"max_rss_bytes,omitempty"`
	MaxRSSAvailable bool `json:"max_rss_available"`
}

type resourceReport struct {
	Before memorySnapshot `json:"before_hnsw_build"`
	After memorySnapshot `json:"after_hnsw_build"`
	HeapAllocDeltaBytes int64 `json:"heap_alloc_delta_bytes"`
	TotalAllocDeltaBytes uint64 `json:"total_alloc_delta_bytes"`
}

type evaluationReport struct {
	SchemaVersion string `json:"schema_version"`
	CreatedAt time.Time `json:"created_at"`
	Environment struct {
		GOOS string `json:"goos"`
		GOARCH string `json:"goarch"`
		NumCPU int `json:"num_cpu"`
		GoVersion string `json:"go_version"`
	} `json:"environment"`
	Model struct {
		Name string `json:"name"`
		ID string `json:"id"`
		Dimensions int `json:"dimensions"`
		APIEndpoint string `json:"api_endpoint"`
	} `json:"model"`
	Dataset struct {
		Version string `json:"version"`
		Kind benchmark.DatasetKind `json:"kind"`
		Fingerprint string `json:"fingerprint"`
		Queries int `json:"queries"`
	} `json:"dataset"`
	Corpus struct {
		ModelVectorCount int `json:"model_vector_count"`
		VisibleVectorCount int `json:"visible_vector_count"`
		Scopes []domain.Scope `json:"visible_scopes"`
		IncludeArchived bool `json:"include_archived"`
	} `json:"corpus"`
	Config struct {
		TopK int `json:"top_k"`
		Cutoffs []int `json:"cutoffs"`
		HNSW hnswvector.Options `json:"hnsw"`
		MinSimilarity float64 `json:"min_similarity"`
	} `json:"config"`
	Index struct {
		HNSWRebuildMS float64 `json:"hnsw_rebuild_ms"`
		Resources resourceReport `json:"resources"`
	} `json:"index"`
	Timings struct {
		WarmupMS float64 `json:"warmup_ms"`
		Embedding latencySummary `json:"embedding"`
		ExactSearch latencySummary `json:"exact_search"`
		HNSWSearch latencySummary `json:"hnsw_search"`
	} `json:"timings"`
	Quality struct {
		ExactAgainstLabels retrievaleval.Metrics `json:"exact_against_labels"`
		HNSWAgainstLabels retrievaleval.Metrics `json:"hnsw_against_labels"`
		HNSWAgainstExact retrievaleval.Metrics `json:"hnsw_against_exact_ground_truth"`
	} `json:"quality"`
}

func main() {
	var rawScopes stringList
	dbPath:=flag.String("db","","existing HipporaMem Core database (read-only)")
	datasetPath:=flag.String("dataset","","retrieval dataset JSONL with relevant_memory_ids")
	datasetKind:=flag.String("dataset-kind",string(benchmark.DatasetKindHumanCurated),"synthetic or human_curated")
	ollamaURL:=flag.String("ollama-url",ollama.DefaultBaseURL,"Ollama base URL")
	model:=flag.String("model",ollama.DefaultModel,"installed Ollama embedding model")
	flag.Var(&rawScopes,"scope","visible Scope (repeatable): personal, project:<id>, or agent_private:<id>")
	includeArchived:=flag.Bool("include-archived",false,"include archived Memories in both retrieval paths")
	topK:=flag.Int("top-k",10,"maximum results per query")
	cutoffs:=flag.String("cutoffs","1,5,10","comma-separated evaluation cutoffs")
	timeout:=flag.Duration("timeout",2*time.Minute,"per-request Ollama HTTP timeout")
	m:=flag.Int("hnsw-m",16,"HNSW M")
	levelProbability:=flag.Float64("hnsw-level-probability",0.25,"HNSW level probability")
	efSearch:=flag.Int("hnsw-ef-search",128,"HNSW EfSearch")
	minSimilarity:=flag.Float64("min-similarity",-1,"minimum cosine similarity for both routes")
	outPath:=flag.String("out","","optional JSON report path (refuses to overwrite)")
	flag.Parse()

	scopes,err:=parseScopes(rawScopes)
	if err!=nil { fmt.Fprintln(os.Stderr,err); os.Exit(2) }
	parsedCutoffs,err:=parseCutoffs(*cutoffs)
	if err!=nil { fmt.Fprintln(os.Stderr,err); os.Exit(2) }
	kind:=benchmark.DatasetKind(strings.TrimSpace(*datasetKind))
	if err:=benchmark.ValidateDatasetKind(kind);err!=nil { fmt.Fprintln(os.Stderr,err); os.Exit(2) }
	opts:=options{
		DBPath:*dbPath, DatasetPath:*datasetPath, DatasetKind:kind,
		OllamaURL:*ollamaURL, Model:*model, Scopes:scopes,
		IncludeArchived:*includeArchived, TopK:*topK, Cutoffs:parsedCutoffs,
		Timeout:*timeout,
		HNSW:hnswvector.Options{M:*m,LevelProbability:*levelProbability,EfSearch:*efSearch},
		MinSimilarity:*minSimilarity,
	}
	ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM)
	defer stop()
	report,err:=evaluate(ctx,opts)
	if err!=nil { fmt.Fprintln(os.Stderr,"vector ANN evaluation:",err); os.Exit(1) }
	encoded,err:=json.MarshalIndent(report,"","  ")
	if err!=nil { fmt.Fprintln(os.Stderr,err); os.Exit(1) }
	encoded=append(encoded,'\n')
	if *outPath=="" {
		if _,err:=os.Stdout.Write(encoded);err!=nil { fmt.Fprintln(os.Stderr,err); os.Exit(1) }
		return
	}
	if err:=writeExclusive(*outPath,encoded);err!=nil { fmt.Fprintln(os.Stderr,err); os.Exit(1) }
}

func parseScopes(values []string) ([]domain.Scope,error) {
	if len(values)==0 { return nil,errors.New("at least one -scope is required (repeat for multiple visible Scopes)") }
	out:=make([]domain.Scope,0,len(values))
	seen:=map[domain.Scope]bool{}
	for _,value:=range values {
		var scope domain.Scope
		if value=="personal" {
			scope=domain.Scope{Type:domain.ScopePersonal}
		} else {
			parts:=strings.SplitN(value,":",2)
			if len(parts)!=2 { return nil,fmt.Errorf("invalid Scope %q; use personal, project:<id>, or agent_private:<id>",value) }
			scope=domain.Scope{Type:domain.ScopeType(parts[0]),ID:parts[1]}
		}
		if err:=scope.Validate();err!=nil { return nil,fmt.Errorf("invalid Scope %q: %w",value,err) }
		if seen[scope] { return nil,fmt.Errorf("duplicate Scope %q",value) }
		seen[scope]=true
		out=append(out,scope)
	}
	return out,nil
}

func parseCutoffs(value string) ([]int,error) {
	parts:=strings.Split(value,",")
	out:=make([]int,0,len(parts))
	seen:=map[int]bool{}
	for _,part:=range parts {
		k,err:=strconv.Atoi(strings.TrimSpace(part))
		if err!=nil||k<1||k>1000 { return nil,fmt.Errorf("invalid metric cutoff %q (must be 1..1000)",part) }
		if seen[k] { return nil,fmt.Errorf("duplicate metric cutoff %d",k) }
		seen[k]=true
		out=append(out,k)
	}
	sort.Ints(out)
	return out,nil
}

func evaluate(ctx context.Context, opts options) (evaluationReport,error) {
	var report evaluationReport
	if strings.TrimSpace(opts.DBPath)==""||strings.TrimSpace(opts.DatasetPath)=="" { return report,errors.New("-db and -dataset are required") }
	if len(opts.Scopes)==0 { return report,errors.New("at least one visible Scope is required") }
	for _,scope:=range opts.Scopes { if err:=scope.Validate();err!=nil{return report,err} }
	if opts.TopK<1||opts.TopK>1000 { return report,errors.New("top-k must be within [1,1000]") }
	if opts.Timeout<=0 { return report,errors.New("timeout must be positive") }
	if opts.MinSimilarity < -1 || opts.MinSimilarity > 1 || math.IsNaN(opts.MinSimilarity) { return report,errors.New("minimum similarity must be within [-1,1]") }
	if len(opts.Cutoffs)==0 { return report,errors.New("at least one cutoff is required") }
	for _,k:=range opts.Cutoffs { if k<1||k>opts.TopK { return report,fmt.Errorf("cutoff %d must be within [1,top-k]",k) } }
	if err:=benchmark.ValidateDatasetKind(opts.DatasetKind);err!=nil{return report,err}

	datasetFile,err:=os.Open(opts.DatasetPath)
	if err!=nil{return report,fmt.Errorf("open retrieval dataset: %w",err)}
	dataset,err:=retrievaleval.LoadJSONL(datasetFile)
	closeErr:=datasetFile.Close()
	if err!=nil{return report,err}
	if closeErr!=nil{return report,closeErr}

	info,err:=os.Stat(opts.DBPath)
	if err!=nil{return report,fmt.Errorf("stat existing Core database: %w",err)}
	if !info.Mode().IsRegular(){return report,errors.New("Core database path must be an existing regular file")}
	core,err:=sqlitecore.OpenReadOnly(ctx,opts.DBPath)
	if err!=nil{return report,fmt.Errorf("open Core database read-only: %w",err)}
	defer core.Close()
	index,err:=sqlitevector.OpenReadOnly(ctx,opts.DBPath)
	if err!=nil{return report,fmt.Errorf("open SQLite Vector Index read-only: %w",err)}
	defer index.Close()

	embedder:=ollama.NewEmbedder(ollama.Options{BaseURL:opts.OllamaURL,Model:opts.Model,Timeout:opts.Timeout})
	if err:=embedder.Initialize(ctx);err!=nil{return report,fmt.Errorf("initialize Ollama model identity: %w",err)}
	modelID:=embedder.ID()
	modelVectorCount,err:=index.CountCurrentVectorsByModel(ctx,modelID)
	if err!=nil{return report,err}
	if modelVectorCount==0{return report,fmt.Errorf("no persisted vectors found for model namespace %q; index the existing Memories with this exact Ollama model manifest first",modelID)}
	visibleVectorCount,err:=index.CountVectors(ctx,modelID,opts.Scopes,opts.IncludeArchived)
	if err!=nil{return report,err}
	if visibleVectorCount==0{return report,errors.New("no current vectors are visible in the requested Scope/lifecycle filter")}

	bridge,err:=vectorbridge.New(embedder)
	if err!=nil{return report,err}
	exactRoute,err:=vectorroute.New(bridge,index,core)
	if err!=nil{return report,err}
	annBefore:=readMemorySnapshot()
	rebuildStarted:=time.Now()
	annIndex,err:=hnswvector.Open(ctx,index,index,bridge,opts.HNSW)
	if err!=nil{return report,fmt.Errorf("rebuild HNSW from persisted model vectors: %w",err)}
	rebuildDuration:=time.Since(rebuildStarted)
	annAfter:=readMemorySnapshot()
	annRoute,err:=vectorroute.New(bridge,annIndex,core)
	if err!=nil{return report,err}
	exactRoute.WithMinimumSimilarity(opts.MinSimilarity)
	annRoute.WithMinimumSimilarity(opts.MinSimilarity)

	requestFor:=func(query string)domain.MemorySearchRequest{
		return domain.MemorySearchRequest{Query:query,VisibleScopes:opts.Scopes,IncludeArchived:opts.IncludeArchived,Limit:opts.TopK}
	}
	warmupStarted:=time.Now()
	warmupVector,err:=bridge.Embed(ctx,dataset.Cases[0].Query)
	if err!=nil{return report,fmt.Errorf("warm up Ollama query embedding: %w",err)}
	warmupRequest:=requestFor(dataset.Cases[0].Query)
	if _,err:=exactRoute.SearchWithVector(ctx,warmupRequest,warmupVector);err!=nil{return report,fmt.Errorf("warm up Exact route: %w",err)}
	if _,err:=annRoute.SearchWithVector(ctx,warmupRequest,warmupVector);err!=nil{return report,fmt.Errorf("warm up HNSW route: %w",err)}
	warmupDuration:=time.Since(warmupStarted)

	exactPredictions:=make([]retrievaleval.Prediction,0,len(dataset.Cases))
	annPredictions:=make([]retrievaleval.Prediction,0,len(dataset.Cases))
	exactTimes:=make([]time.Duration,0,len(dataset.Cases))
	annTimes:=make([]time.Duration,0,len(dataset.Cases))
	embedTimes:=make([]time.Duration,0,len(dataset.Cases))
	for _,benchmarkCase:=range dataset.Cases {
		if err:=ctx.Err();err!=nil{return report,err}
		embedStarted:=time.Now()
		queryVector,err:=bridge.Embed(ctx,benchmarkCase.Query)
		embedTimes=append(embedTimes,time.Since(embedStarted))
		if err!=nil{return report,fmt.Errorf("embed benchmark query %q: %w",benchmarkCase.ID,err)}
		request:=requestFor(benchmarkCase.Query)

		exactStarted:=time.Now()
		exactMemories,err:=exactRoute.SearchWithVector(ctx,request,queryVector)
		exactTimes=append(exactTimes,time.Since(exactStarted))
		if err!=nil{return report,fmt.Errorf("Exact search for case %q: %w",benchmarkCase.ID,err)}
		annStarted:=time.Now()
		annMemories,err:=annRoute.SearchWithVector(ctx,request,queryVector)
		annTimes=append(annTimes,time.Since(annStarted))
		if err!=nil{return report,fmt.Errorf("HNSW search for case %q: %w",benchmarkCase.ID,err)}

		exactPredictions=append(exactPredictions,retrievaleval.Prediction{CaseID:benchmarkCase.ID,RankedMemoryIDs:memoryIDs(exactMemories)})
		annPredictions=append(annPredictions,retrievaleval.Prediction{CaseID:benchmarkCase.ID,RankedMemoryIDs:memoryIDs(annMemories)})
	}

	exactReport,err:=retrievaleval.BuildReport(dataset,exactPredictions,opts.DatasetKind,opts.Cutoffs)
	if err!=nil{return report,fmt.Errorf("evaluate Exact results: %w",err)}
	annReport,err:=retrievaleval.BuildReport(dataset,annPredictions,opts.DatasetKind,opts.Cutoffs)
	if err!=nil{return report,fmt.Errorf("evaluate HNSW results: %w",err)}
	referenceCases:=make([]retrievaleval.Case,len(dataset.Cases))
	for i,benchmarkCase:=range dataset.Cases {
		relevant:=append([]string(nil),exactPredictions[i].RankedMemoryIDs...)
		if len(relevant)==0 { relevant=[]string{"__no_exact_results__:"+benchmarkCase.ID} }
		referenceCases[i]=retrievaleval.Case{ID:benchmarkCase.ID,Query:benchmarkCase.Query,RelevantMemoryIDs:relevant}
	}
	referenceDataset:=retrievaleval.Dataset{Version:dataset.Version+"-exact-ground-truth",Cases:referenceCases}
	annVsExact,err:=retrievaleval.Evaluate(referenceDataset,annPredictions,opts.Cutoffs)
	if err!=nil{return report,fmt.Errorf("evaluate HNSW against Exact ground truth: %w",err)}
	fingerprint,err:=retrievaleval.DatasetFingerprint(dataset)
	if err!=nil{return report,err}

	report.SchemaVersion="vector-ann-evaluation-v1"
	report.CreatedAt=time.Now().UTC()
	report.Environment.GOOS=runtime.GOOS
	report.Environment.GOARCH=runtime.GOARCH
	report.Environment.NumCPU=runtime.NumCPU()
	report.Environment.GoVersion=runtime.Version()
	report.Model.Name=opts.Model
	report.Model.ID=modelID
	report.Model.Dimensions=embedder.Dim()
	report.Model.APIEndpoint="/api/embed"
	report.Dataset.Version=dataset.Version
	report.Dataset.Kind=opts.DatasetKind
	report.Dataset.Fingerprint=fingerprint
	report.Dataset.Queries=len(dataset.Cases)
	report.Corpus.ModelVectorCount=modelVectorCount
	report.Corpus.VisibleVectorCount=visibleVectorCount
	report.Corpus.Scopes=append([]domain.Scope(nil),opts.Scopes...)
	report.Corpus.IncludeArchived=opts.IncludeArchived
	report.Config.TopK=opts.TopK
	report.Config.Cutoffs=append([]int(nil),opts.Cutoffs...)
	report.Config.HNSW=opts.HNSW
	report.Config.MinSimilarity=opts.MinSimilarity
	report.Index.HNSWRebuildMS=float64(rebuildDuration)/float64(time.Millisecond)
	report.Index.Resources=resourceReport{
		Before:annBefore,After:annAfter,
		HeapAllocDeltaBytes:int64(annAfter.HeapAllocBytes)-int64(annBefore.HeapAllocBytes),
		TotalAllocDeltaBytes:annAfter.TotalAllocBytes-annBefore.TotalAllocBytes,
	}
	report.Timings.WarmupMS=float64(warmupDuration)/float64(time.Millisecond)
	report.Timings.Embedding=summarize(embedTimes)
	report.Timings.ExactSearch=summarize(exactTimes)
	report.Timings.HNSWSearch=summarize(annTimes)
	report.Quality.ExactAgainstLabels=exactReport.Metrics
	report.Quality.HNSWAgainstLabels=annReport.Metrics
	report.Quality.HNSWAgainstExact=annVsExact
	return report,nil
}

func memoryIDs(memories []domain.Memory)[]string {
	out:=make([]string,len(memories))
	for i,memory:=range memories { out[i]=string(memory.ID) }
	return out
}

func summarize(samples []time.Duration)latencySummary {
	result:=latencySummary{Samples:len(samples)}
	if len(samples)==0{return result}
	values:=make([]float64,len(samples))
	total:=0.0
	for i,sample:=range samples {
		ms:=float64(sample)/float64(time.Millisecond)
		values[i]=ms
		total+=ms
	}
	sort.Float64s(values)
	quantile:=func(p float64)float64{
		index:=int(math.Ceil(p*float64(len(values))))-1
		if index<0{index=0};if index>=len(values){index=len(values)-1}
		return values[index]
	}
	result.MeanMS=total/float64(len(values))
	result.P50MS=quantile(0.50)
	result.P95MS=quantile(0.95)
	result.P99MS=quantile(0.99)
	result.MinMS=values[0]
	result.MaxMS=values[len(values)-1]
	return result
}

func readMemorySnapshot()memorySnapshot {
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	result:=memorySnapshot{
		HeapAllocBytes:stats.HeapAlloc,
		HeapInuseBytes:stats.HeapInuse,
		HeapSysBytes:stats.HeapSys,
		TotalAllocBytes:stats.TotalAlloc,
		SysBytes:stats.Sys,
	}
	if rss,ok:=processMaxRSSBytes();ok {
		result.MaxRSSBytes=rss
		result.MaxRSSAvailable=true
	}
	return result
}

func writeExclusive(path string,data []byte)error {
	absolute,err:=filepath.Abs(path)
	if err!=nil{return err}
	if _,err:=os.Stat(absolute);err==nil{return fmt.Errorf("refusing to overwrite existing report %q",path)} else if !os.IsNotExist(err){return err}
	if err:=os.MkdirAll(filepath.Dir(absolute),0o700);err!=nil{return err}
	file,err:=os.OpenFile(absolute,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0o600)
	if err!=nil{return fmt.Errorf("create evaluation report: %w",err)}
	if _,err:=file.Write(data);err!=nil{_=file.Close();_=os.Remove(absolute);return err}
	if err:=file.Sync();err!=nil{_=file.Close();_=os.Remove(absolute);return err}
	return file.Close()
}
