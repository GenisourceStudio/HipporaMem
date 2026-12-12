package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/httpapi"
)

func coreMCPProcessFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	registryDir := filepath.Join(dir, "private")
	if err := os.Mkdir(registryDir, 0700); err != nil {
		t.Fatal(err)
	}
	registry := filepath.Join(registryDir, "agents.json")
	scope := domain.Scope{Type: domain.ScopePersonal}
	token, err := httpapi.ProvisionCredential(registry, "process-lifecycle-agent", []domain.Scope{scope}, []domain.Scope{scope})
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "config.yaml")
	config := "core_server:\n  enabled: true\n  addr: \"127.0.0.1:8788\"\n  db_path: \"./core.db\"\n  credential_registry: \"./private/agents.json\"\n"
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	return configPath, token
}

func TestRunCoreMCPRejectsLegacyDatabaseReuseBeforeOpeningRuntime(t *testing.T) {
	configPath, token := coreMCPProcessFixture(t)
	dir := filepath.Dir(configPath)
	config := `storage:
  db_path: "./core.db"
core_server:
  enabled: true
  addr: "127.0.0.1:8788"
  db_path: "./core.db"
  credential_registry: "./private/agents.json"
`
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HIPPORA_AGENT_TOKEN", token)
	var stdout, stderr bytes.Buffer

	err := run([]string{"--config", configPath}, strings.NewReader(""), &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "same SQLite file") {
		t.Fatalf("run error = %v, want database isolation error", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("storage validation must not write to protocol stdout: %q", stdout.String())
	}
	if _, statErr := os.Stat(filepath.Join(dir, "core.db")); !os.IsNotExist(statErr) {
		t.Fatalf("Core database must not be opened before isolation validation, stat error = %v", statErr)
	}
}

func TestRunCoreMCPExitsCleanlyOnStdioEOFAndClosesRuntime(t *testing.T) {
	configPath, token := coreMCPProcessFixture(t)
	t.Setenv("HIPPORA_AGENT_TOKEN", token)
	var stdout, stderr bytes.Buffer

	err := run([]string{"--config", configPath}, strings.NewReader(""), &stdout, &stderr)
	if err != nil {
		t.Fatalf("run on clean EOF: %v", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("EOF should not produce protocol output, got %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "Core MCP ready on stdio") {
		t.Fatalf("startup log missing from stderr: %q", stderr.String())
	}
	dbPath := filepath.Join(filepath.Dir(configPath), "core.db")
	reopened, err := os.OpenFile(dbPath, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("database should remain available after shutdown: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRunCoreMCPReturnsTransportFailureAndStillClosesRuntime(t *testing.T) {
	configPath, token := coreMCPProcessFixture(t)
	t.Setenv("HIPPORA_AGENT_TOKEN", token)
	var stdout, stderr bytes.Buffer

	err := run([]string{"--config", configPath}, strings.NewReader("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\"}"), &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "unexpected EOF") {
		t.Fatalf("run error=%v, want truncated stdio transport error", err)
	}
	dbPath := filepath.Join(filepath.Dir(configPath), "core.db")
	reopened, openErr := os.OpenFile(dbPath, os.O_RDWR, 0)
	if openErr != nil {
		t.Fatalf("database unavailable after transport failure: %v", openErr)
	}
	if closeErr := reopened.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
}

func TestRunCoreMCPRejectsMissingTokenBeforeOpeningRuntime(t *testing.T) {
	configPath, _ := coreMCPProcessFixture(t)
	t.Setenv("HIPPORA_AGENT_TOKEN", "")
	var stdout, stderr bytes.Buffer

	err := run([]string{"--config", configPath}, strings.NewReader(""), &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "HIPPORA_AGENT_TOKEN is required") {
		t.Fatalf("run error=%v, want missing token error", err)
	}
	if strings.Contains(stderr.String(), "Core MCP ready on stdio") {
		t.Fatalf("server reported ready without credentials: %q", stderr.String())
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(configPath), "core.db")); !os.IsNotExist(statErr) {
		t.Fatalf("runtime database should not be opened before token validation, stat error=%v", statErr)
	}
}

// This test is re-executed as a child test process by the subprocess contract
// tests below. Calling main exercises the real os.Stdin/stdout/stderr boundary
// and actual exit behavior without starting an external executable build.
func TestCoreMCPSubprocessEntrypoint(t *testing.T) {
	if os.Getenv("HIPPORA_CORE_MCP_SUBPROCESS") != "1" {
		return
	}
	configPath := os.Getenv("HIPPORA_CORE_MCP_TEST_CONFIG")
	os.Args = []string{"hippora-core-mcp", "--config", configPath}
	main()
	// Bypass the testing package's PASS summary: it would otherwise be written
	// to stdout after main returns and violate the MCP stdio-only contract.
	os.Exit(0)
}

func runCoreMCPChild(t *testing.T, configPath, token, input string) ([]byte, []byte, error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCoreMCPSubprocessEntrypoint$")
	cmd.Env = append(os.Environ(),
		"HIPPORA_CORE_MCP_SUBPROCESS=1",
		"HIPPORA_CORE_MCP_TEST_CONFIG="+configPath,
		"HIPPORA_AGENT_TOKEN="+token,
	)
	cmd.Stdin = strings.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

func TestCoreMCPSubprocessKeepsProtocolOnStdoutAndLogsOnStderr(t *testing.T) {
	configPath, token := coreMCPProcessFixture(t)
	input := strings.Join([]string{
		"{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{\"protocolVersion\":\"2024-11-05\",\"capabilities\":{},\"clientInfo\":{\"name\":\"subprocess-test\",\"version\":\"1\"}}}",
		"{\"jsonrpc\":\"2.0\",\"method\":\"notifications/initialized\"}",
		"{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"ping\"}",
		"",
	}, "\n")
	stdout, stderr, err := runCoreMCPChild(t, configPath, token, input)
	if err != nil {
		t.Fatalf("child process failed: %v; stderr=%s", err, stderr)
	}
	if strings.Contains(string(stdout), "Core MCP ready") || strings.Contains(string(stdout), "level=") {
		t.Fatalf("stdout contains non-protocol log output: %q", stdout)
	}
	if !strings.Contains(string(stderr), "Core MCP ready on stdio") {
		t.Fatalf("startup log missing from stderr: %q", stderr)
	}
	lines := strings.Split(strings.TrimSpace(string(stdout)), "\n")
	if len(lines) != 2 {
		t.Fatalf("protocol response count=%d, want 2; stdout=%q", len(lines), stdout)
	}
	for i, wantID := range []float64{1, 2} {
		var response struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      float64         `json:"id"`
			Result  json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal([]byte(lines[i]), &response); err != nil {
			t.Fatalf("decode response %d: %v", i, err)
		}
		if response.JSONRPC != "2.0" || response.ID != wantID || len(response.Result) == 0 {
			t.Fatalf("response %d=%s, want JSON-RPC result with id %v", i, lines[i], wantID)
		}
	}
}

func TestCoreMCPSubprocessExitsNonZeroWhenTokenMissing(t *testing.T) {
	configPath, _ := coreMCPProcessFixture(t)
	stdout, stderr, err := runCoreMCPChild(t, configPath, "", "")
	if err == nil {
		t.Fatalf("child process succeeded without credentials; stdout=%q stderr=%q", stdout, stderr)
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 1 {
		t.Fatalf("child error=%v, want exit code 1", err)
	}
	if !strings.Contains(string(stderr), "HIPPORA_AGENT_TOKEN is required") {
		t.Fatalf("missing-token error not reported on stderr: %q", stderr)
	}
	if len(stdout) != 0 {
		t.Fatalf("startup failure must not write protocol output to stdout: %q", stdout)
	}
}


func TestCoreMCPSubprocessDoesNotExposeAgentTokenOnAuthenticationFailure(t *testing.T) {
	configPath, _ := coreMCPProcessFixture(t)
	secret := "hippora-ci-secret-token-must-never-appear"
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"credential-redaction-test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"hippora_core_recall","arguments":{"query":"private"}}}`,
		"",
	}, "\n")

	stdout, stderr, err := runCoreMCPChild(t, configPath, secret, input)
	if err != nil {
		t.Fatalf("child process should handle authentication failure as an MCP tool error: %v; stderr=%s", err, stderr)
	}
	for stream, output := range map[string][]byte{"stdout": stdout, "stderr": stderr} {
		if strings.Contains(string(output), secret) {
			t.Fatalf("Agent token leaked to %s: %q", stream, output)
		}
	}
	if !strings.Contains(string(stdout), "authentication failed") {
		t.Fatalf("expected sanitized authentication failure in protocol response, got %q", stdout)
	}
	if !strings.Contains(string(stderr), "Core MCP ready on stdio") {
		t.Fatalf("startup log missing from stderr: %q", stderr)
	}
}

func TestRunCoreMCPRejectsUnreadableCredentialRegistryBeforeOpeningRuntime(t *testing.T) {
	configPath, token := coreMCPProcessFixture(t)
	t.Setenv("HIPPORA_AGENT_TOKEN", token)
	config := "core_server:\n  enabled: true\n  addr: \"127.0.0.1:8788\"\n  db_path: \"./core.db\"\n  credential_registry: \"./private/missing-agents.json\"\n"
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer

	err := run([]string{"--config", configPath}, strings.NewReader(""), &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "credential registry") {
		t.Fatalf("run error=%v, want credential registry startup error", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("startup failure must not write to protocol stdout: %q", stdout.String())
	}
	if strings.Contains(stderr.String(), token) {
		t.Fatalf("startup diagnostics leaked Agent token: %q", stderr.String())
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(configPath), "core.db")); !os.IsNotExist(statErr) {
		t.Fatalf("Core runtime must not open before credential registry validation, stat error=%v", statErr)
	}
}

func TestCoreMCPSubprocessLoadsRotatedAndRevokedCredentialsOnRestart(t *testing.T) {
	configPath, originalToken := coreMCPProcessFixture(t)
	registryPath := filepath.Join(filepath.Dir(configPath), "private", "agents.json")
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"credential-lifecycle-test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"hippora_core_recall","arguments":{"query":"credential lifecycle"}}}`,
		"",
	}, "\n")

	assertRecall := func(label, token string, wantError bool) {
		t.Helper()
		stdout, stderr, err := runCoreMCPChild(t, configPath, token, input)
		if err != nil {
			t.Fatalf("%s child process failed: %v; stderr=%s", label, err, stderr)
		}
		if strings.Contains(string(stdout), token) || strings.Contains(string(stderr), token) {
			t.Fatalf("%s token leaked to process output", label)
		}
		lines := strings.Split(strings.TrimSpace(string(stdout)), "\n")
		if len(lines) != 2 {
			t.Fatalf("%s responses=%d, want initialize + tool call; stdout=%s", label, len(lines), stdout)
		}
		var response struct {
			Result struct {
				IsError bool `json:"isError"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(lines[1]), &response); err != nil {
			t.Fatalf("%s decode tool response: %v; response=%s", label, err, lines[1])
		}
		if response.Result.IsError != wantError {
			t.Fatalf("%s isError=%v, want %v; response=%s", label, response.Result.IsError, wantError, lines[1])
		}
		if wantError && !strings.Contains(lines[1], "authentication failed") {
			t.Fatalf("%s did not return sanitized authentication failure: %s", label, lines[1])
		}
	}

	assertRecall("original credential", originalToken, false)

	personal := domain.Scope{Type: domain.ScopePersonal}
	keepAliveToken, err := httpapi.ProvisionCredential(registryPath, "keep-alive-agent", []domain.Scope{personal}, nil)
	if err != nil {
		t.Fatalf("provision keep-alive credential: %v", err)
	}

	rotatedToken, err := httpapi.RotateCredential(registryPath, "process-lifecycle-agent")
	if err != nil {
		t.Fatalf("rotate Agent credential: %v", err)
	}
	assertRecall("rotated-away credential", originalToken, true)
	assertRecall("rotated credential", rotatedToken, false)

	if err := httpapi.RevokeCredential(registryPath, "process-lifecycle-agent"); err != nil {
		t.Fatalf("revoke Agent credential: %v", err)
	}
	assertRecall("revoked credential", rotatedToken, true)
	assertRecall("unrevoked credential", keepAliveToken, false)
}


// This test runs only inside the signal-driven subprocess test. It exercises
// main's real os.Stdin/os.Stdout/os.Stderr and signal.NotifyContext boundary.
func TestCoreMCPSubprocessSignalEntrypoint(t *testing.T) {
	if os.Getenv("HIPPORA_CORE_MCP_SIGNAL_SUBPROCESS") != "1" {
		return
	}
	configPath := os.Getenv("HIPPORA_CORE_MCP_TEST_CONFIG")
	os.Args = []string{"hippora-core-mcp", "--config", configPath}
	main()
	os.Exit(0)
}

func TestCoreMCPSubprocessExitsCleanlyOnSIGTERMWhileStdinIsBlocked(t *testing.T) {
	configPath, token := coreMCPProcessFixture(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestCoreMCPSubprocessSignalEntrypoint$")
	cmd.Env = append(os.Environ(),
		"HIPPORA_CORE_MCP_SIGNAL_SUBPROCESS=1",
		"HIPPORA_CORE_MCP_TEST_CONFIG="+configPath,
		"HIPPORA_AGENT_TOKEN="+token,
	)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	ready := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			if strings.Contains(scanner.Text(), "Core MCP ready on stdio") {
				ready <- nil
				return
			}
		}
		if err := scanner.Err(); err != nil {
			ready <- err
			return
		}
		ready <- io.EOF
	}()

	select {
	case err := <-ready:
		if err != nil {
			t.Fatalf("Core MCP did not become ready: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for Core MCP startup")
	}

	// Keep the parent pipe open: only SIGTERM and the server's cancellation
	// path can unblock the child's outstanding stdin read.
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("send SIGTERM: %v", err)
	}
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	select {
	case err := <-wait:
		if err != nil {
			t.Fatalf("Core MCP did not exit cleanly after SIGTERM: %v", err)
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		<-wait
		t.Fatal("Core MCP did not stop after SIGTERM")
	}

	// exec.Cmd drains a non-file stdout writer and Wait joins that copy
	// goroutine, so inspecting the buffer after Wait avoids racing StdoutPipe
	// closure with a concurrent Read.
	protocolOutput := stdout.Bytes()
	if len(protocolOutput) != 0 {
		t.Fatalf("signal shutdown with no in-flight request must not emit protocol output: %q", protocolOutput)
	}

	dbPath := filepath.Join(filepath.Dir(configPath), "core.db")
	db, err := os.OpenFile(dbPath, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("Core database unavailable after signal shutdown: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}


func TestRunCoreMCPRejectsWhitespaceTokenBeforeOpeningRuntime(t *testing.T) {
	configPath, _ := coreMCPProcessFixture(t)
	for _, token := range []string{" ", "\t", "token with space", "token\n"} {
		t.Run(strings.ReplaceAll(strings.TrimSpace(token), " ", "_"), func(t *testing.T) {
			t.Setenv("HIPPORA_AGENT_TOKEN", token)
			var stdout, stderr bytes.Buffer
			err := run([]string{"--config", configPath}, strings.NewReader(""), &stdout, &stderr)
			if err == nil || !strings.Contains(err.Error(), "without whitespace") {
				t.Fatalf("run error = %v, want invalid token format", err)
			}
			if stdout.Len() != 0 {
				t.Fatalf("invalid token must not write to protocol stdout: %q", stdout.String())
			}
			if _, statErr := os.Stat(filepath.Join(filepath.Dir(configPath), "core.db")); !os.IsNotExist(statErr) {
				t.Fatalf("Core database should not be opened for invalid token, stat error = %v", statErr)
			}
		})
	}
}

func TestRunCoreMCPDoesNotAcceptAgentTokenCommandLineFlag(t *testing.T) {
	configPath, _ := coreMCPProcessFixture(t)
	t.Setenv("HIPPORA_AGENT_TOKEN", "valid-token-is-still-required")
	var stdout, stderr bytes.Buffer
	err := run([]string{"--config", configPath, "--token", "must-not-be-accepted"}, strings.NewReader(""), &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "parse arguments") {
		t.Fatalf("run error = %v, want unknown token flag rejection", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("invalid command line must not write protocol output: %q", stdout.String())
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(configPath), "core.db")); !os.IsNotExist(statErr) {
		t.Fatalf("Core database should not be opened after invalid arguments, stat error = %v", statErr)
	}
}

func TestRunCoreMCPRevokesRotatedTokenWithoutRestart(t *testing.T) {
	configPath, token := coreMCPProcessFixture(t)
	registryPath := filepath.Join(filepath.Dir(configPath), "private", "agents.json")
	t.Setenv("HIPPORA_AGENT_TOKEN", token)

	inputReader, inputWriter := io.Pipe()
	outputReader, outputWriter := io.Pipe()
	defer inputWriter.Close()
	var stderr bytes.Buffer
	done := make(chan error, 1)
	go func() {
		err := runContext(context.Background(), []string{"--config", configPath}, inputReader, outputWriter, &stderr)
		_ = outputWriter.Close()
		done <- err
	}()

	responses := make(chan string, 8)
	readErrors := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(outputReader)
		for scanner.Scan() {
			responses <- scanner.Text()
		}
		readErrors <- scanner.Err()
		close(responses)
	}()

	initial := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"refresh-test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"hippora_core_recall","arguments":{"query":"refresh before rotation"}}}`,
		"",
	}, "\n")
	if _, err := io.WriteString(inputWriter, initial); err != nil {
		t.Fatalf("write initial MCP requests: %v", err)
	}

	var firstToolResponse struct {
		Result struct {
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	for i := 0; i < 2; i++ {
		select {
		case line, ok := <-responses:
			if !ok {
				t.Fatalf("MCP process closed stdout before initial response %d", i+1)
			}
			if i == 1 {
				if err := json.Unmarshal([]byte(line), &firstToolResponse); err != nil {
					t.Fatalf("decode initial tool response: %v; response=%s", err, line)
				}
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for initial MCP response %d", i+1)
		}
	}
	if firstToolResponse.Result.IsError {
		t.Fatal("initial credential was rejected before rotation")
	}

	rotatedToken, err := httpapi.RotateCredential(registryPath, "process-lifecycle-agent")
	if err != nil {
		t.Fatalf("rotate Agent token: %v", err)
	}
	if rotatedToken == token {
		t.Fatal("rotation returned the original token")
	}

	// The MCP process retains the old startup token. Wait longer than the
	// configured one-second refresh interval, then verify the same process
	// rejects the old token without being restarted.
	time.Sleep(1200 * time.Millisecond)
	secondCall := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"hippora_core_recall","arguments":{"query":"refresh after rotation"}}}` + "\n"
	if _, err := io.WriteString(inputWriter, secondCall); err != nil {
		t.Fatalf("write post-rotation MCP request: %v", err)
	}
	_ = inputWriter.Close()

	var secondToolResponse struct {
		ID int `json:"id"`
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	select {
	case line, ok := <-responses:
		if !ok {
			t.Fatal("MCP process closed stdout before post-rotation response")
		}
		if err := json.Unmarshal([]byte(line), &secondToolResponse); err != nil {
			t.Fatalf("decode post-rotation response: %v; response=%s", err, line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for post-rotation MCP response")
	}
	if secondToolResponse.ID != 3 || !secondToolResponse.Result.IsError {
		t.Fatalf("post-rotation response=%+v, want tool error for revoked startup token", secondToolResponse)
	}
	if len(secondToolResponse.Result.Content) == 0 || !strings.Contains(secondToolResponse.Result.Content[0].Text, "authentication failed") {
		t.Fatalf("post-rotation response did not contain sanitized authentication error: %+v", secondToolResponse)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("MCP process returned error after EOF: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("MCP process did not stop after stdin EOF")
	}
	if readErr := <-readErrors; readErr != nil {
		t.Fatalf("read MCP stdout: %v", readErr)
	}
}
