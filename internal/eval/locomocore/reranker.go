package locomocore

import (
	"hippora/internal/adapters/vectorreranker"
	"hippora/internal/core/ports"
)

// VectorCosineReranker is kept as an alias of the Core vectorreranker
// Provider so the eval harness and the Core adapter cannot diverge.
type VectorCosineReranker = vectorreranker.CosineReranker

// NewVectorCosineReranker builds the Core cosine reranker Provider used by
// the LoCoMo QA rerank experiment.
func NewVectorCosineReranker(embedder ports.VectorEmbedder) (*VectorCosineReranker, error) {
	return vectorreranker.New(embedder, vectorreranker.Options{})
}
