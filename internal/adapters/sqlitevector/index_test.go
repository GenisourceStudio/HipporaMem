package sqlitevector

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/domain"
)

func openFixture(t *testing.T)(*Index,*sqlitecore.Store) {
	t.Helper()
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"core-vector.db")
	core,err:=sqlitecore.Open(ctx,path)
	if err!=nil { t.Fatalf("open Core: %v",err) }
	t.Cleanup(func(){_ = core.Close()})
	index,err:=Open(ctx,path)
	if err!=nil { t.Fatalf("open Vector Index: %v",err) }
	t.Cleanup(func(){_ = index.Close()})
	return index,core
}

func createFixtureMemory(t *testing.T,core *sqlitecore.Store,id string,scope domain.Scope)domain.Memory {
	t.Helper()
	memory:=domain.Memory{
		ID:domain.MemoryID(id),Type:"fact",Content:"vector test memory",
		Scope:scope,Importance:0.7,Confidence:0.9,Status:domain.MemoryActive,
	}
	if err:=core.CreateMemory(context.Background(),memory);err!=nil { t.Fatalf("create Memory: %v",err) }
	loaded,err:=core.GetMemory(context.Background(),memory.ID)
	if err!=nil { t.Fatal(err) }
	return loaded
}

func TestOpenRequiresInitializedCoreDatabase(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"not-core.db")
	if _,err:=Open(context.Background(),path);err==nil {
		t.Fatal("Vector Index must reject a file without Core schema")
	}
}

func TestVectorIndexMigrationIsIdempotentAndIndependentlyOwned(t *testing.T) {
	index,_:=openFixture(t)
	ctx:=context.Background()
	if err:=index.migrate(ctx);err!=nil { t.Fatalf("repeat Vector Index migration: %v",err) }
	for _,table:=range []string{"vector_index_schema_migrations","memory_vectors"} {
		exists,err:=hasTable(ctx,index.db,table)
		if err!=nil { t.Fatal(err) }
		if !exists { t.Errorf("Vector Index table %q missing",table) }
	}
	// Vector schema is intentionally separate from Core's migration version.
	var coreVersion,vectorVersion int
	if err:=index.db.QueryRow("SELECT MAX(version) FROM core_schema_migrations").Scan(&coreVersion);err!=nil { t.Fatal(err) }
	if err:=index.db.QueryRow("SELECT MAX(version) FROM vector_index_schema_migrations").Scan(&vectorVersion);err!=nil { t.Fatal(err) }
	if coreVersion!=sqlitecoreSchemaVersionForTest() || vectorVersion!=1 { t.Fatalf("migration versions core=%d vector=%d",coreVersion,vectorVersion) }
}

func TestPutIfCurrentSkipsStaleMemoryRevision(t *testing.T) {
	index,core:=openFixture(t)
	ctx:=context.Background()
	scope:=domain.Scope{Type:domain.ScopeProject,ID:"vector-project"}
	memory:=createFixtureMemory(t,core,"memory-vector",scope)

	ok,err:=index.PutIfCurrent(ctx,memory,"model-v1",[]byte("vector-revision-one"))
	if err!=nil || !ok { t.Fatalf("initial vector insert: ok=%v err=%v",ok,err) }
	rows,err:=index.ListVectors(ctx,"model-v1",[]domain.Scope{scope},false)
	if err!=nil { t.Fatal(err) }
	if len(rows)!=1 || rows[0].MemoryID!=memory.ID { t.Fatalf("unexpected indexed vectors: %+v",rows) }

	content:="updated canonical Memory"
	oldSnapshot:=memory
	memory.Content=content
	memory.UpdatedAt=time.Now().UTC().Add(time.Second)
	if err:=core.UpdateMemory(ctx,memory);err!=nil { t.Fatal(err) }
	stale,err:=index.PutIfCurrent(ctx,oldSnapshot,"model-v1",[]byte("stale-vector"))
	if err!=nil { t.Fatal(err) }
	if stale { t.Fatal("vector for a non-current Memory revision must not be inserted") }
	rows,err=index.ListVectors(ctx,"model-v1",[]domain.Scope{scope},false)
	if err!=nil { t.Fatal(err) }
	if len(rows)!=0 { t.Fatalf("stale vector should not be listed: %+v",rows) }

	current,err:=core.GetMemory(ctx,memory.ID)
	if err!=nil { t.Fatal(err) }
	ok,err=index.PutIfCurrent(ctx,current,"model-v1",[]byte("current-vector"))
	if err!=nil || !ok { t.Fatalf("current revision insert: ok=%v err=%v",ok,err) }
	rows,err=index.ListVectors(ctx,"model-v1",[]domain.Scope{scope},false)
	if err!=nil { t.Fatal(err) }
	if len(rows)!=1 || string(rows[0].Payload)!="current-vector" {
		t.Fatalf("current vector not retained: %+v",rows)
	}
}

func TestListVectorsEnforcesScopeAndLifecycle(t *testing.T) {
	index,core:=openFixture(t)
	ctx:=context.Background()
	visible:=domain.Scope{Type:domain.ScopeProject,ID:"visible"}
	hidden:=domain.Scope{Type:domain.ScopeProject,ID:"hidden"}
	active:=createFixtureMemory(t,core,"active-vector",visible)
	archived:=createFixtureMemory(t,core,"archived-vector",visible)
	archived.Status=domain.MemoryArchived
	archived.UpdatedAt=active.UpdatedAt.Add(time.Second)
	if err:=core.UpdateMemory(ctx,archived);err!=nil { t.Fatal(err) }
	other:=createFixtureMemory(t,core,"hidden-vector",hidden)
	deleted:=createFixtureMemory(t,core,"deleted-vector",visible)
	deleted.Status=domain.MemoryDeleted
	deletedAt:=time.Now().UTC()
	deleted.DeletedAt=&deletedAt
	if err:=core.UpdateMemory(ctx,deleted);err!=nil { t.Fatal(err) }

	for _,memory:=range []domain.Memory{active,archived,other,deleted} {
		ok,err:=index.PutIfCurrent(ctx,memory,"model-scope",[]byte("vector-"+string(memory.ID)))
		if err!=nil { t.Fatalf("index %s (status=%s updated=%s): %v",memory.ID,memory.Status,memory.UpdatedAt.Format(time.RFC3339Nano),err) }
		if memory.Status==domain.MemoryActive || memory.Status==domain.MemoryArchived {
			if !ok { t.Errorf("expected current %s memory %s to be indexed",memory.Status,memory.ID) }
		}
	}
	activeOnly,err:=index.ListVectors(ctx,"model-scope",[]domain.Scope{visible},false)
	if err!=nil { t.Fatal(err) }
	if len(activeOnly)!=1 || activeOnly[0].MemoryID!=active.ID {
		t.Fatalf("active-only visible vectors = %+v",activeOnly)
	}
	withArchived,err:=index.ListVectors(ctx,"model-scope",[]domain.Scope{visible},true)
	if err!=nil { t.Fatal(err) }
	if len(withArchived)!=2 { t.Fatalf("includeArchived vectors = %+v",withArchived) }
}

func TestDeleteMemoryIsIdempotentAndRemovesAllModels(t *testing.T) {
	index,core:=openFixture(t)
	ctx:=context.Background()
	scope:=domain.Scope{Type:domain.ScopePersonal}
	memory:=createFixtureMemory(t,core,"delete-vector",scope)
	for _,model:=range []string{"model-a","model-b"} {
		if ok,err:=index.PutIfCurrent(ctx,memory,model,[]byte("vector"));err!=nil || !ok {
			t.Fatalf("put model %s: ok=%v err=%v",model,ok,err)
		}
	}
	if err:=index.DeleteMemory(ctx,memory.ID);err!=nil { t.Fatal(err) }
	if err:=index.DeleteMemory(ctx,memory.ID);err!=nil { t.Fatal(err) }
	for _,model:=range []string{"model-a","model-b"} {
		rows,err:=index.ListVectors(ctx,model,[]domain.Scope{scope},true)
		if err!=nil { t.Fatal(err) }
		if len(rows)!=0 { t.Fatalf("vectors for %s remain after delete: %+v",model,rows) }
	}
}

func sqlitecoreSchemaVersionForTest() int { return 3 }

func hasTable(ctx context.Context,db *sql.DB,name string)(bool,error) {
	var count int
	err:=db.QueryRowContext(ctx,"SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?",name).Scan(&count)
	return count>0,err
}

