package app

import (
	"context"
	"testing"

	"hippora/internal/adapters/sqlite"
	"hippora/internal/domain"
)

func TestScopeResolveType(t *testing.T) {
	tests := []struct {
		name    string
		scope   Scope
		want    domain.ScopeType
		wantErr bool
	}{
		{name: "defaults to personal", scope: Scope{}, want: domain.ScopePersonal},
		{name: "project inferred from project id", scope: Scope{AgentID: "agent-a", ProjectID: "project-a"}, want: domain.ScopeProject},
		{name: "explicit personal", scope: Scope{Type: domain.ScopePersonal, AgentID: "agent-a"}, want: domain.ScopePersonal},
		{name: "explicit project", scope: Scope{Type: domain.ScopeProject, ProjectID: "project-a"}, want: domain.ScopeProject},
		{name: "project requires project id", scope: Scope{Type: domain.ScopeProject}, wantErr: true},
		{name: "agent private requires agent id", scope: Scope{Type: domain.ScopeAgentPrivate}, wantErr: true},
		{name: "agent private rejects project id", scope: Scope{Type: domain.ScopeAgentPrivate, AgentID: "agent-a", ProjectID: "project-a"}, wantErr: true},
		{name: "personal rejects project id", scope: Scope{Type: domain.ScopePersonal, ProjectID: "project-a"}, wantErr: true},
		{name: "unknown scope is rejected", scope: Scope{Type: "tenant"}, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.scope.ResolveType()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ResolveType() error = nil, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveType() error = %v", err)
			}
			if got != tc.want {
				t.Fatalf("ResolveType() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIngestPersistsAgentPrivateScope(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer store.Close()

	ingest := NewIngestService(store, nil, func() domain.ID { return UUID() }, nil, nil)
	result, err := ingest.Ingest(ctx, IngestInput{
		EventType: "conversation.completed",
		Scope: Scope{
			Type:    domain.ScopeAgentPrivate,
			AgentID: "agent-a",
		},
		Source:  SourceInput{SourceType: "conversation", SourceRef: "session/1"},
		Content: ContentInput{Text: "Agent-private fact for this agent."},
	})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}

	event, err := store.Events().Get(ctx, domain.ID(result.EventID))
	if err != nil {
		t.Fatalf("get event: %v", err)
	}
	if event.ScopeType != domain.ScopeAgentPrivate {
		t.Fatalf("event scope type = %q, want %q", event.ScopeType, domain.ScopeAgentPrivate)
	}
	if event.AgentID != "agent-a" {
		t.Fatalf("event agent id = %q, want agent-a", event.AgentID)
	}
}
