package benchmark

import (
	"fmt"
	"sort"
	"strings"
)

type RunFilter struct {
	Domain string
	DatasetKind DatasetKind
	DatasetVersion string
	RunnerVersion string
}

type RunInspection struct {
	Record RunRecord `json:"record"`
	ArtifactVerified bool `json:"artifact_verified"`
}

// QueryRegistry returns matching records in deterministic chronological order.
// Empty filter fields are ignored.
func QueryRegistry(path string, filter RunFilter) ([]RunRecord, error) {
	if strings.TrimSpace(filter.Domain) == "" && filter.DatasetKind != "" {
		if err := ValidateDatasetKind(filter.DatasetKind); err != nil { return nil, err }
	}
	records, err := LoadRegistry(path)
	if err != nil { return nil, err }
	matches := make([]RunRecord, 0, len(records))
	for _, record := range records {
		if filter.Domain != "" && record.Domain != filter.Domain { continue }
		if filter.DatasetKind != "" && record.DatasetKind != filter.DatasetKind { continue }
		if filter.DatasetVersion != "" && record.DatasetVersion != filter.DatasetVersion { continue }
		if filter.RunnerVersion != "" && record.RunnerVersion != filter.RunnerVersion { continue }
		matches = append(matches, record)
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].RecordedAt.Equal(matches[j].RecordedAt) { return matches[i].RunID < matches[j].RunID }
		return matches[i].RecordedAt.Before(matches[j].RecordedAt)
	})
	return matches, nil
}

// FindRun resolves exactly one run ID. Duplicate IDs are rejected by LoadRegistry.
func FindRun(path, runID string) (RunRecord, error) {
	if strings.TrimSpace(runID) == "" { return RunRecord{}, fmt.Errorf("run ID is required") }
	records, err := LoadRegistry(path)
	if err != nil { return RunRecord{}, err }
	for _, record := range records { if record.RunID == runID { return record, nil } }
	return RunRecord{}, fmt.Errorf("run ID %q not found in benchmark registry", runID)
}

// InspectRun verifies the report bytes against the immutable digest recorded
// in the registry before returning a successful inspection.
func InspectRun(path, runID string) (RunInspection, error) {
	record, err := FindRun(path, runID)
	if err != nil { return RunInspection{}, err }
	if err := VerifyReportArtifact(record); err != nil { return RunInspection{}, fmt.Errorf("verify run %q artifact: %w", runID, err) }
	return RunInspection{Record: record, ArtifactVerified: true}, nil
}
