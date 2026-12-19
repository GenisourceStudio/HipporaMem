package application

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

const (
	defaultRRFConstant = 60
	maxRetrievalTopK = 100
	maxRouteCandidateLimit = 1000
)

type TokenEstimator func(string) int

type RetrievalService struct {
	store ports.CoreStorage
	routes []ports.MemorySearchRoute
	reranker ports.MemoryReranker
	estimateTokens TokenEstimator
	intentWeighting bool
}

// WithIntentWeighting enables intent-weighted RRF (WHY/WHEN/ENTITY). Default
// false: GENERAL weights (all 1.0) = current behavior.
func (s *RetrievalService) WithIntentWeighting(on bool) *RetrievalService {
	if s != nil { s.intentWeighting = on }
	return s
}

type RetrievalInput struct {
	Query string
	VisibleScopes []domain.Scope
	IncludeArchived bool
	// AsOf, when set, keeps only Memories whose factual validity window covers
	// the instant: ValidFrom (if set) must not be after AsOf and ValidUntil
	// (if set) must not be before AsOf. Memories with nil bounds are open-ended.
	// This is valid time (fact validity), distinct from system-time fields.
	AsOf *time.Time
	// RecencyHalfLifeDays enables exponential recency decay as a score
	// multiplier (2^(-ageDays/halfLife)) when > 0. It is opt-in: default 0
	// keeps the deterministic RRF/Importance/UpdatedAt ordering unchanged.
	// Decay ranks older facts lower without expiring them (MEM-008).
	RecencyHalfLifeDays float64
	DisableGraphExpansion bool
	TopK int
	CandidateLimit int
	RRFConstant int
	MaxGraphDepth int
	MaxNeighborsPerNode int
	TokenBudget int
	// Intent optionally overrides the auto-detected query intent
	// ("why"|"when"|"entity"|"general"). Empty = auto-detect from the query.
	Intent string
}

type RetrievalItem struct {
	Memory domain.Memory
	Score float64
	Depth int
	MatchedRoutes []string
	RelationIDs []domain.RelationID
}

type ContextBundle struct {
	Text string
	MemoryIDs []domain.MemoryID
	EstimatedTokens int
	TokenBudget int
	Truncated bool
}

type RetrievalResult struct {
	Items []RetrievalItem
	Context ContextBundle
}

type fts5SearchRoute struct { store ports.CoreStorage }

func (r fts5SearchRoute) Name() string { return "fts5" }
func (r fts5SearchRoute) Search(ctx context.Context,request domain.MemorySearchRequest)([]domain.Memory,error) {
	return r.store.SearchMemories(ctx,request)
}

func NewRetrievalService(store ports.CoreStorage,estimators ...TokenEstimator)*RetrievalService {
	service,_:=NewRetrievalServiceWithRoutes(store,nil,estimators...)
	return service
}

// NewRetrievalServiceWithRoutes installs the canonical FTS5 route plus optional
// independent recall routes (for example, semantic vector retrieval).
// Route names must be stable and unique because they are exposed in result
// provenance through RetrievalItem.MatchedRoutes.
func NewRetrievalServiceWithRoutes(
	store ports.CoreStorage,
	optionalRoutes []ports.MemorySearchRoute,
	estimators ...TokenEstimator,
)(*RetrievalService,error) {
	return NewRetrievalServiceWithRoutesAndReranker(store,optionalRoutes,nil,estimators...)
}

// NewRetrievalServiceWithRoutesAndReranker installs an optional reranker after
// route fusion and graph expansion. A configured reranker must return an exact
// permutation of the supplied candidate IDs; it cannot add or drop Memories.
func NewRetrievalServiceWithRoutesAndReranker(
	store ports.CoreStorage,
	optionalRoutes []ports.MemorySearchRoute,
	reranker ports.MemoryReranker,
	estimators ...TokenEstimator,
)(*RetrievalService,error) {
	if store==nil { return nil,errors.New("Core storage is not configured") }
	estimator:=TokenEstimator(approximateTokens)
	if len(estimators)>0 && estimators[0]!=nil { estimator=estimators[0] }
	routes:=make([]ports.MemorySearchRoute,0,len(optionalRoutes)+1)
	routes=append(routes,fts5SearchRoute{store:store})
	seen:=map[string]bool{"fts5":true}
	for index,route:=range optionalRoutes {
		if route==nil { return nil,fmt.Errorf("retrieval route %d is nil",index) }
		name:=strings.TrimSpace(route.Name())
		if name=="" { return nil,fmt.Errorf("retrieval route %d has no name",index) }
		if seen[name] { return nil,fmt.Errorf("duplicate retrieval route name %q",name) }
		seen[name]=true
		routes=append(routes,route)
	}
	return &RetrievalService{store:store,routes:routes,reranker:reranker,estimateTokens:estimator},nil
}

func (s *RetrievalService) Search(ctx context.Context,input RetrievalInput)(RetrievalResult,error) {
	return s.search(ctx, input, &traceBuilder{})
}

// SearchTraced runs the same retrieval as Search and also returns a
// content-free RetrievalTrace of the decision pipeline (RET-006): routes,
// candidate counts, filter reasons, fusion, graph expansion, reranking and the
// final selection. It never records the query text or Memory content.
func (s *RetrievalService) SearchTraced(ctx context.Context, input RetrievalInput) (RetrievalResult, RetrievalTrace, error) {
	builder := &traceBuilder{on: true, trace: RetrievalTrace{
		QueryHash:     HashQuery(input.Query),
		Scopes:        append([]domain.Scope(nil), input.VisibleScopes...),
		CreatedAt:     time.Now().UTC(),
		RouteCandidates: map[string]int{},
		RouteAccepted:   map[string]int{},
		FilterReasons:   map[string]int{},
	}}
	start := time.Now()
	result, err := s.search(ctx, input, builder)
	if err == nil {
		builder.trace.LatencyMS = time.Since(start).Milliseconds()
		builder.trace.TokenBudget = input.TokenBudget
		builder.trace.EstimatedTokens = result.Context.EstimatedTokens
		builder.trace.Truncated = result.Context.Truncated
		builder.trace.SelectedIDs = selectedIDs(result, input)
	}
	return result, builder.trace, err
}

func selectedIDs(result RetrievalResult, input RetrievalInput) []string {
	ids := make([]string, 0, len(result.Items))
	for _, item := range result.Items {
		ids = append(ids, string(item.Memory.ID))
	}
	return ids
}

func (s *RetrievalService) search(ctx context.Context,input RetrievalInput,trace *traceBuilder)(RetrievalResult,error) {
	if s==nil || s.store==nil { return RetrievalResult{},errors.New("Core storage is not configured") }
	if s.estimateTokens==nil { return RetrievalResult{},errors.New("Core token estimator is not configured") }
	if len(s.routes)==0 { return RetrievalResult{},errors.New("no Retrieval routes are configured") }
	if strings.TrimSpace(input.Query)=="" { return RetrievalResult{},errors.New("retrieval query is required") }
	if len(input.VisibleScopes)==0 { return RetrievalResult{},errors.New("at least one visible scope is required") }
	for _,scope:=range input.VisibleScopes {
		if err:=scope.Validate();err!=nil { return RetrievalResult{},fmt.Errorf("invalid visible scope: %w",err) }
	}

	topK:=input.TopK
	if topK<=0 { topK=20 }
	if topK>maxRetrievalTopK { topK=maxRetrievalTopK }
	rrfConstant:=input.RRFConstant
	if rrfConstant<=0 { rrfConstant=defaultRRFConstant }
	if rrfConstant>10000 { return RetrievalResult{},errors.New("RRF constant must not exceed 10000") }
	candidateLimit:=input.CandidateLimit
	if candidateLimit<=0 { candidateLimit=topK*5 }
	if candidateLimit<topK { candidateLimit=topK }
	if candidateLimit>maxRouteCandidateLimit { candidateLimit=maxRouteCandidateLimit }

	depth:=input.MaxGraphDepth
	if depth<=0 { depth=1 }
	if depth>2 { return RetrievalResult{},errors.New("maximum graph depth is 2") }
	neighbors:=input.MaxNeighborsPerNode
	if neighbors<=0 { neighbors=5 }
	if neighbors>50 { neighbors=50 }

	// Lightweight intent detection: only when intent weighting is enabled.
	resolvedIntent:=IntentGeneral
	intentSource:=""
	if s.intentWeighting {
		resolvedIntent,intentSource=ResolveIntent(input.Intent,input.Query)
		if trace!=nil && trace.on {
			trace.trace.Intent=string(resolvedIntent)
			trace.trace.IntentSource=intentSource
		}
	}
	var intentWeights IntentRouteWeights
	if s.intentWeighting { intentWeights=IntentWeights(resolvedIntent) }

	directLimit:=topK
	if s.reranker!=nil { directLimit=candidateLimit }
	if trace!=nil && trace.on {
		trace.trace.RouteNames = make([]string, 0, len(s.routes))
		for _, route := range s.routes { trace.trace.RouteNames = append(trace.trace.RouteNames, route.Name()) }
	}
	direct,err:=s.recallAndFuse(ctx,input,directLimit,candidateLimit,rrfConstant,intentWeights,trace)
	if err!=nil { return RetrievalResult{},err }
	if trace!=nil && trace.on {
		trace.trace.FusedCount = len(direct)
		for _,it := range direct { trace.trace.FusedIDs = append(trace.trace.FusedIDs, string(it.Memory.ID)) }
	}

	items:=make(map[domain.MemoryID]RetrievalItem,topK*2)
	visited:=make(map[domain.MemoryID]bool,topK*4)
	frontier:=make([]domain.Memory,0,len(direct))
	for _,item:=range direct {
		items[item.Memory.ID]=item
		visited[item.Memory.ID]=true
		frontier=append(frontier,item.Memory)
	}

	graphRank:=0
	for currentDepth:=1;!input.DisableGraphExpansion && currentDepth<=depth && len(frontier)>0;currentDepth++ {
		next:=make([]domain.Memory,0)
		for _,parent:=range frontier {
			outgoing,err:=s.store.ListRelationsFrom(ctx,parent.ID,neighbors)
			if err!=nil { return RetrievalResult{},err }
			incoming,err:=s.store.ListRelationsTo(ctx,parent.ID,neighbors)
			if err!=nil { return RetrievalResult{},err }

			relations:=make([]domain.MemoryRelation,0,len(outgoing)+len(incoming))
			relations=append(relations,outgoing...)
			relations=append(relations,incoming...)
			for _,relation:=range relations {
				neighborID, traversable := domain.RelationTraversalNeighbor(relation, parent.ID)
				if !traversable || visited[neighborID] { continue }

				memory,err:=s.store.GetMemory(ctx,neighborID)
				if err!=nil {
					if errors.Is(err,ports.ErrNotFound) { continue }
					return RetrievalResult{},err
				}
				if !memoryVisible(memory,input.VisibleScopes) || !memorySearchable(memory,input.IncludeArchived) || !memoryValidAt(memory,input.AsOf) { continue }

				visited[neighborID]=true
				graphRank++
				if trace!=nil && trace.on { trace.trace.GraphExpansion++ }
				items[neighborID]=RetrievalItem{
					Memory:memory,
					Score:reciprocalRank(graphRank,rrfConstant)*relation.Weight,
					Depth:currentDepth,
					MatchedRoutes:[]string{"graph"},
					RelationIDs:[]domain.RelationID{relation.ID},
				}
				if currentDepth<depth { next=append(next,memory) }
			}
		}
		frontier=next
	}

	result:=make([]RetrievalItem,0,len(items))
	for _,item:=range items { result=append(result,item) }
	if input.RecencyHalfLifeDays>0 && len(result)>0 {
		now:=time.Now().UTC()
		if input.AsOf!=nil { now=input.AsOf.UTC() }
		for i:=range result {
			updated:=result[i].Memory.UpdatedAt
			if updated.IsZero() { updated=result[i].Memory.CreatedAt }
			ageDays:=now.Sub(updated).Hours()/24
			if ageDays<0 { ageDays=0 }
			result[i].Score *= math.Pow(2, -ageDays/input.RecencyHalfLifeDays)
		}
	}
	if s.reranker!=nil && len(result)>0 {
		var rerankInput []string
		if trace!=nil && trace.on {
			for _, it := range result { rerankInput = append(rerankInput, string(it.Memory.ID)) }
			trace.trace.Reranked = true
			trace.trace.RerankInputIDs = rerankInput
		}
		result,err=s.applyReranker(ctx,input.Query,result)
		if err!=nil { return RetrievalResult{},err }
		if trace!=nil && trace.on {
			for _, it := range result { trace.trace.RerankOutputIDs = append(trace.trace.RerankOutputIDs, string(it.Memory.ID)) }
			for i := range rerankInput { if i < len(trace.trace.RerankOutputIDs) && rerankInput[i] != trace.trace.RerankOutputIDs[i] { trace.trace.RerankChanged++ } }
		}
	} else {
		sort.Slice(result,func(i,j int)bool{
		if result[i].Score!=result[j].Score { return result[i].Score>result[j].Score }
		if result[i].Memory.Importance!=result[j].Memory.Importance {
			return result[i].Memory.Importance>result[j].Memory.Importance
		}
		if !result[i].Memory.UpdatedAt.Equal(result[j].Memory.UpdatedAt) {
			return result[i].Memory.UpdatedAt.After(result[j].Memory.UpdatedAt)
		}
		return result[i].Memory.ID<result[j].Memory.ID
		})
	}
	if len(result)>topK { result=result[:topK] }
	bundle:=s.assembleContext(result,input.TokenBudget)
	return RetrievalResult{Items:result,Context:bundle},nil
}

func (s *RetrievalService) recallAndFuse(
	ctx context.Context,
	input RetrievalInput,
	topK int,
	candidateLimit int,
	rrfConstant int,
	weights IntentRouteWeights,
	trace *traceBuilder,
)([]RetrievalItem,error) {
	request:=domain.MemorySearchRequest{
		Query:input.Query,
		VisibleScopes:input.VisibleScopes,
		IncludeArchived:input.IncludeArchived,
		Limit:candidateLimit,
	}
	fused:=make(map[domain.MemoryID]RetrievalItem,candidateLimit)
	for _,route:=range s.routes {
		memories,err:=route.Search(ctx,request)
		if err!=nil { return nil,fmt.Errorf("run Retrieval route %q: %w",route.Name(),err) }
		seenInRoute:=make(map[domain.MemoryID]bool,len(memories))
		rank:=0
		returned := 0
		for _,memory:=range memories {
			if seenInRoute[memory.ID] { continue }
			seenInRoute[memory.ID]=true
			returned++
			// Re-apply security and lifecycle filters even when a route claims
			// to enforce them. Optional routes are not trusted security boundaries.
			if !memoryVisible(memory,input.VisibleScopes) { trace.addFilter("scope"); continue }
			if !memorySearchable(memory,input.IncludeArchived) { trace.addFilter("lifecycle"); continue }
			if !memoryValidAt(memory,input.AsOf) { trace.addFilter("validity"); continue }
			rank++
			item,exists:=fused[memory.ID]
			if !exists {
				item=RetrievalItem{Memory:memory,Depth:0,MatchedRoutes:make([]string,0,len(s.routes))}
			}
			routeW:=1.0
			if weights!=nil { if w,ok:=weights[route.Name()]; ok { routeW=w } }
			item.Score+=reciprocalRank(rank,rrfConstant)*routeW
			item.MatchedRoutes=append(item.MatchedRoutes,route.Name())
			fused[memory.ID]=item
		}
		trace.setRoute(route.Name(), returned, rank)
	}
	result:=make([]RetrievalItem,0,len(fused))
	for _,item:=range fused { result=append(result,item) }
	sort.Slice(result,func(i,j int)bool{
		if result[i].Score!=result[j].Score { return result[i].Score>result[j].Score }
		if result[i].Memory.Importance!=result[j].Memory.Importance {
			return result[i].Memory.Importance>result[j].Memory.Importance
		}
		if !result[i].Memory.UpdatedAt.Equal(result[j].Memory.UpdatedAt) {
			return result[i].Memory.UpdatedAt.After(result[j].Memory.UpdatedAt)
		}
		return result[i].Memory.ID<result[j].Memory.ID
	})
	if len(result)>topK { result=result[:topK] }
	return result,nil
}

func (s *RetrievalService) applyReranker(ctx context.Context,query string,items []RetrievalItem)([]RetrievalItem,error) {
	candidates:=make([]domain.Memory,len(items))
	byID:=make(map[domain.MemoryID]RetrievalItem,len(items))
	for index,item:=range items {
		candidates[index]=item.Memory
		byID[item.Memory.ID]=item
	}
	orderedIDs,err:=s.reranker.Rerank(ctx,query,candidates)
	if err!=nil { return nil,fmt.Errorf("rerank retrieval candidates: %w",err) }
	if len(orderedIDs)!=len(items) {
		return nil,fmt.Errorf("reranker returned %d IDs for %d candidates",len(orderedIDs),len(items))
	}
	seen:=make(map[domain.MemoryID]bool,len(items))
	ordered:=make([]RetrievalItem,0,len(items))
	for _,id:=range orderedIDs {
		item,ok:=byID[id]
		if !ok { return nil,fmt.Errorf("reranker returned unknown candidate ID %q",id) }
		if seen[id] { return nil,fmt.Errorf("reranker returned duplicate candidate ID %q",id) }
		seen[id]=true
		ordered=append(ordered,item)
	}
	return ordered,nil
}

// memoryValidAt reports whether the Memory's factual validity window covers
// asOf. A nil asOf disables the filter; nil bounds are open-ended.
func memoryValidAt(memory domain.Memory,asOf *time.Time)bool {
	if asOf==nil { return true }
	at:=asOf.UTC()
	if memory.ValidFrom!=nil && memory.ValidFrom.After(at) { return false }
	if memory.ValidUntil!=nil && memory.ValidUntil.Before(at) { return false }
	return true
}

func memorySearchable(memory domain.Memory,includeArchived bool)bool {
	if memory.Status==domain.MemoryActive { return true }
	return includeArchived && memory.Status==domain.MemoryArchived
}

func reciprocalRank(rank,constant int)float64 {
	return 1.0/float64(constant+rank)
}

func memoryVisible(memory domain.Memory,scopes []domain.Scope)bool {
	for _,scope:=range scopes {
		if memory.Scope.Type==scope.Type && memory.Scope.ID==scope.ID { return true }
	}
	return false
}

func (s *RetrievalService) assembleContext(items []RetrievalItem,budget int)ContextBundle {
	bundle:=ContextBundle{TokenBudget:budget,MemoryIDs:make([]domain.MemoryID,0)}
	var text strings.Builder
	for _,item:=range items {
		entry:=fmt.Sprintf("[memory_id=%s type=%s scope=%s:%s importance=%.2f]\n%s\n\n",
			item.Memory.ID,item.Memory.Type,item.Memory.Scope.Type,item.Memory.Scope.ID,
			item.Memory.Importance,item.Memory.Content)
		tokens:=s.estimateTokens(entry)
		if tokens<0 { tokens=0 }
		if budget>0 && bundle.EstimatedTokens+tokens>budget {
			bundle.Truncated=true
			continue
		}
		text.WriteString(entry)
		bundle.MemoryIDs=append(bundle.MemoryIDs,item.Memory.ID)
		bundle.EstimatedTokens+=tokens
	}
	bundle.Text=strings.TrimSpace(text.String())
	return bundle
}

// approximateTokens is a provider-neutral fallback. Production integrations
// can inject the tokenizer matching the destination model.
func approximateTokens(value string)int {
	runes:=len([]rune(value))
	if runes==0 { return 0 }
	return (runes+2)/3
}
