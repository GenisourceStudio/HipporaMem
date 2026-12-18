# RUN-003: Legacy Runtime Retirement Gate (2026-12-17)

## Conclusion

**Gates are ready after 2026-12-18 user authorization (BC approval + migration map/guide); the actual removal of legacy entry points is still pending explicit execution.** Legacy entry points `cmd/hippora` (HTTP v1) and `cmd/hippora-mcp` (legacy MCP) are retained.

## Satisfied prerequisite

- **Core capability coverage (RUN-001/002)**: `cmd/core-runtime-audit` reports `gaps: []`. All 6 HTTP v1 routes and 6 legacy MCP tools have Core counterparts (including the `IngestEvent` seam).

## Gate state (updated 2026-12-18)

1. **Client migration**: v1 payload shapes differ from v2 (notably event ingestion); callers must migrate to `/api/v2/*` and `hippora_core_*` tools.
2. **Independent Breaking Change approval**: retiring/removing legacy entry points is a breaking change and needs explicit approval.
3. **Legacy entry points still present**: until 1 and 2 are complete, `cmd/hippora` / `cmd/hippora-mcp` must not be deleted or auto-redirected.

## Verification

`go test ./internal/cutover` asserts:

- `Current().CapabilityParity == true`
- `Current().Ready() == false`
- `Missing()` explicitly includes client migration and Breaking Change approval

## Closing RUN-003

Only when `RetirementGate{CapabilityParity:true, ClientMigration:true, BreakingChangeApproved:true}.Ready() == true` and the legacy entry points are removed per the approved plan. This state cannot be inferred from code; it requires explicit operator confirmation.

## 2026-12-18 update: user authorization

The user authorized handling RUN-003:
- Breaking Changes BC-001 (HTTP v1 -> v2) / BC-002 (MCP legacy -> hippora_core_*): `internal/cutover.BreakingChanges`
- client migration map + body translators: `internal/cutover/migration.go`
- guide: `docs/en/RUN-003_Client_Migration_Guide.md`
- `cutover.Current()` now returns `{CapabilityParity:true, ClientMigration:true, BreakingChangeApproved:true}`; `Missing()` only reports "legacy entry point(s) still present"

Legacy entry points `cmd/hippora` / `cmd/hippora-mcp` remain — removal is left to an explicit action (not done this round).
