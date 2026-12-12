package sqliteagent

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/agent/contract"
)

func TestCheckpointStorePersistsOnlyResumeMetadata(t *testing.T) {
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"shared-core.db")
	core,err:=sqlitecore.Open(ctx,path)
	if err!=nil { t.Fatalf("open Core database: %v",err) }
	defer core.Close()

	checkpoints,err:=OpenCheckpointStore(ctx,path)
	if err!=nil { t.Fatalf("open Agent checkpoint store: %v",err) }
	defer checkpoints.Close()

	ref:=contract.SessionRef{AgentID:"agent-a",SessionID:"session-a",SourceID:"source-file-a"}
	if _,err:=checkpoints.Load(ctx,ref,"fixture-agent");!errors.Is(err,contract.ErrCheckpointNotFound){
		t.Fatalf("initial checkpoint load error = %v, want ErrCheckpointNotFound",err)
	}
	first:=contract.Checkpoint{
		AdapterName:"fixture-agent",AgentID:ref.AgentID,SessionID:ref.SessionID,
		Cursor:contract.Cursor{Value:"offset:100"},SourceFingerprint:"inode:123",
		LastEventKey:"event-100",UpdatedAt:time.Date(2026,12,10,1,2,3,0,time.UTC),
	}
	if err:=checkpoints.Save(ctx,first);err!=nil { t.Fatalf("save checkpoint: %v",err) }
	loaded,err:=checkpoints.Load(ctx,ref,"fixture-agent")
	if err!=nil { t.Fatalf("load checkpoint: %v",err) }
	if loaded.Cursor.Value!=first.Cursor.Value || loaded.SourceFingerprint!=first.SourceFingerprint ||
		loaded.LastEventKey!=first.LastEventKey || !loaded.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("loaded checkpoint mismatch: %+v",loaded)
	}

	second:=first
	second.Cursor=contract.Cursor{Value:"offset:250"}
	second.LastEventKey="event-250"
	second.UpdatedAt=first.UpdatedAt.Add(time.Minute)
	if err:=checkpoints.Save(ctx,second);err!=nil { t.Fatalf("upsert checkpoint: %v",err) }
	loaded,err=checkpoints.Load(ctx,ref,"fixture-agent")
	if err!=nil { t.Fatal(err) }
	if loaded.Cursor.Value!="offset:250" || loaded.LastEventKey!="event-250" {
		t.Fatalf("checkpoint was not updated: %+v",loaded)
	}

	db,err:=sql.Open("sqlite",path)
	if err!=nil { t.Fatal(err) }
	defer db.Close()
	rows,err:=db.QueryContext(ctx,"PRAGMA table_info(adapter_checkpoints)")
	if err!=nil { t.Fatal(err) }
	defer rows.Close()
	columns:=map[string]bool{}
	for rows.Next(){
		var cid,notNull,pk int
		var name,columnType string
		var defaultValue any
		if err:=rows.Scan(&cid,&name,&columnType,&notNull,&defaultValue,&pk);err!=nil { t.Fatal(err) }
		columns[name]=true
	}
	for _,column:=range []string{"adapter_name","agent_id","session_id","cursor_value","source_fingerprint","last_event_key","updated_at"}{
		if !columns[column] { t.Errorf("checkpoint schema missing %q",column) }
	}
	for _,forbidden:=range []string{"payload","content","raw_record","raw_session","event_json"}{
		if columns[forbidden] { t.Errorf("checkpoint schema must not persist raw session field %q",forbidden) }
	}
}

func TestCheckpointStoreRejectsDatabaseWithoutCoreSchema(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"not-core.db")
	db,err:=sql.Open("sqlite",path)
	if err!=nil { t.Fatal(err) }
	if _,err:=db.Exec("CREATE TABLE arbitrary(id TEXT)");err!=nil { t.Fatal(err) }
	if err:=db.Close();err!=nil { t.Fatal(err) }
	_,err=OpenCheckpointStore(context.Background(),path)
	if err==nil { t.Fatal("expected non-Core database to be rejected") }
}

func TestCheckpointStoreRequiresStableIdentityAndFingerprint(t *testing.T) {
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"validation.db")
	core,err:=sqlitecore.Open(ctx,path)
	if err!=nil { t.Fatal(err) }
	defer core.Close()
	checkpoints,err:=OpenCheckpointStore(ctx,path)
	if err!=nil { t.Fatal(err) }
	defer checkpoints.Close()

	for _,checkpoint:=range []contract.Checkpoint{
		{AgentID:"agent",SessionID:"session",SourceFingerprint:"fingerprint"},
		{AdapterName:"adapter",SessionID:"session",SourceFingerprint:"fingerprint"},
		{AdapterName:"adapter",AgentID:"agent",SourceFingerprint:"fingerprint"},
		{AdapterName:"adapter",AgentID:"agent",SessionID:"session"},
	} {
		if err:=checkpoints.Save(ctx,checkpoint);err==nil { t.Errorf("invalid checkpoint should be rejected: %+v",checkpoint) }
	}
}

