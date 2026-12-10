package evaluation

import "fmt"

// DatasetKind identifies the curation provenance of an evaluation dataset.
type DatasetKind string

const (
	DatasetKindSynthetic DatasetKind = "synthetic"
	DatasetKindHumanCurated DatasetKind = "human_curated"
)

func validDatasetKind(kind DatasetKind) bool {
	return kind == DatasetKindSynthetic || kind == DatasetKindHumanCurated
}

func validateDatasetKind(kind DatasetKind) error {
	if !validDatasetKind(kind) {
		return fmt.Errorf("dataset kind must be %q or %q, got %q", DatasetKindSynthetic, DatasetKindHumanCurated, kind)
	}
	return nil
}
