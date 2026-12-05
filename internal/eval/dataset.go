package eval

import (
	"hippora/internal/domain"
)

// RetrievalV1 is the first fixed retrieval dataset for Stage 0. It uses a
// small set of Hippora-flavored memories and queries with hand-labeled ground
// truth (docs 09 §14, Dataset D).
func RetrievalV1() Dataset {
	return Dataset{
		Name:    "retrieval-v1",
		Version: "0.1",
		Queries: []Query{
			{Query: "SQLite", Relevant: []string{"mem-sqlite"}},
			{Query: "PostgreSQL", Relevant: []string{"mem-pg"}},
			{Query: "作用域隔离", Relevant: []string{"mem-scope"}},
			{Query: "数据库", Relevant: []string{"mem-sqlite", "mem-pg"}},
		},
	}
}

// RetrievalSeedsV1 returns the memories that back RetrievalV1.
func RetrievalSeedsV1() []SeedMemory {
	return []SeedMemory{
		{
			ID:              domain.ID("mem-sqlite"),
			Content:         "Hippora Desktop 版本初期使用 SQLite 作为数据库",
			CognitiveType:   "semantic",
			ContentCategory: "project_fact",
			AgentID:         "agent-1",
			ProjectID:       "proj-1",
		},
		{
			ID:              domain.ID("mem-pg"),
			Content:         "SaaS 版本考虑使用 PostgreSQL 作为服务端数据库",
			CognitiveType:   "semantic",
			ContentCategory: "project_fact",
			AgentID:         "agent-1",
			ProjectID:       "proj-1",
		},
		{
			ID:              domain.ID("mem-scope"),
			Content:         "记忆模块必须按项目作用域隔离，防止数据泄露",
			CognitiveType:   "semantic",
			ContentCategory: "constraint",
			AgentID:         "agent-1",
			ProjectID:       "proj-1",
		},
		{
			ID:              domain.ID("mem-ui"),
			Content:         "用户偏好极简紧凑的界面设计",
			CognitiveType:   "semantic",
			ContentCategory: "user_preference",
			AgentID:         "agent-1",
			ProjectID:       "proj-1",
		},
		// A memory in a DIFFERENT project, to exercise scope isolation.
		{
			ID:              domain.ID("mem-other-project"),
			Content:         "另一个项目使用 MySQL 数据库",
			CognitiveType:   "semantic",
			ContentCategory: "project_fact",
			AgentID:         "agent-1",
			ProjectID:       "proj-2",
		},
	}
}

// ScopeIsolationV1 is a security-focused dataset: each query matches ONLY a
// memory in proj-2, so searching under the proj-1 scope must return ZERO
// results (docs 09 §11). Any hit is a cross-scope leak.
func ScopeIsolationV1() []string {
	return []string{
		"MySQL",
		"另一个项目",
	}
}
