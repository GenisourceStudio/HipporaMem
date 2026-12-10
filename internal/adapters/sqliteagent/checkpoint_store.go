// Package sqliteagent persists Agent Integration checkpoints in a dedicated
// schema namespace inside the user's existing Core SQLite database.
package sqliteagent

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"hippora/internal/agent/contract"
)

type CheckpointStore struct { db *sql.DB }

func OpenCheckpointStore(ctx context.Context, databasePath string) (*CheckpointStore, error) {
	path := strings.TrimSpace(databasePath)
	if path == "" || path == ":memory:" || strings.HasPrefix(path,"file:") {
		return nil, errors.New("Agent checkpoint store requires the same file-backed SQLite path as Core")
	}
	if _, err := filepath.Abs(path); err != nil { return nil, fmt.Errorf("resolve Core database path: %w",err) }

	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil { return nil, fmt.Errorf("open Agent checkpoint database: %w",err) }
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	if err := db.PingContext(ctx); err != nil { _ = db.Close(); return nil, fmt.Errorf("ping Agent checkpoint database: %w",err) }
	if err := requireCoreDatabase(ctx,db); err != nil { _ = db.Close(); return nil,err }
	if _, err := db.ExecContext(ctx,"PRAGMA journal_mode=WAL"); err != nil {
		_ = db.Close()
		return nil,fmt.Errorf("enable WAL for Agent checkpoints: %w",err)
	}
	if _, err := db.ExecContext(ctx,"PRAGMA busy_timeout=5000"); err != nil {
		_ = db.Close()
		return nil,fmt.Errorf("configure Agent checkpoint busy timeout: %w",err)
	}
	store := &CheckpointStore{db:db}
	if err := store.migrate(ctx); err != nil { _ = db.Close(); return nil,err }
	return store,nil
}

func requireCoreDatabase(ctx context.Context, db *sql.DB) error {
	for _, table := range []string{"core_schema_migrations","memories"} {
		var count int
		if err := db.QueryRowContext(ctx,"SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?",table).Scan(&count); err != nil {
			return fmt.Errorf("inspect Core database table %q: %w",table,err)
		}
		if count == 0 { return fmt.Errorf("Agent Checkpoint Store must share an initialized Core database; missing table %q",table) }
	}
	return nil
}

func (s *CheckpointStore) migrate(ctx context.Context) error {
	if _,err:=s.db.ExecContext(ctx,`CREATE TABLE IF NOT EXISTS adapter_schema_migrations(
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil { return fmt.Errorf("create Agent Integration migration table: %w",err) }
	var current int
	if err:=s.db.QueryRowContext(ctx,"SELECT COALESCE(MAX(version),0) FROM adapter_schema_migrations").Scan(&current); err!=nil {
		return fmt.Errorf("read Agent Integration schema version: %w",err)
	}
	if current > 1 { return fmt.Errorf("Agent Integration schema version %d is newer than supported version 1",current) }
	if current == 0 {
		tx,err:=s.db.BeginTx(ctx,nil)
		if err!=nil { return fmt.Errorf("begin Agent Integration migration: %w",err) }
		_,err=tx.ExecContext(ctx,`CREATE TABLE adapter_checkpoints(
			adapter_name TEXT NOT NULL CHECK(length(adapter_name) > 0),
			agent_id TEXT NOT NULL CHECK(length(agent_id) > 0),
			session_id TEXT NOT NULL CHECK(length(session_id) > 0),
			cursor_value TEXT NOT NULL DEFAULT '',
			source_fingerprint TEXT NOT NULL CHECK(length(source_fingerprint) > 0),
			last_event_key TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL,
			PRIMARY KEY(adapter_name,agent_id,session_id)
		)`)
		if err!=nil { _=tx.Rollback(); return fmt.Errorf("create adapter_checkpoints: %w",err) }
		if _,err=tx.ExecContext(ctx,`CREATE INDEX idx_adapter_checkpoints_updated
			ON adapter_checkpoints(updated_at)`); err!=nil {
			_=tx.Rollback()
			return fmt.Errorf("index adapter_checkpoints: %w",err)
		}
		if _,err=tx.ExecContext(ctx,"INSERT INTO adapter_schema_migrations(version,applied_at) VALUES(1,?)",time.Now().UTC().Format(time.RFC3339Nano)); err!=nil {
			_=tx.Rollback()
			return fmt.Errorf("record Agent Integration migration: %w",err)
		}
		if err=tx.Commit();err!=nil { return fmt.Errorf("commit Agent Integration migration: %w",err) }
	}
	return nil
}

func (s *CheckpointStore) Load(ctx context.Context, ref contract.SessionRef, adapterName string) (contract.Checkpoint,error) {
	var checkpoint contract.Checkpoint
	var cursor,updatedAt string
	err:=s.db.QueryRowContext(ctx,`SELECT cursor_value,source_fingerprint,last_event_key,updated_at
		FROM adapter_checkpoints WHERE adapter_name=? AND agent_id=? AND session_id=?`,
		adapterName,ref.AgentID,ref.SessionID).Scan(&cursor,&checkpoint.SourceFingerprint,&checkpoint.LastEventKey,&updatedAt)
	if err!=nil {
		if errors.Is(err,sql.ErrNoRows) { return contract.Checkpoint{},contract.ErrCheckpointNotFound }
		return contract.Checkpoint{},fmt.Errorf("load Agent checkpoint: %w",err)
	}
	checkpoint.AdapterName=adapterName
	checkpoint.AgentID=ref.AgentID
	checkpoint.SessionID=ref.SessionID
	checkpoint.Cursor=contract.Cursor{Value:cursor}
	checkpoint.UpdatedAt,err=time.Parse(time.RFC3339Nano,updatedAt)
	if err!=nil { return contract.Checkpoint{},fmt.Errorf("parse Agent checkpoint timestamp: %w",err) }
	return checkpoint,nil
}

func (s *CheckpointStore) Save(ctx context.Context, checkpoint contract.Checkpoint) error {
	if checkpoint.AdapterName=="" || checkpoint.AgentID=="" || checkpoint.SessionID=="" {
		return errors.New("checkpoint adapter, Agent, and session identity are required")
	}
	if checkpoint.SourceFingerprint=="" { return errors.New("checkpoint source fingerprint is required") }
	if checkpoint.UpdatedAt.IsZero() { checkpoint.UpdatedAt=time.Now().UTC() }
	_,err:=s.db.ExecContext(ctx,`INSERT INTO adapter_checkpoints(
		adapter_name,agent_id,session_id,cursor_value,source_fingerprint,last_event_key,updated_at
	) VALUES(?,?,?,?,?,?,?)
	ON CONFLICT(adapter_name,agent_id,session_id) DO UPDATE SET
		cursor_value=excluded.cursor_value,
		source_fingerprint=excluded.source_fingerprint,
		last_event_key=excluded.last_event_key,
		updated_at=excluded.updated_at`,
		checkpoint.AdapterName,checkpoint.AgentID,checkpoint.SessionID,
		checkpoint.Cursor.Value,checkpoint.SourceFingerprint,checkpoint.LastEventKey,
		checkpoint.UpdatedAt.UTC().Format(time.RFC3339Nano))
	if err!=nil { return fmt.Errorf("save Agent checkpoint: %w",err) }
	return nil
}

func (s *CheckpointStore) Close() error { return s.db.Close() }

var _ contract.CheckpointStore = (*CheckpointStore)(nil)
