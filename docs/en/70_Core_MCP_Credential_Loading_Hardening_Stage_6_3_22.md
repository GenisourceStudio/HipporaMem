# Core MCP Configuration and Credential Loading Hardening — Stage 6.3.22

## Goal

Harden Credential Registry reads, registry structural integrity, and MCP token injection for the new Core HTTP / MCP runtimes. Secret files must only be read from restricted directories and files, and credential-change behavior must remain predictable.

## Secure Credential Registry Reads

`LoadFileAuthorizer` and credential-management commands now share one strict read path:

- The parent must be a real directory, not a symlink, and must not grant group / other access (normally mode 0700).
- The registry must be a regular file with mode 0600.
- On supported Unix platforms, the final path component is opened with `O_NOFOLLOW` to prevent symlink substitution. Other platforms re-check descriptor and path identity.
- The same validated file descriptor supplies the parsed snapshot, removing the prior gap where Authorizer validation and credential-management commands reopened the path independently.
- Registries are limited to 1 MiB and 4096 credentials; oversized inputs are rejected before JSON decoding.
- Strict JSON field, version, token-digest, and Scope validation remains in place. Duplicate token digests and duplicate subjects are rejected.

Raw tokens are returned to the caller once on successful create / rotation. Only SHA-256 digests are persisted in the registry.

## MCP Token Injection Contract

- New Core MCP reads credentials only from the process environment variable `HIPPORA_AGENT_TOKEN`.
- No command-line Token option is added; an unknown `--token` argument fails during startup.
- Empty, leading/trailing whitespace, or any space / Tab / newline in a Token is rejected before Core SQLite is opened.
- Tokens are never written to config files, startup logs, or MCP stdout. Diagnostics do not include token contents.

## Rotation and Revocation Semantics

FileAuthorizer loads a validated immutable credential snapshot at process startup. After the Registry is updated by create, rotation, or revocation, **restart the corresponding Core HTTP / MCP process** for the new credentials to be reflected in the in-process Authorizer. File watching and in-process hot refresh are not implemented; the new-process rotation / revocation E2E from Stage 6.3.16 remains a regression gate.

## Validation Coverage

- File permissions: reject a registry parent with broad permissions, symlinked directory, broadly accessible registry file, and a registry-file symlink.
- Structural integrity: reject oversized files, unknown JSON fields, unsupported versions, invalid digests, duplicate digests, duplicate subjects, and invalid Scopes.
- Token contract: reject missing, whitespace-only, whitespace-containing Tokens and command-line Token arguments.
- Lifecycle: verify that rotation invalidates the old token and accepts the new token; revocation invalidates the revoked token while preserving other Agents.
- Logging / protocol boundary: Tokens never enter logs; on startup failure MCP stdout remains empty.

## Operational Guidance

Store the Registry in a private user directory (for example, `~/.hippora/agents.json`) with directory mode 0700 and file mode 0600. Pass `HIPPORA_AGENT_TOKEN` explicitly through the Pi MCP server's `env` configuration; do not put the raw Token in plaintext in `mcp.json`, shell history, command-line arguments, or version control. Issue separate Agent Tokens with least-privilege Scopes and rotate them promptly after suspected exposure.

