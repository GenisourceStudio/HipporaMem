// Package pi adapts Pi Agent's read-only JSONL session files to the
// HipporaMem Unified Session Event contract.
package pi

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hippora/internal/agent/contract"
)

const AgentID = "pi"

type Options struct {
	SessionDir string
	MaxRecords int
	MaxRecordBytes int
	// WorkspacePaths is an optional exact allowlist for session header CWDs.
	// An empty list preserves the adapter's unrestricted discovery behavior.
	WorkspacePaths []string
}

type Adapter struct {
	sessionDir string
	maxRecords int
	maxRecordBytes int
	workspacePaths map[string]struct{}
}

type sessionHeader struct {
	Type string `json:"type"`
	Version int `json:"version"`
	ID string `json:"id"`
	Timestamp string `json:"timestamp"`
	CWD string `json:"cwd"`
}

type piCursor struct {
	Offset int64 `json:"offset"`
	PrefixSHA256 string `json:"prefix_sha256"`
}

type entryEnvelope struct {
	Type string `json:"type"`
	ID string `json:"id"`
	ParentID *string `json:"parentId"`
	Timestamp string `json:"timestamp"`
	Message *struct {
		Role string `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Summary string `json:"summary"`
	Content json.RawMessage `json:"content"`
	CustomType string `json:"customType"`
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func New(opts Options) (*Adapter,error) {
	root:=strings.TrimSpace(opts.SessionDir)
	if root=="" {
		current,err:=user.Current()
		if err!=nil { return nil,fmt.Errorf("resolve current user home: %w",err) }
		root=filepath.Join(current.HomeDir,".pi","agent","sessions")
	} else if root=="~" || strings.HasPrefix(root,"~/") {
		current,err:=user.Current()
		if err!=nil { return nil,fmt.Errorf("expand Pi session directory: %w",err) }
		root=filepath.Join(current.HomeDir,strings.TrimPrefix(root,"~/"))
	}
	absolute,err:=filepath.Abs(root)
	if err!=nil { return nil,fmt.Errorf("resolve Pi session directory: %w",err) }
	if opts.MaxRecords<=0 { opts.MaxRecords=256 }
	if opts.MaxRecordBytes<=0 { opts.MaxRecordBytes=4<<20 }
	var workspacePaths map[string]struct{}
	if len(opts.WorkspacePaths)>0 {
		workspacePaths=make(map[string]struct{},len(opts.WorkspacePaths))
		for _,value:=range opts.WorkspacePaths {
			value=strings.TrimSpace(value)
			if value=="" || !filepath.IsAbs(value) {
				return nil,fmt.Errorf("Pi workspace allowlist path %q must be absolute",value)
			}
			workspacePaths[filepath.Clean(value)]=struct{}{}
		}
	}
	return &Adapter{sessionDir:absolute,maxRecords:opts.MaxRecords,maxRecordBytes:opts.MaxRecordBytes,workspacePaths:workspacePaths},nil
}

func (a *Adapter) Name() string { return "pi" }

func (a *Adapter) Discover(ctx context.Context) ([]contract.SessionRef,error) {
	if err:=ctx.Err();err!=nil { return nil,err }
	info,err:=os.Stat(a.sessionDir)
	if err!=nil {
		if errors.Is(err,os.ErrNotExist) { return []contract.SessionRef{},nil }
		return nil,fmt.Errorf("stat Pi session directory: %w",err)
	}
	if !info.IsDir() { return nil,fmt.Errorf("Pi session path is not a directory: %s",a.sessionDir) }

	sessions:=make([]contract.SessionRef,0)
	err=filepath.WalkDir(a.sessionDir,func(path string,entry os.DirEntry,walkErr error) error {
		if walkErr!=nil { return walkErr }
		if err:=ctx.Err();err!=nil { return err }
		if entry.IsDir() || filepath.Ext(entry.Name())!=".jsonl" || entry.Type()&os.ModeSymlink!=0 { return nil }
		absolute,err:=filepath.Abs(path)
		if err!=nil { return err }
		file,err:=os.Open(absolute)
		if err!=nil { return fmt.Errorf("open Pi session header %s: %w",absolute,err) }
		header,_,headerErr:=readHeader(file,a.maxRecordBytes)
		closeErr:=file.Close()
		if headerErr!=nil {
			// Ignore a session file whose header is still being written. It will
			// become discoverable on a later pass once a complete JSONL line exists.
			if errors.Is(headerErr,io.EOF) { return nil }
			return fmt.Errorf("read Pi session header %s: %w",absolute,headerErr)
		}
		if closeErr!=nil { return fmt.Errorf("close Pi session header %s: %w",absolute,closeErr) }
		if header.Type!="session" || header.ID=="" { return fmt.Errorf("invalid Pi session header in %s",absolute) }
		if len(a.workspacePaths)>0 {
			workspace:=strings.TrimSpace(header.CWD)
			if !filepath.IsAbs(workspace) { return nil }
			if _,allowed:=a.workspacePaths[filepath.Clean(workspace)]; !allowed { return nil }
		}
		sessions=append(sessions,contract.SessionRef{
			AgentID:AgentID,SessionID:header.ID,SourceID:absolute,
			Metadata:map[string]string{"workspace_path":header.CWD,"source_format":"pi"},
		})
		return nil
	})
	if err!=nil { return nil,fmt.Errorf("discover Pi sessions: %w",err) }
	sort.Slice(sessions,func(i,j int)bool{return sessions[i].SourceID<sessions[j].SourceID})
	return sessions,nil
}

func (a *Adapter) Read(ctx context.Context,ref contract.SessionRef,cursor contract.Cursor)(contract.ReadBatch,error) {
	if ref.AgentID!=AgentID { return contract.ReadBatch{},fmt.Errorf("unsupported AgentID %q",ref.AgentID) }
	path,err:=a.resolveSessionPath(ref.SourceID)
	if err!=nil { return contract.ReadBatch{},err }
	file,err:=os.Open(path)
	if err!=nil { return contract.ReadBatch{},fmt.Errorf("open Pi session file: %w",err) }
	defer file.Close()

	info,err:=file.Stat()
	if err!=nil { return contract.ReadBatch{},fmt.Errorf("stat Pi session file: %w",err) }
	header,headerLine,err:=readHeader(file,a.maxRecordBytes)
	if err!=nil { return contract.ReadBatch{},fmt.Errorf("read Pi session header: %w",err) }
	if header.Type!="session" || header.ID!=ref.SessionID {
		return contract.ReadBatch{},fmt.Errorf("%w: Pi session header identity no longer matches %s",contract.ErrSourceChanged,path)
	}
	fingerprint:=sourceFingerprint(path,header)

	var offset int64
	hasher:=sha256.New()
	if cursor.Value=="" {
		offset=int64(len(headerLine))
		_,_=hasher.Write(headerLine)
	} else {
		var saved piCursor
		if err:=json.Unmarshal([]byte(cursor.Value),&saved);err!=nil || saved.Offset<=0 || saved.PrefixSHA256=="" {
			return contract.ReadBatch{},fmt.Errorf("invalid Pi session cursor")
		}
		headerEnd:=int64(len(headerLine))
		if saved.Offset<headerEnd || saved.Offset>info.Size() {
			return contract.ReadBatch{},fmt.Errorf("%w: Pi session cursor offset is outside the source file",contract.ErrSourceChanged)
		}
		if _,err:=file.Seek(0,io.SeekStart);err!=nil { return contract.ReadBatch{},err }
		if _,err:=io.CopyN(hasher,file,saved.Offset);err!=nil {
			return contract.ReadBatch{},fmt.Errorf("%w: cannot verify Pi session prefix: %v",contract.ErrSourceChanged,err)
		}
		if hex.EncodeToString(hasher.Sum(nil))!=saved.PrefixSHA256 {
			return contract.ReadBatch{},fmt.Errorf("%w: Pi session prefix changed",contract.ErrSourceChanged)
		}
		var lastByte [1]byte
		if _,err:=file.ReadAt(lastByte[:],saved.Offset-1);err!=nil || lastByte[0]!='\n' {
			return contract.ReadBatch{},fmt.Errorf("%w: Pi session cursor is not at a JSONL record boundary",contract.ErrSourceChanged)
		}
		offset=saved.Offset
	}
	if _,err:=file.Seek(offset,io.SeekStart);err!=nil { return contract.ReadBatch{},fmt.Errorf("seek Pi session file: %w",err) }

	reader:=bufio.NewReader(file)
	records:=make([]contract.RawRecord,0,a.maxRecords)
	for len(records)<a.maxRecords {
		if err:=ctx.Err();err!=nil { return contract.ReadBatch{},err }
		line,err:=readCompleteLine(reader,a.maxRecordBytes)
		if errors.Is(err,io.EOF) { break }
		if err!=nil { return contract.ReadBatch{},fmt.Errorf("read Pi JSONL record: %w",err) }
		offset+=int64(len(line))
		_,_=hasher.Write(line)

		var envelope entryEnvelope
		if err:=json.Unmarshal(bytesTrimNewline(line),&envelope);err!=nil {
			return contract.ReadBatch{},fmt.Errorf("decode Pi session entry at byte %d: %w",offset-int64(len(line)),err)
		}
		if envelope.ID=="" { return contract.ReadBatch{},fmt.Errorf("Pi session entry at byte %d has no ID",offset-int64(len(line))) }
		cursorAfter,err:=json.Marshal(piCursor{Offset:offset,PrefixSHA256:hex.EncodeToString(hasher.Sum(nil))})
		if err!=nil { return contract.ReadBatch{},fmt.Errorf("encode Pi cursor: %w",err) }
		records=append(records,contract.RawRecord{
			RecordID:envelope.ID,Payload:bytesTrimNewline(line),
			CursorAfter:contract.Cursor{Value:string(cursorAfter)},
		})
	}
	return contract.ReadBatch{Records:records,SourceFingerprint:fingerprint},nil
}

func (a *Adapter) Normalize(_ context.Context,ref contract.SessionRef,record contract.RawRecord)([]contract.SessionEvent,error) {
	var entry entryEnvelope
	if err:=json.Unmarshal(record.Payload,&entry);err!=nil {
		return nil,fmt.Errorf("decode Pi entry %s: %w",record.RecordID,err)
	}
	if entry.ID=="" || entry.ID!=record.RecordID { return nil,fmt.Errorf("Pi entry ID mismatch for record %s",record.RecordID) }
	content:=""
	actor:=""
	eventType:=""
	switch entry.Type {
	case "message":
		if entry.Message==nil { return nil,fmt.Errorf("Pi message entry %s has no message object",entry.ID) }
		text,err:=extractText(entry.Message.Content)
		if err!=nil { return nil,fmt.Errorf("extract Pi message text: %w",err) }
		content=strings.TrimSpace(text)
		switch entry.Message.Role {
		case "user":
			actor="user"; eventType="message.user"
		case "assistant":
			actor="assistant"; eventType="message.assistant"
		case "toolResult":
			actor="tool"; eventType="tool.result"
		default:
			return nil,nil
		}
	case "compaction":
		content=strings.TrimSpace(entry.Summary); actor="assistant"; eventType="session.compaction"
	case "branch_summary":
		content=strings.TrimSpace(entry.Summary); actor="assistant"; eventType="session.branch_summary"
	case "custom", "custom_message":
		text,err:=extractText(entry.Content)
		if err!=nil { return nil,fmt.Errorf("extract Pi custom message text: %w",err) }
		content=strings.TrimSpace(text); actor="assistant"; eventType="session.custom_message"
	default:
		// Model changes, thinking-level changes, labels and extension state do
		// not contain durable conversation text for the default Memory pipeline.
		return nil,nil
	}
	if content=="" { return nil,nil }
	occurredAt,err:=timeParse(entry.Timestamp)
	if err!=nil { return nil,fmt.Errorf("parse Pi entry timestamp %q: %w",entry.Timestamp,err) }
	metadata:=copyStringMap(ref.Metadata)
		if metadata==nil { metadata=map[string]string{} }
		metadata["pi.entry_type"]=entry.Type
		metadata["source_format"]="pi"
	if entry.ParentID!=nil { metadata["pi.parent_id"]=*entry.ParentID }
	if entry.CustomType!="" { metadata["pi.custom_type"]=entry.CustomType }
	event:=contract.SessionEvent{
		EventID:ref.SessionID+":"+entry.ID,
		AgentID:ref.AgentID,SessionID:ref.SessionID,EventType:eventType,
		Actor:actor,Content:content,OccurredAt:occurredAt,
		Source:contract.SourceLocator{URI:sourceURI(ref.SessionID),RecordID:entry.ID,Metadata:map[string]string{"agent":"pi","entry_type":entry.Type}},
		Metadata:metadata,
	}
	return []contract.SessionEvent{event},nil
}

func (a *Adapter) resolveSessionPath(sourceID string)(string,error) {
	if sourceID=="" { return "",errors.New("Pi session SourceID is required") }
	path,err:=filepath.Abs(sourceID)
	if err!=nil { return "",fmt.Errorf("resolve Pi session path: %w",err) }
	root,err:=filepath.EvalSymlinks(a.sessionDir)
	if err!=nil { return "",fmt.Errorf("resolve Pi session root: %w",err) }
	resolved,err:=filepath.EvalSymlinks(path)
	if err!=nil { return "",fmt.Errorf("resolve Pi session file: %w",err) }
	rel,err:=filepath.Rel(root,resolved)
	if err!=nil || rel==".." || strings.HasPrefix(rel,".."+string(os.PathSeparator)) {
		return "",fmt.Errorf("Pi session file is outside the configured session directory")
	}
	return resolved,nil
}

func readHeader(file *os.File,maxBytes int)(sessionHeader,[]byte,error) {
	if _,err:=file.Seek(0,io.SeekStart);err!=nil { return sessionHeader{},nil,err }
	reader:=bufio.NewReader(file)
	line,err:=readCompleteLine(reader,maxBytes)
	if err!=nil { return sessionHeader{},nil,err }
	var header sessionHeader
	if err:=json.Unmarshal(bytesTrimNewline(line),&header);err!=nil { return sessionHeader{},nil,err }
	return header,line,nil
}

func readCompleteLine(reader *bufio.Reader,maxBytes int)([]byte,error) {
	if maxBytes <= 0 { return nil, errors.New("maximum Pi JSONL record size must be positive") }
	line:=make([]byte,0,min(maxBytes,4096))
	for {
		chunk,err:=reader.ReadSlice('\n')
		if len(line)+len(chunk)>maxBytes {
			return nil,fmt.Errorf("Pi JSONL record exceeds %d bytes",maxBytes)
		}
		line=append(line,chunk...)
		if err==nil {
			if len(line)==0 || line[len(line)-1]!='\n' { return nil,io.EOF }
			return line,nil
		}
		if errors.Is(err,bufio.ErrBufferFull) { continue }
		if errors.Is(err,io.EOF) {
			// A final partial JSONL line may be mid-write. The caller does not
			// advance its durable cursor, so the next read starts at its beginning.
			return nil,io.EOF
		}
		return nil,err
	}
}

func bytesTrimNewline(line []byte)[]byte {
	if len(line)>0 && line[len(line)-1]=='\n' { line=line[:len(line)-1] }
	if len(line)>0 && line[len(line)-1]=='\r' { line=line[:len(line)-1] }
	return line
}

func copyStringMap(source map[string]string) map[string]string {
	if len(source)==0 { return nil }
	clone:=make(map[string]string,len(source))
	for key,value:=range source { clone[key]=value }
	return clone
}

func sourceURI(sessionID string) string {
	return "agent://pi/session/"+url.PathEscape(sessionID)
}

func sourceFingerprint(path string,header sessionHeader)string {
	sum:=sha256.Sum256([]byte(path+"\x00"+header.ID+"\x00"+header.Timestamp))
	return "sha256:"+hex.EncodeToString(sum[:])
}

func extractText(raw json.RawMessage)(string,error) {
	if len(raw)==0 || string(raw)=="null" { return "",nil }
	if raw[0]=='"' {
		var value string
		if err:=json.Unmarshal(raw,&value);err!=nil { return "",err }
		return value,nil
	}
	var blocks []contentBlock
	if err:=json.Unmarshal(raw,&blocks);err!=nil { return "",err }
	var builder strings.Builder
	for _,block:=range blocks {
		// Thinking blocks, images (including base64 payloads) and tool-call
		// arguments are deliberately excluded from the default normalized event.
		if block.Type=="text" && block.Text!="" {
			if builder.Len()>0 { builder.WriteString("\n") }
			builder.WriteString(block.Text)
		}
	}
	return builder.String(),nil
}

func timeParse(value string)(time.Time,error) {
	if strings.TrimSpace(value)=="" { return time.Time{},errors.New("timestamp is empty") }
	return time.Parse(time.RFC3339Nano,value)
}
