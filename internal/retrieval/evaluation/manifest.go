package evaluation

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"hippora/internal/core/domain"
)

type Manifest struct {
	Version string `json:"version"`
	DatasetKind DatasetKind `json:"dataset_kind"`
	Cutoffs []int `json:"cutoffs"`
	Config RunnerConfig `json:"retrieval"`
}

func LoadManifest(r io.Reader) (Manifest, error) {
	decoder := json.NewDecoder(r)
	decoder.DisallowUnknownFields()
	var manifest Manifest
	if err := decoder.Decode(&manifest); err != nil { return Manifest{}, fmt.Errorf("decode retrieval manifest: %w", err) }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return Manifest{}, errors.New("retrieval manifest must contain exactly one JSON object") }
	if manifest.Version == "" { return Manifest{}, errors.New("manifest version is required") }
	if err := validateManifestKind(manifest.DatasetKind); err != nil { return Manifest{}, err }
	if len(manifest.Cutoffs) == 0 { return Manifest{}, errors.New("at least one metric cutoff is required") }
	seen := map[int]bool{}
	for _, k := range manifest.Cutoffs {
		if k < 1 || k > 1000 { return Manifest{}, fmt.Errorf("cutoff %d must be within [1,1000]", k) }
		if seen[k] { return Manifest{}, fmt.Errorf("duplicate cutoff %d", k) }
		seen[k] = true
	}
	if _, err := NormalizeRunnerConfig(manifest.Config); err != nil { return Manifest{}, err }
	return manifest, nil
}

func validateManifestKind(kind DatasetKind) error {
	if kind != DatasetKindSynthetic && kind != DatasetKindHumanCurated {
		return fmt.Errorf("unsupported dataset kind %q", kind)
	}
	return nil
}

// Keep domain imported here as a compile-time contract for manifest scope data.
var _ = domain.Scope{}
