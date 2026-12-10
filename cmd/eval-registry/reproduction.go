package main

import (
	"fmt"
	"strings"

	"hippora/internal/benchmark"
)

func reproduceRegisteredRelease(registryPath, baselineRegistryPath, ledgerPath, decisionID string) (benchmark.ReproductionReport, error) {
	record, err := benchmark.FindReleaseDecision(ledgerPath, decisionID)
	if err != nil { return benchmark.ReproductionReport{}, err }
	original, _, err := benchmark.VerifyReleaseDecision(ledgerPath, decisionID)
	if err != nil {
		report := benchmark.NewReproductionReport(decisionID, nil, nil, err)
		return report, nil
	}
	if len(original.Repeated.RunIDs) < 2 || len(original.Repeated.RunIDs) != len(original.Runs) {
		report := benchmark.NewReproductionReport(decisionID, &original, nil, fmt.Errorf("release artifact run evidence is incomplete"))
		return report, nil
	}
	runIDs := strings.Join(original.Repeated.RunIDs, ",")
	replayed, replayErr := releaseRegisteredRuns(registryPath, baselineRegistryPath, original.Baseline.BaselineID, runIDs, original.ProfilePath)
	if replayErr != nil {
		report := benchmark.NewReproductionReport(decisionID, &original, nil, replayErr)
		return report, nil
	}
	_ = record
	report := benchmark.NewReproductionReport(decisionID, &original, &replayed, nil)
	return report, nil
}
