package sqlitecore

import (
	"context"
	"fmt"
)

// IntegrityFinding is one category of integrity problem found by the audit.
// Count is the number of offending rows; Samples lists up to a few IDs.
type IntegrityFinding struct {
	Check   string   `json:"check"`
	Count   int      `json:"count"`
	Samples []string `json:"samples,omitempty"`
}

// IntegrityReport is the INF-003 Core SQLite integrity audit result.
type IntegrityReport struct {
	OK       bool               `json:"ok"`
	Findings []IntegrityFinding `json:"findings,omitempty"`
	Counts   map[string]int     `json:"counts"` // informational row counts
}

// AuditIntegrity checks derived-index drift, orphan relations/operations and
// SQLite-level consistency on a Core database. It is read-only.
func AuditIntegrity(ctx context.Context, store *Store) (IntegrityReport, error) {
	if store == nil {
		return IntegrityReport{}, fmt.Errorf("core store is required")
	}
	db := store.db
	report := IntegrityReport{OK: true, Counts: map[string]int{}}
	add := func(check string, count int, query string) error {
		if count == 0 {
			return nil
		}
		report.OK = false
		report.Findings = append(report.Findings, IntegrityFinding{Check: check, Count: count})
		return nil
	}
	countQuery := func(q string) (int, error) {
		var n int
		if err := db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			return 0, fmt.Errorf("%s: %w", q, err)
		}
		return n, nil
	}

	// The vector index schema is owned by the optional sqlitevector adapter;
	// its tables may not exist in a Core store without vector indexing.
	hasVectors := false
	{
		var n int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='memory_vectors'").Scan(&n); err != nil {
			return report, err
		}
		hasVectors = n > 0
	}
	// informational counts
	countMap := map[string]string{
		"memories":          "SELECT COUNT(*) FROM memories",
		"memory_fts":        "SELECT COUNT(*) FROM memory_fts",
		"memory_relations":  "SELECT COUNT(*) FROM memory_relations",
		"memory_operations": "SELECT COUNT(*) FROM memory_operations",
	}
	if hasVectors {
		countMap["memory_vectors"] = "SELECT COUNT(*) FROM memory_vectors"
	}
	for name, q := range countMap {
		n, err := countQuery(q)
		if err != nil {
			return report, err
		}
		report.Counts[name] = n
	}

	// SQLite native integrity + FK check
	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
		return report, err
	}
	if integrity != "ok" {
		report.OK = false
		report.Findings = append(report.Findings, IntegrityFinding{Check: "sqlite_integrity_check", Count: 1, Samples: []string{integrity}})
	}
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return report, err
	}
	fkCount := 0
	for rows.Next() {
		fkCount++
	}
	rows.Close()
	if fkCount > 0 {
		report.OK = false
		report.Findings = append(report.Findings, IntegrityFinding{Check: "foreign_key_check", Count: fkCount})
	}

	checks := map[string]string{
		"orphan_relation_source":           "SELECT COUNT(*) FROM memory_relations r WHERE NOT EXISTS (SELECT 1 FROM memories m WHERE m.id=r.source_memory_id)",
		"orphan_relation_target":           "SELECT COUNT(*) FROM memory_relations r WHERE NOT EXISTS (SELECT 1 FROM memories m WHERE m.id=r.target_memory_id)",
		"orphan_operation_target":          "SELECT COUNT(*) FROM memory_operations o WHERE o.target_memory_id<>'' AND NOT EXISTS (SELECT 1 FROM memories m WHERE m.id=o.target_memory_id)",
		"orphan_fts_row":                   "SELECT COUNT(*) FROM memory_fts f WHERE NOT EXISTS (SELECT 1 FROM memories m WHERE m.id=f.memory_id)",
		"missing_fts_for_live_memory":      "SELECT COUNT(*) FROM memories m WHERE m.status<>'deleted' AND NOT EXISTS (SELECT 1 FROM memory_fts f WHERE f.memory_id=m.id)",
		"fts_row_for_deleted_memory":       "SELECT COUNT(*) FROM memory_fts f JOIN memories m ON m.id=f.memory_id WHERE m.status='deleted'",
		"memory_without_created_operation": "SELECT COUNT(*) FROM memories m WHERE NOT EXISTS (SELECT 1 FROM memory_operations o WHERE o.target_memory_id=m.id AND o.operation_type='memory_created')",
	}
	// deterministic order for report
	order := []string{"orphan_relation_source", "orphan_relation_target", "orphan_operation_target", "orphan_fts_row", "missing_fts_for_live_memory", "fts_row_for_deleted_memory", "memory_without_created_operation"}
	for _, name := range order {
		n, err := countQuery(checks[name])
		if err != nil {
			return report, err
		}
		if err := add(name, n, ""); err != nil {
			return report, err
		}
	}
	if hasVectors {
		vectorChecks := []struct{ name, query string }{
			{"orphan_vector", "SELECT COUNT(*) FROM memory_vectors v WHERE NOT EXISTS (SELECT 1 FROM memories m WHERE m.id=v.memory_id)"},
			{"vector_revision_drift", "SELECT COUNT(*) FROM memory_vectors v JOIN memories m ON m.id=v.memory_id WHERE v.memory_updated_at<>m.updated_at"},
		}
		for _, c := range vectorChecks {
			n, err := countQuery(c.query)
			if err != nil {
				return report, err
			}
			if err := add(c.name, n, ""); err != nil {
				return report, err
			}
		}
	}
	return report, nil
}
