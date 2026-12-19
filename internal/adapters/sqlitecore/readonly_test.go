package sqlitecore

import (
	"context"
	"path/filepath"
	"os"
	"testing"

	"hippora/internal/core/domain"
)

func TestOpenReadOnlyAllowsReadsAndRejectsWrites(t *testing.T) {
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"readonly.db")
	writer,err:=Open(ctx,path)
	if err!=nil { t.Fatal(err) }
	scope:=domain.Scope{Type:domain.ScopeProject,ID:"readonly-project"}
	memory:=domain.Memory{ID:"readonly-memory",Type:"fact",Content:"read only database fixture",Scope:scope,Importance:0.5,Confidence:0.8,Status:domain.MemoryActive}
	if err:=writer.CreateMemory(ctx,memory);err!=nil { t.Fatal(err) }
	if err:=writer.Close();err!=nil { t.Fatal(err) }

	reader,err:=OpenReadOnly(ctx,path)
	if err!=nil { t.Fatalf("open read-only Core database: %v",err) }
	defer reader.Close()
	got,err:=reader.GetMemory(ctx,memory.ID)
	if err!=nil { t.Fatalf("read existing memory: %v",err) }
	if got.ID!=memory.ID { t.Fatalf("memory ID=%q, want %q",got.ID,memory.ID) }

	newMemory:=domain.Memory{ID:"must-not-write",Type:"fact",Content:"write must fail",Scope:scope,Importance:0.5,Confidence:0.8,Status:domain.MemoryActive}
	if err:=reader.CreateMemory(ctx,newMemory);err==nil { t.Fatal("expected SQLite read-only connection to reject writes") }
	if _,err:=reader.GetMemory(ctx,newMemory.ID);err==nil { t.Fatal("failed write unexpectedly created a memory") }
}

func TestOpenReadOnlyRejectsMissingAndUninitializedDatabases(t *testing.T) {
	ctx:=context.Background()
	if _,err:=OpenReadOnly(ctx,filepath.Join(t.TempDir(),"missing.db"));err==nil { t.Fatal("expected missing database to fail") }
	path:=filepath.Join(t.TempDir(),"empty.db")
	if err:=os.WriteFile(path,[]byte{},0600);err!=nil { t.Fatal(err) }
	if _,err:=OpenReadOnly(ctx,path);err==nil { t.Fatal("expected uninitialized database to fail") }
}
