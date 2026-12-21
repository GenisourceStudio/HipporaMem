// Package storage defines the legacy embedding/vector codec interfaces that
// remain in use by the embedding bridge and bootstrap provider selection.
package storage

import "context"

// Vector is a similarity-comparable embedding value.
type Vector interface {
	Similarity(Vector) float64
}

// DimensionalVector exposes a dense float32 representation for ANN indexes.
type DimensionalVector interface {
	Vector
	Dimension() int
	Float32Values() []float32
}

// Embedder produces vectors in one model namespace.
type Embedder interface {
	Embed(context.Context, string) (Vector, error)
	ID() string
}

// VectorCodec serializes and deserializes vectors for persistence.
type VectorCodec interface {
	MarshalVector(Vector) ([]byte, error)
	UnmarshalVector([]byte) (Vector, error)
}
