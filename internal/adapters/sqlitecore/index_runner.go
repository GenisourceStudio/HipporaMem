package sqlitecore

import (
	"context"
	"strings"
)

// IndexRunnerChecksAndRepairs is the Background Worker IndexTask adapter:
// it runs the read-only AuditIntegrity and, when it finds derived-index
// drift (FTS-related findings), rebuilds the derived FTS index.
type IndexRunner struct{ store *Store }

func NewIndexRunner(store *Store) *IndexRunner { return &IndexRunner{store: store} }

func (r *IndexRunner) CheckAndRepair(ctx context.Context) (findings int, changed bool, err error) {
	report, err := AuditIntegrity(ctx, r.store)
	if err != nil {
		return 0, false, err
	}
	findings = len(report.Findings)
	ftsDrift := false
	for _, f := range report.Findings {
		if strings.Contains(f.Check, "fts") {
			ftsDrift = true
		}
	}
	if !ftsDrift {
		return findings, false, nil
	}
	if _, err := RebuildFTS(ctx, r.store); err != nil {
		return findings, false, err
	}
	return findings, true, nil
}
