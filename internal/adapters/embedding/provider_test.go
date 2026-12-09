package embedding

import (
	"testing"
	"time"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/ollama"
	"hippora/internal/config"
)

func TestNewSelectsLexicalProviderByDefault(t *testing.T) {
	embedder, index, err := New(config.EmbeddingConfig{}, time.Second)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, ok := embedder.(*lexvec.Embedder); !ok {
		t.Fatalf("embedder type = %T, want *lexvec.Embedder", embedder)
	}
	if _, ok := index.(*lexvec.Index); !ok {
		t.Fatalf("index type = %T, want *lexvec.Index", index)
	}
}

func TestNewSelectsOllamaProvider(t *testing.T) {
	embedder, index, err := New(config.EmbeddingConfig{
		Provider: "ollama",
		BaseURL:  "http://127.0.0.1:11434",
		Model:    "nomic-embed-text",
	}, 5*time.Second)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, ok := embedder.(*ollama.Embedder); !ok {
		t.Fatalf("embedder type = %T, want *ollama.Embedder", embedder)
	}
	if _, ok := index.(*ollama.Index); !ok {
		t.Fatalf("index type = %T, want *ollama.Index", index)
	}
}

func TestNewRejectsUnknownProvider(t *testing.T) {
	if _, _, err := New(config.EmbeddingConfig{Provider: "unknown"}, time.Second); err == nil {
		t.Fatal("New with an unknown provider should fail")
	}
}
