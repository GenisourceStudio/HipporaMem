package evaluation

import (
	"strings"
	"testing"

	consolidation "hippora/internal/consolidation/domain"
)

func TestLoadJSONLAndEvaluateMetrics(t *testing.T) {
	raw := `{"version":"v1","case":{"id":"create","description":"new fact","expected_action":"create"}}
{"case":{"id":"noop","description":"duplicate fact","expected_action":"noop"}}
{"case":{"id":"update","description":"changed fact","expected_action":"update","expected_target_ids":["m-1"]}}
{"case":{"id":"conflict","description":"contradictory fact","expected_action":"conflict","expected_target_ids":["m-2"]}}
`
	dataset, err := LoadJSONL(strings.NewReader(raw))
	if err != nil { t.Fatal(err) }
	predictions := []Prediction{
		{CaseID:"create", Action:consolidation.ActionCreate, Confidence:.9},
		{CaseID:"noop", Action:consolidation.ActionCreate, Confidence:.8},
		{CaseID:"update", Action:consolidation.ActionUpdate, TargetIDs:[]string{"m-1"}, Confidence:.7},
		{CaseID:"conflict", Action:consolidation.ActionConflict, TargetIDs:[]string{"m-2"}, Confidence:.6},
	}
	got, err := Evaluate(dataset, predictions, 5)
	if err != nil { t.Fatal(err) }
	if got.Total != 4 || got.ActionCorrect != 3 || got.TargetExactCorrect != 3 { t.Fatalf("unexpected counts: %+v", got) }
	if got.MutationFalsePositives != 1 || got.MutationFalseNegatives != 0 { t.Fatalf("unexpected mutation errors: %+v", got) }
	if got.SurvivorSamples != 0 { t.Fatalf("unexpected survivor samples: %+v", got) }
	if got.ConfidenceBrierScore <= 0 || got.ConfidenceECE <= 0 { t.Fatalf("expected non-zero calibration errors: %+v", got) }
}

func TestLoadJSONLRejectsDuplicateIDsAndMixedVersions(t *testing.T) {
	for _, raw := range []string{
		"{\"version\":\"v1\",\"case\":{\"id\":\"x\",\"description\":\"a\",\"expected_action\":\"noop\"}}\n{\"case\":{\"id\":\"x\",\"description\":\"b\",\"expected_action\":\"noop\"}}",
		"{\"version\":\"v1\",\"case\":{\"id\":\"x\",\"description\":\"a\",\"expected_action\":\"noop\"}}\n{\"version\":\"v2\",\"case\":{\"id\":\"y\",\"description\":\"b\",\"expected_action\":\"noop\"}}",
	} {
		if _, err := LoadJSONL(strings.NewReader(raw)); err == nil { t.Fatal("expected dataset validation error") }
	}
}

func TestEvaluateRequiresCompletePredictions(t *testing.T) {
	d := Dataset{Version:"v1", Cases:[]Case{{ID:"x", Description:"noop", ExpectedAction:consolidation.ActionNoop}}}
	if _, err := Evaluate(d, nil, 10); err == nil { t.Fatal("expected missing prediction error") }
	if _, err := Evaluate(d, []Prediction{{CaseID:"x", Action:consolidation.ActionNoop, Confidence:1.1}}, 10); err == nil { t.Fatal("expected confidence validation error") }
}

func TestLoadBuiltinDataset(t *testing.T) {
	dataset, err := LoadBuiltinDataset()
	if err != nil { t.Fatal(err) }
	if dataset.Version != "v1" || len(dataset.Cases) != 12 { t.Fatalf("unexpected built-in dataset: version=%q cases=%d", dataset.Version, len(dataset.Cases)) }
	if dataset.Cases[3].ExpectedSurvivorID != "memory-002" { t.Fatalf("expected merge survivor metadata, got %+v", dataset.Cases[3]) }
}

func TestEvaluateScoresMergeSurvivorSeparately(t *testing.T) {
	d := Dataset{Version:"v1", Cases:[]Case{{ID:"merge", Description:"merge two memories", ExpectedAction:consolidation.ActionMerge, ExpectedTargetIDs:[]string{"a","b"}, ExpectedSurvivorID:"a"}}}
	p := []Prediction{{CaseID:"merge", Action:consolidation.ActionMerge, TargetIDs:[]string{"b","a"}, SurvivorID:"b", Confidence:.8}}
	got, err := Evaluate(d,p,5)
	if err != nil { t.Fatal(err) }
	if got.TargetSelectionAccuracy != 1 || got.SurvivorSelectionAccuracy != 0 || got.SurvivorSamples != 1 { t.Fatalf("unexpected survivor metrics: %+v", got) }
}
