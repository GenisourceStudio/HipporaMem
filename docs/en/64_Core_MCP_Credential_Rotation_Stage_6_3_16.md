# Core MCP Credential Rotation and Revocation Acceptance — Stage 6.3.16

## Goal

Verify that the standalone Core MCP process enforces credential rotation and revocation after the credential registry is updated and the process is restarted.

## Acceptance Rules

- The original credential can call MCP tools before rotation.
- Rotation replaces the token digest for the selected subject while preserving its Scope grants.
- After a new Core MCP process loads the updated registry, the old token is rejected and the rotated token is accepted.
- After a subject is revoked, a new process rejects that subject's token.
- Revoking one subject does not affect credentials belonging to other subjects.
- Authentication failures remain sanitized and never expose the supplied token.

## Automated Coverage

A subprocess test starts the real Core MCP command entrypoint with a temporary SQLite database and private Credential Registry. stdio MCP tool calls verify the original, rotated, revoked, and unaffected credentials.

## Runtime Boundary

The File Authorizer loads a credential-registry snapshot when the Core MCP process starts. Rotation and revocation therefore take effect for newly started processes; restart Core MCP after changing the registry. This stage does not claim live registry watching or in-process credential refresh.
