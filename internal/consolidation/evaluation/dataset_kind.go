package evaluation

import "hippora/internal/benchmark"

// DatasetKind aliases the shared benchmark provenance type.
type DatasetKind = benchmark.DatasetKind

const (
	DatasetKindSynthetic = benchmark.DatasetKindSynthetic
	DatasetKindHumanCurated = benchmark.DatasetKindHumanCurated
)

func validDatasetKind(kind DatasetKind) bool {
	return benchmark.ValidDatasetKind(kind)
}

func validateDatasetKind(kind DatasetKind) error {
	return benchmark.ValidateDatasetKind(kind)
}
