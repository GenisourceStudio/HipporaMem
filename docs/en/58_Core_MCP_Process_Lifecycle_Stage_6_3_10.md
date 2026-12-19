# Core MCP Process Lifecycle Contract — Stage 6.3.10

## Process Entry Point

- Consolidate entry-point behavior in a testable `run(args, stdin, stdout, stderr)`; only `main` is responsible for exiting with a non-zero status.
- Argument parsing, configuration validation, credential loading, and runtime startup happen in order. The Core database must not be opened when the Agent token is missing.
- MCP protocol output goes to stdout; startup logs go to stderr.

## Clean and Error Shutdown

- A normal EOF at a message boundary makes Serve return successfully, after which the entry point closes the Core runtime.
- A truncated stdio message is a transport error. The entry point returns the error and still releases the Core runtime.
- Errors from runtime.Close must not be silently discarded; when Serve already failed, both errors are retained.

## Automated Verification

Command-entry tests use temporary configuration, a temporary SQLite database, and a temporary credential registry. They cover clean EOF, cleanup after truncated input, and startup rejection when the token is missing. These tests verify the process runner contract; they do not claim interoperability testing with an external Agent or MCP Inspector.
