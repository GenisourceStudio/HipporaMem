package pi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/agent/contract"
)

const headerLine = `{"type":"session","version":3,"id":"session-123","timestamp":"2026-12-10T08:00:00.000Z","cwd":"/tmp/project"}`

func writeSession(t *testing.T, root, name string, lines ...string) string {
	t.Helper()
	path:=filepath.Join(root,name)
	if err:=os.MkdirAll(filepath.Dir(path),0o700);err!=nil { t.Fatal(err) }
	content:=headerLine+"\n"
	if len(lines)>0 { content+=strings.Join(lines,"\n")+"\n" }
	if err:=os.WriteFile(path,[]byte(content),0o600);err!=nil { t.Fatal(err) }
	return path
}

func newAdapter(t *testing.T, root string, options ...Options) *Adapter {
	t.Helper()
	opts:=Options{SessionDir:root}
	if len(options)>0 { opts=options[0]; opts.SessionDir=root }
	adapter,err:=New(opts)
	if err!=nil { t.Fatalf("new Pi adapter: %v",err) }
	return adapter
}

func TestDiscoverFindsJSONLSessionsAndIgnoresOtherFiles(t *testing.T) {
	root:=t.TempDir()
	path:=writeSession(t,root,"--tmp--/session-a.jsonl")
	if err:=os.WriteFile(filepath.Join(root,"not-session.txt"),[]byte("ignore"),0o600);err!=nil { t.Fatal(err) }
	if err:=os.WriteFile(filepath.Join(root,"partial.jsonl"),[]byte(`{"type":"session"`),0o600);err!=nil { t.Fatal(err) }

	adapter:=newAdapter(t,root)
	sessions,err:=adapter.Discover(context.Background())
	if err!=nil { t.Fatalf("discover Pi sessions: %v",err) }
	if len(sessions)!=1 { t.Fatalf("discovered sessions = %d, want 1: %+v",len(sessions),sessions) }
	if sessions[0].AgentID!=AgentID || sessions[0].SessionID!="session-123" || sessions[0].SourceID!=path {
		t.Fatalf("unexpected session reference: %+v",sessions[0])
	}
	if sessions[0].Metadata["workspace_path"]!="/tmp/project" { t.Fatalf("workspace metadata missing: %+v",sessions[0].Metadata) }
}

func TestReadIncrementallyReturnsCompleteRecordsOnly(t *testing.T) {
	root:=t.TempDir()
	line1:=`{"type":"message","id":"entry-1","parentId":null,"timestamp":"2026-12-10T08:01:00.000Z","message":{"role":"user","content":"hello"}}`
	path:=writeSession(t,root,"session.jsonl",line1)
	adapter:=newAdapter(t,root)
	ref:=contract.SessionRef{AgentID:AgentID,SessionID:"session-123",SourceID:path}

	first,err:=adapter.Read(context.Background(),ref,contract.Cursor{})
	if err!=nil { t.Fatalf("read first Pi batch: %v",err) }
	if len(first.Records)!=1 || first.Records[0].RecordID!="entry-1" {
		t.Fatalf("unexpected initial records: %+v",first.Records)
	}
	if first.SourceFingerprint=="" { t.Fatal("source fingerprint is required") }

	// A partial final line is not consumed until its newline is written.
	file,err:=os.OpenFile(path,os.O_APPEND|os.O_WRONLY,0)
	if err!=nil { t.Fatal(err) }
	if _,err:=file.WriteString(`{"type":"message","id":"entry-2","parentId":"entry-1"`);err!=nil { t.Fatal(err) }
	if err:=file.Close();err!=nil { t.Fatal(err) }

	partial,err:=adapter.Read(context.Background(),ref,first.Records[0].CursorAfter)
	if err!=nil { t.Fatalf("read with partial tail: %v",err) }
	if len(partial.Records)!=0 { t.Fatalf("partial JSONL record should not be returned: %+v",partial.Records) }

	file,err=os.OpenFile(path,os.O_APPEND|os.O_WRONLY,0)
	if err!=nil { t.Fatal(err) }
	if _,err:=file.WriteString(`,"timestamp":"2026-12-10T08:02:00.000Z","message":{"role":"assistant","content":"continued"}}
`);err!=nil { t.Fatal(err) }
	if err:=file.Close();err!=nil { t.Fatal(err) }

	second,err:=adapter.Read(context.Background(),ref,first.Records[0].CursorAfter)
	if err!=nil { t.Fatalf("read appended Pi record: %v",err) }
	if len(second.Records)!=1 || second.Records[0].RecordID!="entry-2" {
		t.Fatalf("unexpected appended records: %+v",second.Records)
	}
	if second.SourceFingerprint!=first.SourceFingerprint {
		t.Fatalf("stable source fingerprint changed across append: %q -> %q",first.SourceFingerprint,second.SourceFingerprint)
	}
}

func TestReadDetectsSessionPrefixRewrite(t *testing.T) {
	root:=t.TempDir()
	line:=`{"type":"message","id":"entry-1","timestamp":"2026-12-10T08:01:00.000Z","message":{"role":"user","content":"original"}}`
	path:=writeSession(t,root,"session.jsonl",line)
	adapter:=newAdapter(t,root)
	ref:=contract.SessionRef{AgentID:AgentID,SessionID:"session-123",SourceID:path}
	batch,err:=adapter.Read(context.Background(),ref,contract.Cursor{})
	if err!=nil { t.Fatal(err) }

	changed:=strings.Replace(line,"original","modified",1)
	writeSession(t,root,"session.jsonl",changed)
	_,err=adapter.Read(context.Background(),ref,batch.Records[0].CursorAfter)
	if !errors.Is(err,contract.ErrSourceChanged) {
		t.Fatalf("rewritten session error = %v, want ErrSourceChanged",err)
	}
}

func TestReadRejectsSourceOutsideConfiguredDirectory(t *testing.T) {
	root:=t.TempDir()
	outside:=filepath.Join(t.TempDir(),"outside.jsonl")
	writeSession(t,filepath.Dir(outside),filepath.Base(outside))
	adapter:=newAdapter(t,root)
	_,err:=adapter.Read(context.Background(),contract.SessionRef{
		AgentID:AgentID,SessionID:"session-123",SourceID:outside,
	},contract.Cursor{})
	if err==nil { t.Fatal("source outside session root should be rejected") }
}

func TestNormalizeExtractsTextWithoutThinkingImagesOrToolArguments(t *testing.T) {
	ref:=contract.SessionRef{AgentID:AgentID,SessionID:"session-123",SourceID:"/tmp/sessions/session.jsonl"}
	payload:=[]byte(`{"type":"message","id":"entry-2","parentId":"entry-1","timestamp":"2026-12-10T08:02:00.000Z","message":{"role":"assistant","content":[{"type":"text","text":"Visible answer"},{"type":"thinking","thinking":"private reasoning"},{"type":"image","data":"BASE64-SECRET","mimeType":"image/png"},{"type":"toolCall","name":"read_file","arguments":{"path":"/private/file"}}]}}`)
	events,err:=newAdapter(t,t.TempDir()).Normalize(context.Background(),ref,contract.RawRecord{
		RecordID:"entry-2",Payload:payload,
	})
	if err!=nil { t.Fatalf("normalize Pi assistant message: %v",err) }
	if len(events)!=1 { t.Fatalf("normalized events = %d, want 1",len(events)) }
	event:=events[0]
	if event.EventID!="session-123:entry-2" || event.EventType!="message.assistant" || event.Actor!="assistant" {
		t.Fatalf("unexpected normalized event: %+v",event)
	}
	if event.Content!="Visible answer" { t.Fatalf("normalized content = %q",event.Content) }
	for _,secret:=range []string{"private reasoning","BASE64-SECRET","/private/file"} {
		if strings.Contains(event.Content,secret) { t.Fatalf("sensitive block %q leaked into event",secret) }
	}
	if event.Source.RecordID!="entry-2" || event.Source.URI!="agent://pi/session/session-123" { t.Fatalf("unexpected opaque source locator: %+v",event.Source) }
}

func TestNormalizeHandlesUserToolResultAndCompaction(t *testing.T) {
	ref:=contract.SessionRef{AgentID:AgentID,SessionID:"session-123",SourceID:"/tmp/session.jsonl"}
	tests:=[]struct{
		name string
		payload string
		wantType string
		wantActor string
		wantContent string
	}{
		{"user",`{"type":"message","id":"u1","timestamp":"2026-12-10T08:01:00Z","message":{"role":"user","content":"question"}}`,"message.user","user","question"},
		{"tool-result",`{"type":"message","id":"t1","timestamp":"2026-12-10T08:01:00Z","message":{"role":"toolResult","content":[{"type":"text","text":"tool output"}]}}`,"tool.result","tool","tool output"},
		{"compaction",`{"type":"compaction","id":"c1","timestamp":"2026-12-10T08:01:00Z","summary":"compact summary"}`,"session.compaction","assistant","compact summary"},
		{"branch-summary",`{"type":"branch_summary","id":"b1","timestamp":"2026-12-10T08:01:00Z","summary":"branch summary"}`,"session.branch_summary","assistant","branch summary"},
	}
	adapter:=newAdapter(t,t.TempDir())
	for _,test:=range tests {
		t.Run(test.name,func(t *testing.T){
			var envelope map[string]any
			if err:=json.Unmarshal([]byte(test.payload),&envelope);err!=nil { t.Fatal(err) }
			id:=envelope["id"].(string)
			events,err:=adapter.Normalize(context.Background(),ref,contract.RawRecord{RecordID:id,Payload:[]byte(test.payload)})
			if err!=nil { t.Fatal(err) }
			if len(events)!=1 { t.Fatalf("events = %d, want 1",len(events)) }
			if events[0].EventType!=test.wantType || events[0].Actor!=test.wantActor || events[0].Content!=test.wantContent {
				t.Fatalf("unexpected event: %+v",events[0])
			}
		})
	}
}

func TestNormalizeSkipsMetadataOnlyEntriesAndRejectsMismatchedIDs(t *testing.T) {
	adapter:=newAdapter(t,t.TempDir())
	ref:=contract.SessionRef{AgentID:AgentID,SessionID:"session-123",SourceID:"/tmp/session.jsonl"}
	events,err:=adapter.Normalize(context.Background(),ref,contract.RawRecord{
		RecordID:"model-change",Payload:[]byte(`{"type":"model_change","id":"model-change","timestamp":"2026-12-10T08:01:00Z"}`),
	})
	if err!=nil { t.Fatal(err) }
	if len(events)!=0 { t.Fatalf("metadata-only entry should be skipped: %+v",events) }
	_,err=adapter.Normalize(context.Background(),ref,contract.RawRecord{
		RecordID:"record-id",Payload:[]byte(`{"type":"message","id":"different-id","timestamp":"2026-12-10T08:01:00Z","message":{"role":"user","content":"hello"}}`),
	})
	if err==nil { t.Fatal("mismatched raw record ID should be rejected") }
}

func TestAdapterDoesNotModifySessionSourceFile(t *testing.T) {
	root:=t.TempDir()
	line:=`{"type":"message","id":"entry-1","timestamp":"2026-12-10T08:01:00Z","message":{"role":"user","content":"read only"}}`
	path:=writeSession(t,root,"session.jsonl",line)
	before,err:=os.ReadFile(path)
	if err!=nil { t.Fatal(err) }
	adapter:=newAdapter(t,root)
	ref:=contract.SessionRef{AgentID:AgentID,SessionID:"session-123",SourceID:path}
	batch,err:=adapter.Read(context.Background(),ref,contract.Cursor{})
	if err!=nil { t.Fatal(err) }
	if _,err:=adapter.Normalize(context.Background(),ref,batch.Records[0]);err!=nil { t.Fatal(err) }
	after,err:=os.ReadFile(path)
	if err!=nil { t.Fatal(err) }
	if string(before)!=string(after) { t.Fatal("Pi Adapter modified the source session file") }
}

func TestReadRejectsOversizedJSONLRecords(t *testing.T) {
	root:=t.TempDir()
	longLine:=`{"type":"message","id":"too-long","timestamp":"2026-12-10T08:01:00Z","message":{"role":"user","content":"`+strings.Repeat("x",256)+`"}}`
	path:=writeSession(t,root,"session.jsonl",longLine)
	adapter:=newAdapter(t,root,Options{MaxRecords:10,MaxRecordBytes:128})
	_,err:=adapter.Read(context.Background(),contract.SessionRef{
		AgentID:AgentID,SessionID:"session-123",SourceID:path,
	},contract.Cursor{})
	if err==nil || !strings.Contains(err.Error(),"exceeds 128 bytes") {
		t.Fatalf("oversized record error = %v, want bounded-size error",err)
	}
}

func TestNormalizeSupportsPiCustomEntryType(t *testing.T) {
	adapter:=newAdapter(t,t.TempDir())
	ref:=contract.SessionRef{AgentID:AgentID,SessionID:"session-123",SourceID:"/tmp/session.jsonl"}
	events,err:=adapter.Normalize(context.Background(),ref,contract.RawRecord{
		RecordID:"custom-1",
		Payload:[]byte(`{"type":"custom","id":"custom-1","timestamp":"2026-12-10T08:01:00Z","customType":"notification","content":[{"type":"text","text":"useful custom context"}]}`),
	})
	if err!=nil { t.Fatal(err) }
	if len(events)!=1 || events[0].EventType!="session.custom_message" || events[0].Content!="useful custom context" {
		t.Fatalf("unexpected Pi custom event: %+v",events)
	}
}
