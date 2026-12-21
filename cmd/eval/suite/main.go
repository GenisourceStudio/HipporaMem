// Command eval-suite is the lightweight offline evaluation orchestrator: it
// runs a list of evaluation commands (from a JSON suite file) sequentially,
// records exit status + duration, and writes a summary JSON report so a
// regression run can be reviewed in one place.
//
//	{
//	  "steps": [
//	    {"name":"locomo-evidence-k10", "command":"go", "args":["run","./cmd/eval-locomo-core","-dataset","data/locomo/locomo10.json","-top-k","10","-vector","ollama"]},
//	    {"name":"hybrid-recall", "command":"go", "args":["./cmd/eval-hybrid-recall", "-help"]}
//	  ]
//	}
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"time"
)

type SuiteStep struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Dir     string   `json:"dir"`
}

type Suite struct {
	Steps []SuiteStep `json:"steps"`
}

type StepResult struct {
	Name     string `json:"name"`
	ExitCode int    `json:"exit_code"`
	OK       bool   `json:"ok"`
	Duration string `json:"duration"`
	Output   string `json:"output,omitempty"` // last lines on failure only
}

type SuiteReport struct {
	Suite   string       `json:"suite"`
	Started string       `json:"started_at"`
	Steps   []StepResult `json:"steps"`
	OK      bool         `json:"ok"`
}

func main() {
	suitePath := flag.String("suite", "", "suite JSON file path")
	outPath := flag.String("out", "", "summary JSON report path (default stdout)")
	stopOnFail := flag.Bool("stop-on-fail", false, "stop after first failing step")
	flag.Parse()
	if *suitePath == "" {
		fmt.Fprintln(os.Stderr, "eval-suite: -suite is required")
		os.Exit(2)
	}
	raw, err := os.ReadFile(*suitePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var suite Suite
	if err := json.Unmarshal(raw, &suite); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(suite.Steps) == 0 {
		fmt.Fprintln(os.Stderr, "eval-suite: suite has no steps")
		os.Exit(2)
	}

	report := SuiteReport{Suite: *suitePath, Started: time.Now().UTC().Format(time.RFC3339), OK: true}
	for _, s := range suite.Steps {
		start := time.Now()
		cmd := exec.Command(s.Command, s.Args...)
		if s.Dir != "" {
			cmd.Dir = s.Dir
		}
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				code = -1
			}
		}
		ok := code == 0
		res := StepResult{Name: s.Name, ExitCode: code, OK: ok, Duration: time.Since(start).String()}
		if !ok {
			res.Output = tail(string(out), 2000)
			report.OK = false
		}
		report.Steps = append(report.Steps, res)
		fmt.Printf("%-30s %s (%s)\n", s.Name, map[bool]string{true: "PASS", false: "FAIL"}[ok], res.Duration)
		if !ok && *stopOnFail {
			break
		}
	}
	buf, _ := json.MarshalIndent(report, "", "  ")
	if *outPath != "" {
		if err := os.WriteFile(*outPath, buf, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	} else {
		fmt.Println(string(buf))
	}
	if !report.OK {
		os.Exit(1)
	}
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
