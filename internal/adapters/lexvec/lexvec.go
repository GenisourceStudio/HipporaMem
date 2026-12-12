// Package lexvec implements a local, dependency-free lexical vector model used
// as the Stage 0 vector retrieval baseline until a real embedding model is
// available. It hashes character bigrams/trigrams into a sparse vector and
// scores similarity with cosine over the shared features.
//
// This is intentionally a *baseline*, not the final semantic embedding: the
// Vector Port (internal/storage/vector.go) lets a real embedding adapter drop
// in later without changing the retrieval pipeline (docs 06 §4.11).
package lexvec

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

// dim is the hash-space dimension (number of buckets).
const dim = 4096

// lexVector is a sparse vector: a map from feature bucket to weight.
type lexVector map[uint32]float64

// Embedder hashes text into a lexVector. It is stateless and safe for
// concurrent use.
type Embedder struct{}

// NewEmbedder builds a lexical Embedder.
func NewEmbedder() *Embedder { return &Embedder{} }

// ID identifies this embedder's "model version".
func (e *Embedder) ID() string { return "lexvec-bigram-v1" }

// Embed converts text into a lexVector.
func (e *Embedder) Embed(_ context.Context, text string) (storage.Vector, error) {
	return embed(text), nil
}

func embed(text string) lexVector {
	runes := []rune(text)
	v := make(lexVector)

	// Feature 1: character bigrams (captures CJK and ASCII word fragments).
	for i := 0; i+1 < len(runes); i++ {
		bucket := fnv1a(string(runes[i:i+2])) % dim
		v[bucket]++
	}
	// Feature 2: whole whitespace-separated tokens (captures ASCII words).
	for _, tok := range splitTokens(text) {
		bucket := fnv1a("tok:"+tok) % dim
		v[bucket] += 2.0
	}
	normalize(v)
	return v
}


func (e *Embedder) MarshalVector(vector storage.Vector) ([]byte, error) {
	value, ok := vector.(lexVector)
	if !ok {
		return nil, fmt.Errorf("lexvec cannot encode vector type %T", vector)
	}
	return json.Marshal(value)
}

func (e *Embedder) UnmarshalVector(data []byte) (storage.Vector, error) {
	var value lexVector
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, fmt.Errorf("decode lexvec vector: %w", err)
	}
	return value, nil
}

// Dimension returns the fixed hash-space dimension used by lexvec.
func (v lexVector) Dimension() int { return dim }

// Float32Values materializes this sparse vector for optional ANN indexes.
func (v lexVector) Float32Values() []float32 {
	values:=make([]float32,dim)
	for bucket,weight:=range v { if int(bucket)<dim { values[bucket]=float32(weight) } }
	return values
}

// Similarity returns cosine similarity between two vectors from this embedder.
func (v lexVector) Similarity(other storage.Vector) float64 {
	o, ok := other.(lexVector)
	if !ok {
		return 0
	}
	// Cosine over shared features only (sparse dot product).
	var dot float64
	for k, wv := range v {
		if wo, ok := o[k]; ok {
			dot += wv * wo
		}
	}
	// Vectors are L2-normalized, so cosine == dot product.
	return dot
}

func normalize(v lexVector) {
	var sumSq float64
	for _, w := range v {
		sumSq += w * w
	}
	if sumSq == 0 {
		return
	}
	norm := sqrt(sumSq)
	for k := range v {
		v[k] /= norm
	}
}

// Index is an in-memory vector index. It is a baseline implementation; a
// persistent/ANN index can replace it behind the same interface.
type Index struct {
	mu      sync.RWMutex
	vectors map[domain.ID]lexVector
}

// NewIndex builds an in-memory lexical index.
func NewIndex() *Index {
	return &Index{vectors: make(map[domain.ID]lexVector)}
}

// Put indexes a memory's vector.
func (ix *Index) Put(_ context.Context, memoryID domain.ID, vec storage.Vector) error {
	v, ok := vec.(lexVector)
	if !ok {
		return fmt.Errorf("lexvec index cannot store vector type %T", vec)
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

// Search returns memory IDs ranked by similarity, highest first, filtering out
// results below minSimilarity.
func (ix *Index) Search(_ context.Context, query storage.Vector, limit int, minSimilarity float64) ([]storage.VectorHit, error) {
	q, ok := query.(lexVector)
	if !ok {
		return nil, fmt.Errorf("lexvec index cannot search with vector type %T", query)
	}

	ix.mu.RLock()
	type scored struct {
		id    domain.ID
		score float64
	}
	results := make([]scored, 0, len(ix.vectors))
	for id, v := range ix.vectors {
		s := q.Similarity(v)
		if s < minSimilarity {
			continue
		}
		results = append(results, scored{id: id, score: s})
	}
	ix.mu.RUnlock()

	sort.Slice(results, func(i, j int) bool {
		return results[i].score > results[j].score
	})
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}

	out := make([]storage.VectorHit, len(results))
	for i, r := range results {
		out[i] = storage.VectorHit{MemoryID: r.id, Similarity: r.score}
	}
	return out, nil
}

// Close is a no-op for the in-memory index.
func (ix *Index) Close() error { return nil }

// splitTokens splits on whitespace (simple, deterministic).
func splitTokens(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			if cur != "" {
				out = append(out, cur)
				cur = ""
			}
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// fnv1a is a 32-bit FNV-1a hash.
func fnv1a(s string) uint32 {
	const (
		offset32 = 2166136261
		prime32  = 16777619
	)
	h := uint32(offset32)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= prime32
	}
	return h
}

func sqrt(x float64) float64 {
	// Newton's method for the few cases where we need it (avoid importing math
	// for a trivial helper; math.Sqrt is fine too but keep deps minimal).
	if x <= 0 {
		return 0
	}
	z := x
	for i := 0; i < 20; i++ {
		z = (z + x/z) / 2
	}
	return z
}
