// Command core-export writes a portable JSONL export of the Core canonical
// data (INF-010): memories (with source refs) and relations, plus a manifest.
//
//	core-export -db <core.db> -out <file-or-dir>
//
// Files: memories.jsonl, relations.jsonl, manifest.json (in the output dir).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
)

type memoryRecord struct {
	ID         string              `json:"id"`
	Type       string              `json:"type"`
	Content    string              `json:"content"`
	Scope      scopeRecord         `json:"scope"`
	Importance float64             `json:"importance"`
	Confidence float64             `json:"confidence"`
	Status     domain.MemoryStatus `json:"status"`
	Tags       []string            `json:"tags,omitempty"`
	Entities   []string            `json:"entities,omitempty"`
	Metadata   map[string]string   `json:"metadata,omitempty"`
	SourceRef  string              `json:"source_ref,omitempty"`
	SourceRefs []string            `json:"source_refs,omitempty"`
	ValidFrom  *time.Time          `json:"valid_from,omitempty"`
	ValidUntil *time.Time          `json:"valid_until,omitempty"`
	CreatedAt  time.Time           `json:"created_at"`
	UpdatedAt  time.Time           `json:"updated_at"`
	DeletedAt  *time.Time          `json:"deleted_at,omitempty"`
}

type relationRecord struct {
	ID        string            `json:"id"`
	From      string            `json:"from"`
	To        string            `json:"to"`
	Type      string            `json:"type"`
	Weight    float64           `json:"weight"`
	Metadata  map[string]string `json:"metadata,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
}

type scopeRecord struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

func toMemoryRecord(m domain.Memory) memoryRecord {
	return memoryRecord{ID: string(m.ID), Type: m.Type, Content: m.Content, Scope: scopeRecord{Type: string(m.Scope.Type), ID: m.Scope.ID},
		Importance: m.Importance, Confidence: m.Confidence, Status: m.Status, Tags: m.Tags,
		Entities: m.Entities, Metadata: m.Metadata, SourceRef: m.SourceRef,
		SourceRefs: m.CanonicalSourceRefs(), ValidFrom: m.ValidFrom, ValidUntil: m.ValidUntil,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt, DeletedAt: m.DeletedAt}
}

func toRelationRecord(r domain.MemoryRelation) relationRecord {
	return relationRecord{ID: string(r.ID), From: string(r.From), To: string(r.To), Type: string(r.Type),
		Weight: r.Weight, Metadata: r.Metadata, CreatedAt: r.CreatedAt}
}

type manifest struct {
	SchemaVersion int    `json:"schema_version"`
	ExportedAt    string `json:"exported_at"`
	Memories      int    `json:"memories"`
	Relations     int    `json:"relations"`
	MemoriesFile  string `json:"memories_file"`
	RelationsFile string `json:"relations_file"`
}

func main() {
	dbPath := flag.String("db", "", "existing Core database (read-only)")
	outDir := flag.String("out", "", "output directory")
	includeDeleted := flag.Bool("include-deleted", false, "also export deleted Memories")
	flag.Parse()
	if *dbPath == "" || *outDir == "" {
		fmt.Fprintln(os.Stderr, "core-export: -db and -out are required")
		os.Exit(2)
	}
	if err := run(context.Background(), *dbPath, *outDir, *includeDeleted); err != nil {
		fmt.Fprintln(os.Stderr, "core-export:", err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "wrote export to", *outDir)
}

func run(ctx context.Context, dbPath, outDir string, includeDeleted bool) error {
	store, err := sqlitecore.OpenReadOnly(ctx, dbPath)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return err
	}
	memFile, err := os.OpenFile(filepath.Join(outDir, "memories.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(memFile)
	enc.SetEscapeHTML(false)
	count := 0
	var after domain.MemoryID
	for {
		batch, err := sqlitecore.ExportMemories(ctx, store, after, 500, includeDeleted)
		if err != nil {
			memFile.Close()
			return err
		}
		if len(batch) == 0 {
			break
		}
		for _, m := range batch {
			if err := enc.Encode(toMemoryRecord(m)); err != nil {
				memFile.Close()
				return err
			}
			count++
		}
		after = batch[len(batch)-1].ID
		if len(batch) < 500 {
			break
		}
	}
	memFile.Close()

	rels, err := sqlitecore.ExportRelations(ctx, store)
	if err != nil {
		return err
	}
	relFile, err := os.OpenFile(filepath.Join(outDir, "relations.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	renc := json.NewEncoder(relFile)
	renc.SetEscapeHTML(false)
	for _, r := range rels {
		if err := renc.Encode(toRelationRecord(r)); err != nil {
			relFile.Close()
			return err
		}
	}
	relFile.Close()

	m := manifest{SchemaVersion: 5, ExportedAt: time.Now().UTC().Format(time.RFC3339), Memories: count, Relations: len(rels), MemoriesFile: "memories.jsonl", RelationsFile: "relations.jsonl"}
	b, _ := json.MarshalIndent(m, "", "  ")
	return os.WriteFile(filepath.Join(outDir, "manifest.json"), append(b, '\n'), 0o600)
}
