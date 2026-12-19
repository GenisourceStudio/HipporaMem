// Package ollama implements a real semantic Embedder + VectorIndex against a
// local Ollama server. It fills the Vector Port (internal/storage/vector.go)
// that lexvec currently occupies as a Stage 0 lexical baseline: swapping this
// adapter in changes retrieval quality without touching the pipeline
// (docs 07 §6.3, docs 18 §10).
//
// Default model is nomic-embed-text. The adapter uses Ollama's native
// POST /api/embed endpoint and resolves model tags to manifest digests before
// vectors enter a persistent model namespace.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

// DefaultModel is the embedding model used when none is configured.
const DefaultModel = "nomic-embed-text"

// DefaultBaseURL is Ollama's default listen address.
const DefaultBaseURL = "http://127.0.0.1:11434"

// Embedder calls an Ollama server to produce dense semantic embeddings.
type Embedder struct {
	baseURL string
	model   string
	client  *http.Client
	// dimensions caches the observed vector length so the index can validate
	// that all vectors come from the same model version.
	mu          sync.RWMutex
	dimLen      int
	modelDigest string
}

// Options configures an Embedder.
type Options struct {
	BaseURL string
	Model   string
	Timeout time.Duration
}

// NewEmbedder builds an Ollama-backed Embedder.
func NewEmbedder(opts Options) *Embedder {
	if opts.BaseURL == "" {
		opts.BaseURL = DefaultBaseURL
	}
	if opts.Model == "" {
		opts.Model = DefaultModel
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 30 * time.Second
	}
	return &Embedder{
		baseURL: strings.TrimRight(opts.BaseURL, "/"),
		model:   opts.Model,
		client:  &http.Client{Timeout: opts.Timeout},
	}
}

// ID identifies the exact Ollama model manifest used by this Embedder.
// Initialize must succeed before this ID is used to construct a persistent
// vector index. Including the manifest digest prevents different weights
// behind the same mutable tag from sharing one vector namespace.
// ModelName returns the configured model tag (without digest). It is used by
// evaluation tooling to name vector caches deterministically.
func (e *Embedder) ModelName() string { return normalizeModelName(e.model) }

func (e *Embedder) ID() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.modelDigest == "" {
		return "ollama:" + normalizeModelName(e.model)
	}
	return "ollama:" + normalizeModelName(e.model) + "@" + e.modelDigest
}

// IdentityReady reports whether the exact model digest has been resolved.
func (e *Embedder) IdentityReady() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.modelDigest != ""
}

// Initialize resolves the configured model tag to its exact manifest digest.
// Call it once during application startup, before creating a persistent
// vector index. If the configured model is not installed or Ollama is
// unavailable, initialization fails and vector retrieval should stay disabled.
func (e *Embedder) Initialize(ctx context.Context) error {
	digest, err := e.fetchModelDigest(ctx)
	if err != nil {
		return fmt.Errorf("resolve Ollama embedding model identity: %w", err)
	}
	e.mu.Lock()
	e.modelDigest = digest
	e.mu.Unlock()
	return nil
}

// verifyModelIdentity checks that the model tag still points to the
// manifest namespace used by this process. It runs after every embedding so
// a tag replacement during inference cannot leak a new-model vector into the
// old persistent namespace.
func (e *Embedder) verifyModelIdentity(ctx context.Context) error {
	e.mu.RLock()
	digest := e.modelDigest
	e.mu.RUnlock()
	if digest == "" {
		return fmt.Errorf("Ollama model identity is unresolved; initialize the embedder before use")
	}
	current, err := e.fetchModelDigest(ctx)
	if err != nil {
		return fmt.Errorf("verify Ollama embedding model identity: %w", err)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if current != e.modelDigest {
		return fmt.Errorf(
			"Ollama model %q digest changed from %s to %s; restart Hippora to rebuild vectors in the new model namespace",
			e.model, e.modelDigest, current,
		)
	}
	return nil
}

type modelTagsResponse struct {
	Models []struct {
		Name   string `json:"name"`
		Model  string `json:"model"`
		Digest string `json:"digest"`
	} `json:"models"`
}

// fetchModelDigest reads the manifest digest from Ollama's model tags API.
func (e *Embedder) fetchModelDigest(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.baseURL+"/api/tags", nil)
	if err != nil {
		return "", fmt.Errorf("build model tags request: %w", err)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request model tags: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", fmt.Errorf("read model tags response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("model tags status %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}

	var parsed modelTagsResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("decode model tags response: %w", err)
	}
	configured := normalizeModelName(e.model)
	for _, model := range parsed.Models {
		name := model.Name
		if name == "" {
			name = model.Model
		}
		if normalizeModelName(name) != configured {
			continue
		}
		if strings.TrimSpace(model.Digest) == "" {
			return "", fmt.Errorf("Ollama model %q has no manifest digest", configured)
		}
		return model.Digest, nil
	}
	return "", fmt.Errorf("Ollama model %q is not installed; install it or choose an available model", configured)
}

// normalizeModelName applies Ollama's default latest tag when the configured
// model reference omits an explicit tag.
func normalizeModelName(name string) string {
	name = strings.TrimSpace(name)
	lastSlash := strings.LastIndex(name, "/")
	lastColon := strings.LastIndex(name, ":")
	if lastColon <= lastSlash {
		return name + ":latest"
	}
	return name
}

// Dim returns the vector dimension observed so far (0 before the first call).
func (e *Embedder) Dim() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.dimLen
}

type embedRequest struct {
	Model string `json:"model"`
	Input string `json:"input"`
}

type embedResponse struct {
	Model string `json:"model"`
	Embeddings [][]float64 `json:"embeddings"`
	TotalDuration int64 `json:"total_duration"`
	LoadDuration int64 `json:"load_duration"`
	PromptEvalCount int64 `json:"prompt_eval_count"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Embed converts text into a dense semantic vector.
func (e *Embedder) Embed(ctx context.Context, text string) (storage.Vector, error) {
	if !e.IdentityReady() {
		return nil, fmt.Errorf("Ollama model identity is unresolved; initialize the embedder before use")
	}
	body, err := json.Marshal(embedRequest{Model: e.model, Input: text})
	if err != nil {
		return nil, fmt.Errorf("marshal embed request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.baseURL+"/api/embed", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build embed request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := e.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama embed: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("read embed response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ollama status %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}

	var parsed embedResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode embed response: %w", err)
	}
	if parsed.Error != nil {
		return nil, fmt.Errorf("ollama error: %s", parsed.Error.Message)
	}
	if parsed.Model != "" && normalizeModelName(parsed.Model) != normalizeModelName(e.model) {
		return nil, fmt.Errorf("Ollama returned model %q for requested model %q", parsed.Model, e.model)
	}
	if len(parsed.Embeddings) != 1 || len(parsed.Embeddings[0]) == 0 {
		return nil, fmt.Errorf("Ollama returned %d embeddings for a single input", len(parsed.Embeddings))
	}

	if err := e.verifyModelIdentity(ctx); err != nil {
		return nil, err
	}

	vec := denseVector(parsed.Embeddings[0])
	e.mu.Lock()
	if e.dimLen == 0 {
		e.dimLen = len(vec)
	} else if e.dimLen != len(vec) {
		defer e.mu.Unlock()
		return nil, fmt.Errorf("embedding dimension changed: %d -> %d", e.dimLen, len(vec))
	}
	e.mu.Unlock()

	return vec, nil
}

// denseVector is a dense float64 embedding.
type denseVector []float64


func (e *Embedder) MarshalVector(vector storage.Vector) ([]byte, error) {
	value, ok := vector.(denseVector)
	if !ok {
		return nil, fmt.Errorf("ollama cannot encode vector type %T", vector)
	}
	return json.Marshal(value)
}

func (e *Embedder) UnmarshalVector(data []byte) (storage.Vector, error) {
	var value denseVector
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, fmt.Errorf("decode ollama vector: %w", err)
	}
	if len(value) == 0 {
		return nil, fmt.Errorf("stored ollama vector is empty")
	}
	return value, nil
}

// Dimension returns the number of coordinates in this dense vector.
func (v denseVector) Dimension() int { return len(v) }

// Float32Values exposes a lower-precision view for optional ANN indexes.
func (v denseVector) Float32Values() []float32 {
	values:=make([]float32,len(v))
	for i,value:=range v { values[i]=float32(value) }
	return values
}

// Similarity returns the cosine similarity to another dense vector from the
// same Embedder. Vectors from other embedders are treated as orthogonal (0).
func (v denseVector) Similarity(other storage.Vector) float64 {
	o, ok := other.(denseVector)
	if !ok || len(o) != len(v) {
		return 0
	}
	var dot, na, nb float64
	for i := range v {
		dot += v[i] * o[i]
		na += v[i] * v[i]
		nb += o[i] * o[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// Index is an in-memory exact nearest-neighbor index over dense vectors. For
// the LoCoMo workload (a few thousand memories) a linear scan is fast enough
// and keeps Stage 0 dependency-free.
type Index struct {
	mu      sync.RWMutex
	vectors map[domain.ID]denseVector
}

// NewIndex builds an empty dense index.
func NewIndex() *Index {
	return &Index{vectors: make(map[domain.ID]denseVector)}
}

// Put indexes a memory's vector.
func (ix *Index) Put(_ context.Context, memoryID domain.ID, vec storage.Vector) error {
	v, ok := vec.(denseVector)
	if !ok {
		return fmt.Errorf("Ollama index cannot store vector type %T", vec)
	}
	ix.mu.Lock()
	ix.vectors[memoryID] = v
	ix.mu.Unlock()
	return nil
}

// Delete removes a memory's vector.
func (ix *Index) Delete(_ context.Context, memoryID domain.ID) error {
	ix.mu.Lock()
	delete(ix.vectors, memoryID)
	ix.mu.Unlock()
	return nil
}

// Search returns memory IDs ranked by cosine similarity, highest first,
// filtering out results below minSimilarity.
func (ix *Index) Search(_ context.Context, query storage.Vector, limit int, minSimilarity float64) ([]storage.VectorHit, error) {
	q, ok := query.(denseVector)
	if !ok {
		return nil, fmt.Errorf("Ollama index cannot search with vector type %T", query)
	}

	type scored struct {
		id    domain.ID
		score float64
	}
	ix.mu.RLock()
	results := make([]scored, 0, len(ix.vectors))
	for id, v := range ix.vectors {
		s := q.Similarity(v)
		if s < minSimilarity {
			continue
		}
		results = append(results, scored{id: id, score: s})
	}
	ix.mu.RUnlock()

	sort.Slice(results, func(i, j int) bool { return results[i].score > results[j].score })
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}

	out := make([]storage.VectorHit, len(results))
	for i, r := range results {
		out[i] = storage.VectorHit{MemoryID: r.id, Similarity: r.score}
	}
	return out, nil
}

// Close releases resources (no-op for the in-memory index).
func (ix *Index) Close() error { return nil }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
