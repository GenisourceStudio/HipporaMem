// Command eval-registry queries, verifies, and compares memory evaluation runs.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hippora/internal/benchmark"
)

func main() {
	registry := flag.String("registry", "artifacts/memory-evaluation.jsonl", "shared benchmark registry JSONL")
	command := flag.String("command", "list", "operation: list, inspect, verify, compare, summarize, promote-baseline, list-baselines, verify-baseline, release, release-history, inspect-release, or verify-release, reproduce-release, reproduction-history, inspect-reproduction, verify-reproduction, or verify-reproduction-history")
	domain := flag.String("domain", "", "optional evaluation domain filter")
	kind := flag.String("dataset-kind", "", "optional dataset provenance filter")
	version := flag.String("dataset-version", "", "optional dataset version filter")
	runner := flag.String("runner-version", "", "optional runner version filter")
	runID := flag.String("run-id", "", "run ID for inspect or verify")
	baselineID := flag.String("baseline-run-id", "", "baseline run ID for compare")
	candidateID := flag.String("candidate-run-id", "", "candidate run ID for compare")
	gatesPath := flag.String("gates", "", "optional JSON file with domain-specific metric min/max thresholds")
	runIDs := flag.String("run-ids", "", "comma-separated run IDs for repeated evaluation summarize")
	baselineRegistry := flag.String("baseline-registry", "artifacts/memory-evaluation-baselines.jsonl", "append-only immutable baseline registry JSONL")
	releaseLedger := flag.String("decision-ledger", "artifacts/release-decisions.jsonl", "append-only release decision ledger JSONL")
	releaseArtifact := flag.String("decision-artifact", "", "optional output path for immutable release decision artifact")
	decisionID := flag.String("decision-id", "", "release decision ID for inspect-release, verify-release, or reproduce-release")
	reproductionReport := flag.String("reproduction-report", "", "optional immutable output path for reproduce-release report")
	reproductionRegistry := flag.String("reproduction-registry", "artifacts/reproduction-history.jsonl", "append-only reproduction history JSONL")
	reproductionID := flag.String("reproduction-id", "", "reproduction ID for inspect-reproduction or verify-reproduction")
	archiveDir := flag.String("reproduction-archive", "", "directory for immutable reproduction report archive")
	restoreDir := flag.String("restore-dir", "", "new destination directory for restored reproduction reports")
	reproductionIDs := flag.String("reproduction-ids", "", "optional comma-separated reproduction IDs to restore; omit to restore all")
	reproductionStatus := flag.String("reproduction-status", "", "optional reproduction status filter")
	baselineName := flag.String("baseline-id", "", "baseline ID for promotion or verification")
	baselineRef := flag.String("baseline-ref", "", "promoted baseline ID to use as the comparison baseline")
	profilePath := flag.String("profile", "", "optional reusable evaluation profile JSON")
	flag.Parse()

	var value any
	var err error
	releaseApproved:=true
	switch *command {
	case "list":
		value, err = benchmark.QueryRegistry(*registry, benchmark.RunFilter{Domain:*domain,DatasetKind:benchmark.DatasetKind(*kind),DatasetVersion:*version,RunnerVersion:*runner})
	case "inspect", "verify":
		if *runID == "" { fail("-run-id is required for %s", *command) }
		var inspection benchmark.RunInspection
		inspection, err = benchmark.InspectRun(*registry, *runID)
		if err == nil { value = inspection }
	case "compare":
		if *candidateID == "" || (*baselineID == "" && *baselineRef == "") || (*baselineID != "" && *baselineRef != "") { fail("provide exactly one of -baseline-run-id or -baseline-ref, plus -candidate-run-id") }
		resolvedBaselineID := *baselineID
		if *baselineRef != "" {
			var promoted benchmark.BaselineRecord
			promoted, err = benchmark.VerifyBaseline(*registry,*baselineRegistry,*baselineRef)
			if err == nil { resolvedBaselineID = promoted.RunID }
		}
		if err == nil { value, err = compareRegisteredRuns(*registry,resolvedBaselineID,*candidateID,*gatesPath,*profilePath) }
	case "summarize":
		if *runIDs == "" { fail("-run-ids is required for summarize") }
		value, err = summarizeRegisteredRuns(*registry,*runIDs,*gatesPath,*profilePath)
	case "promote-baseline":
		if *baselineName == "" || *runID == "" { fail("-baseline-id and -run-id are required for promote-baseline") }
		value, err = benchmark.PromoteBaseline(*registry,*baselineRegistry,*baselineName,*runID)
	case "list-baselines":
		value, err = benchmark.LoadBaselines(*baselineRegistry)
	case "verify-baseline":
		if *baselineName == "" { fail("-baseline-id is required for verify-baseline") }
		value, err = benchmark.VerifyBaseline(*registry,*baselineRegistry,*baselineName)
	case "release":
		var artifact benchmark.ReleaseArtifact
		artifact, err = releaseRegisteredRuns(*registry,*baselineRegistry,*baselineRef,*runIDs,*profilePath)
		if err==nil {
			artifactPath:=*releaseArtifact
			if artifactPath=="" { artifactPath=filepath.Join("artifacts","releases",artifact.DecisionID+".json") }
			var record benchmark.ReleaseLedgerRecord
			record,err=benchmark.PublishReleaseArtifact(*releaseLedger,artifactPath,artifact)
			if err==nil { value=map[string]any{"ledger_record":record,"artifact":artifact};releaseApproved=artifact.Decision.Status==benchmark.ReleaseApproved }
		}
	case "release-history":
		value,err=benchmark.LoadReleaseLedger(*releaseLedger)
	case "inspect-release", "verify-release":
		if *decisionID=="" { fail("-decision-id is required for %s",*command) }
		var artifact benchmark.ReleaseArtifact
		var record benchmark.ReleaseLedgerRecord
		artifact,record,err=benchmark.VerifyReleaseDecision(*releaseLedger,*decisionID)
		if err==nil { value=map[string]any{"ledger_record":record,"artifact":artifact} }
	case "reproduction-history":
		value, err = benchmark.QueryReproductionHistory(*reproductionRegistry, benchmark.ReproductionHistoryFilter{DecisionID:*decisionID, Status:benchmark.ReproductionStatus(*reproductionStatus)})
	case "inspect-reproduction":
		if *reproductionID == "" { fail("-reproduction-id is required for inspect-reproduction") }
		var report benchmark.ReproductionReport
		var record benchmark.ReproductionHistoryRecord
		report, record, err = benchmark.VerifyReproductionHistory(*reproductionRegistry, *reproductionID)
		if err == nil { value = map[string]any{"history_record":record,"report":report,"verified":true} }
	case "verify-reproduction":
		if *reproductionID == "" { fail("-reproduction-id is required for verify-reproduction") }
		var report benchmark.ReproductionReport
		var record benchmark.ReproductionHistoryRecord
		report, record, err = benchmark.VerifyReproductionHistory(*reproductionRegistry, *reproductionID)
		if err == nil { value = map[string]any{"history_record":record,"report":report,"verified":true} }
	case "verify-reproduction-history":
		value, err = benchmark.VerifyReproductionHistoryRegistry(*reproductionRegistry)
	case "archive-reproduction-history":
		if *archiveDir == "" { fail("-reproduction-archive is required for archive-reproduction-history") }
		value, err = benchmark.ArchiveReproductionHistory(*reproductionRegistry, *archiveDir)
	case "verify-reproduction-archive":
		if *archiveDir == "" { fail("-reproduction-archive is required for verify-reproduction-archive") }
		value, err = benchmark.VerifyReproductionArchive(*archiveDir)
	case "inspect-reproduction-archive":
		if *archiveDir == "" { fail("-reproduction-archive is required for inspect-reproduction-archive") }
		value, err = benchmark.InspectReproductionArchive(*archiveDir)
	case "restore-reproduction-history":
		if *archiveDir == "" || *restoreDir == "" { fail("-reproduction-archive and -restore-dir are required for restore-reproduction-history") }
		var ids []string
		if strings.TrimSpace(*reproductionIDs) != "" { ids = strings.Split(*reproductionIDs, ",") }
		value, err = benchmark.RestoreReproductionArchive(*archiveDir, *restoreDir, ids)
	case "verify-restored-reproduction-history":
		if *restoreDir == "" { fail("-restore-dir is required for verify-restored-reproduction-history") }
		value, err = benchmark.VerifyReproductionRestore(*restoreDir)
	case "reproduce-release":
		if *decisionID=="" { fail("-decision-id is required for reproduce-release") }
		var report benchmark.ReproductionReport
		report,err=reproduceRegisteredRelease(*registry,*baselineRegistry,*releaseLedger,*decisionID)
		if err==nil {
			reportPath:=*reproductionReport
			if reportPath=="" { reportPath=filepath.Join("artifacts","reproductions",*decisionID+"-"+time.Now().UTC().Format("20060102T150405.000000000Z")+".json") }
			err=benchmark.WriteReproductionReport(reportPath,report)
			if err==nil {
				var historyRecord benchmark.ReproductionHistoryRecord
				historyRecord, err = benchmark.NewReproductionHistoryRecord(reportPath, report, time.Now().UTC())
				if err == nil { err = benchmark.AppendReproductionHistory(*reproductionRegistry, historyRecord) }
				if err == nil { value=map[string]any{"report_path":reportPath,"report":report,"history_record":historyRecord} }
			}
		}
	default:
		fail("unsupported command %q; expected list, inspect, verify, compare, summarize, promote-baseline, list-baselines, verify-baseline, release, release-history, inspect-release, verify-release, reproduce-release, reproduction-history, inspect-reproduction, verify-reproduction, verify-reproduction-history, archive-reproduction-history, or verify-reproduction-archive", *command)
	}
	if err != nil { fail("%s: %v", *command, err) }
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil { fail("encode result: %v", err) }
	fmt.Fprintln(os.Stdout, string(encoded))
	if result,ok:=value.(comparisonOutput);ok && result.QualityGatePassed!=nil && !*result.QualityGatePassed { os.Exit(1) }
	if result,ok:=value.(benchmark.ReproductionHistoryVerification);ok && result.Failed > 0 { os.Exit(1) }
	if result,ok:=value.(benchmark.ReproductionArchiveVerification);ok && result.Failed > 0 { os.Exit(1) }
	if result,ok:=value.(benchmark.ReproductionArchiveInspection);ok && result.Failed > 0 { os.Exit(1) }
	if result,ok:=value.(benchmark.ReproductionRestoreVerification);ok && result.Failed > 0 { os.Exit(1) }
	if result,ok:=value.(repeatedOutput);ok && result.QualityGatePassed!=nil && !*result.QualityGatePassed { os.Exit(1) }
	if result,ok:=value.(benchmark.ReleaseDecision);ok && result.Status!=benchmark.ReleaseApproved { os.Exit(1) }
	if !releaseApproved { os.Exit(1) }
	if result,ok:=value.(map[string]any);ok {
		if report,exists:=result["report"].(benchmark.ReproductionReport);exists && report.Status!=benchmark.ReproductionIdentical { os.Exit(1) }
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
