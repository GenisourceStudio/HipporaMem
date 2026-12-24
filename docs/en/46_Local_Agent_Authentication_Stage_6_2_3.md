# Stage 6.2.3: Local Agent Authentication

## Goal and boundary

Introduce an auditable local Agent authentication mechanism for the Core HTTP API. Identity and scope grants must come from a server-side protected credential registry, never from request bodies, query parameters, spoofable Agent ID headers, or an assumption that loopback callers are trusted.

This stage adds an Authorizer implementation and its security contract only. It does not register the Core HTTP API on the production listener or change the legacy service entry point.

## Authentication design

- Use `Authorization: Bearer <opaque-token>`.
- Each Agent receives an independent credential, Subject, readable scopes, and writable scopes.
- The registry stores only the lowercase SHA-256 hex digest of each token, never the raw token.
- Loading requires a regular file, rejects symlinks, and requires group/other permission bits to be unset (normally chmod 0600).
- Strict JSON decoding rejects unknown fields, trailing content, unsupported versions, empty credential sets, duplicate token digests, and invalid Principals.
- Missing, unknown, and malformed Bearer tokens are unauthenticated.
- Scope authorization uses exact equality; there are no wildcards or implicit inheritance.
- Every writable scope must also be readable.

## Registry format

```json
{
  "version": 1,
  "credentials": [
    {
      "token_sha256": "<64-character-lowercase-hex>",
      "subject": "agent:pi",
      "readable_scopes": [
        {"Type": "personal", "ID": ""},
        {"Type": "project", "ID": "project-alpha"}
      ],
      "writable_scopes": [
        {"Type": "project", "ID": "project-alpha"}
      ]
    }
  ]
}
```

Scope JSON fields currently follow Go's exported field names `Type` and `ID`. The registry must be created by a trusted local administrator and readable/writable only by the service account.

## Security limitations

- SHA-256 is used for token lookup; it does not sign or authenticate the registry's origin. File permissions are the registry trust boundary.
- Tokens must be generated with a cryptographically secure random generator. The raw token should be delivered to an Agent only at creation time. A credential issuance/rotation CLI is not included in this stage.
- File permission checks do not replace OS account isolation, disk encryption, or backup protection.
- Do not trust loopback, Host, Origin, X-Forwarded-*, or custom Agent headers as identity.
- Production startup configuration does not yet load this Authorizer. Do not expose the Core HTTP API until credential issuance and configuration integration are complete.

## Test coverage

Covers valid identity and scope mapping, exact scope matching, missing/unknown/malformed tokens, file permissions, symlinks, invalid registry versions, duplicate token digests, and invalid grants.
