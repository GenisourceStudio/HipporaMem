# Local Agent Credential Provisioning — Stage 6.2.4

## Status and boundary

This stage adds offline provisioning, rotation, and revocation for the local Agent Bearer-token registry. It does **not** expose the Core HTTP API, change the legacy HTTP listener, or make loopback a trust boundary. The Core API remains unavailable from the production composition root until a later runtime-cutover stage explicitly loads and injects a non-nil Authorizer.

## Security properties

- Tokens contain 256 bits from `crypto/rand`, encoded as unpadded base64url.
- The raw token is printed once to stdout by create/rotate and is never written to the registry or application logs.
- The registry stores only lowercase SHA-256 digests. Digest security depends on the token's high entropy.
- Registry files are JSON version 1, mode `0600`; the containing directory must be a real directory with mode `0700`.
- Symlink registry paths, symlink/non-directory parents, insecure directory permissions, insecure registry permissions, malformed registries, and unsafe replacement targets are rejected.
- Writes use a same-directory temporary file, chmod, fsync, and atomic installation/replacement. Initial creation uses a no-overwrite hard link to avoid clobbering a concurrently-created destination.
- Rotation replaces the digest for one subject while preserving its grants; the old token becomes invalid after the registry update.
- Revocation removes a subject. The final credential cannot be revoked, because an empty registry is not a usable authenticated runtime configuration.
- Read and write grants are exact scopes; writable scopes must also be readable.

## CLI

Build/run the command:

```sh
go run ./cmd/hippora-credentials create \
  --subject pi-workstation \
  --read-scope personal \
  --read-scope project:hipporamem \
  --write-scope project:hipporamem
```

The command prints the newly generated token once. Capture it directly into the Agent's secret configuration; do not paste it into shell arguments, source control, issue comments, or logs. The default registry is `~/.hippora/agents.json`; override it with `--registry /absolute/path/agents.json`.

Add another Agent:

```sh
go run ./cmd/hippora-credentials create --subject second-agent \
  --read-scope personal --registry ~/.hippora/agents.json
```

Rotate a token (old token is invalidated):

```sh
go run ./cmd/hippora-credentials rotate --subject pi-workstation
```

Revoke an Agent:

```sh
go run ./cmd/hippora-credentials revoke --subject second-agent
```

The command deliberately accepts no token value as a command-line argument.

## Runtime integration remains gated

The existing `cmd/hippora` entry point still starts the legacy HTTP server. It does not load this registry and does not register the Core API. `NewCore` continues to fail closed when no Authorizer is supplied. A future cutover must:
1. add an explicit credential-registry runtime setting;
2. load and validate the registry before opening the Core listener;
3. abort startup when the registry is missing or invalid;
4. inject the loaded Authorizer into `NewCore`;
5. keep the legacy listener and API behavior unchanged until an explicit cutover decision.

This stage does not claim runtime listener integration or end-to-end live Agent authentication.

## Validation coverage

The new tests cover provisioning, duplicate-subject rejection, multi-Agent registries, one-time token verification, rotation invalidating the old token, revocation, mode `0600`, insecure parent directories, and symlink rejection. CI remains the acceptance gate; no local test execution is claimed by this document.
