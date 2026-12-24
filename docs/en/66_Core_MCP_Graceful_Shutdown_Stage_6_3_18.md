# Core MCP Graceful stdio Shutdown and Cancellation — Stage 6.3.18

## Acceptance Goal

When the standalone Core MCP process receives an operating-system termination signal, stop stdio serving, unblock a pending input read, and close the Runtime. Signal-driven shutdown must not be misreported as an ordinary transport failure.

## Signal and Context Lifecycle

- The process entrypoint uses `signal.NotifyContext` for `os.Interrupt` and `SIGTERM`.
- The same Context is passed through Core Runtime opening and MCP Serve. Cancellation prevents subsequent request reads and continues to propagate to an in-flight Core API call.
- When the stdio input implements `io.Closer`, Serve starts a dedicated read-result wait for the pending stdin read and selects between that result and Context cancellation. Cancellation can therefore return from Serve without relying on the underlying `Read` being interruptible. When the input implements `io.Closer`, Serve also attempts to close it so the read goroutine can stop where supported.
- Context cancellation takes precedence and terminates the Serve wait. Independent stdout write failures, protocol errors, and other transport failures remain errors.
- The existing deferred Runtime close still runs after Serve exits. Signals do not bypass cleanup and diagnostics are never written to MCP stdout.

## Cancellation Boundaries

- Core MCP currently processes requests sequentially; it does not execute multiple tool calls concurrently in background workers. An in-flight call receives the same Context.
- For a Reader whose blocked `Read` cannot be interrupted by Close, the reader goroutine may remain blocked until the underlying Read returns. The Core MCP process exits after Serve returns and Runtime cleanup completes, so process termination reclaims that goroutine. Embedding callers should provide a closable input Reader.
- This stage verifies process-level Interrupt/SIGTERM shutdown. It does not claim concurrent request cancellation through MCP `notifications/cancelled`, process supervision, or automatic restart.

## Automated Acceptance

1. Use a blocking, closable stdin and verify cancellation closes the input and ends Serve within a bounded interval.
2. Start a real test subprocess, leave its stdin pipe open, and send SIGTERM; verify that it exits successfully instead of being terminated directly by the signal.
3. Verify that shutdown with no in-flight request writes no extra protocol output to stdout and that the Core database can be reopened after process exit.
4. Retain the existing EOF, truncated-input, output-write-failure, and deferred Runtime-cleanup tests.

This test does not claim to cover every operating-system signal model; the SIGTERM subprocess acceptance runs on the Unix CI runner.
