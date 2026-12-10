// Package benchmark contains domain-neutral benchmark metadata shared by
// evaluation domains.
package benchmark

import "fmt"

// DatasetKind identifies how benchmark ground truth was produced.
type DatasetKind string

const (
	DatasetKindSynthetic DatasetKind = "synthetic"
	DatasetKindHumanCurated DatasetKind = "human_curated"
)

func ValidDatasetKind(kind DatasetKind) bool {
	return kind == DatasetKindSynthetic || kind == DatasetKindHumanCurated
}

func ValidateDatasetKind(kind DatasetKind) error {
	if !ValidDatasetKind(kind) {
		return fmt.Errorf("dataset kind must be %q or %q, got %q", DatasetKindSynthetic, DatasetKindHumanCurated, kind)
	}
	return nil
}
