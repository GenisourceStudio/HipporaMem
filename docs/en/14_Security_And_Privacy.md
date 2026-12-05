# Hippora — Security and Privacy Design

**Document version:** v1.0  
**Document status:** Security design baseline draft  
**Applicable scope:** Desktop / SaaS

---

## 1. Document Goals

Hippora processes users' long-term memory, knowledge, project facts, and interaction sources, which may contain highly sensitive information.

Security and privacy therefore cannot be treated as a mere add-on feature to the API; they must become a foundational constraint of the entire Cognitive Engine.

This document defines:

- Data security principles.
- Authentication and authorization.
- Scope isolation.
- Local data protection.
- SaaS tenant isolation.
- Model invocation security.
- Provenance and privacy protection.
- Deletion and forgetting.
- Auditing and security testing.

## 2. Security Design Principles

### 2.1 Privacy by Default

By default, do not replicate unnecessary raw conversations.

### 2.2 Least Privilege

Each Agent, user, and service account receives only the minimum permissions required to complete its task.

### 2.3 Explicit Scope

All memory access must be confined to a Scope.

### 2.4 Secure Deletion

Deletion requests must affect authoritative data, indexes, caches, and background jobs.

### 2.5 Data Minimization

Keep only the data necessary to implement the memory functionality.

### 2.6 Provider Independence

Do not assume that all model providers have identical data handling and privacy policies.

## 3. Security Threat Model

The following must be considered:

| Threat | Risk |
|---|---|
| Unauthorized Access | Unauthorized access to memory |
| Scope Leakage | Data leakage between different Agents or projects |
| Tenant Leakage | Data leakage between SaaS tenants |
| API Key Exposure | Leakage of model keys |
| Prompt Injection | Malicious input affecting memory formation or retrieval |
| Memory Poisoning | Incorrect or malicious information contaminating long-term memory |
| Data Exfiltration | Memory data being illegally exported |
| Index Resurrection | Deleted data being recovered from the index |
| Cache Leakage | Cache returning other users' data |
| Background Job Leakage | Background jobs accessing the wrong Scope |
| Provider Exposure | Sensitive content being sent to external model services |
| Supply Chain Risk | Security issues in dependency packages or the build process |

## 4. Data Classification

It is recommended to classify data as follows:

| Classification | Example | Handling principle |
|---|---|---|
| Public | Public configuration | General protection |
| Internal | System runtime information | Restricted access |
| Private | User memory, project knowledge | Strict isolation |
| Sensitive | Keys, credentials, sensitive personal content | Minimized retention, strict protection |

Memory content must not automatically become ordinary data simply because it has passed through LLM extraction.

## 5. Authentication

### Desktop

- The local API requires an access token or an equivalent authentication mechanism.
- MCP clients use separate credentials.
- Users can revoke Agent access permissions.
- The local service listens only on the loopback address by default.

### SaaS

Supported directions:

- API Key.
- OAuth 2.0.
- OIDC.
- User authentication.
- Service Account.

API Keys should:

- Be generated using a secure random number generator.
- Store only a secure hash or an equivalent secure representation.
- Support rotation.
- Support revocation.
- Support permission scopes.
- Avoid being written to logs.

## 6. Authorization Model

It is recommended to combine RBAC with Scope constraints.

### Example roles

- Owner
- Admin
- Developer
- Agent
- Viewer

### Permission actions

- memory.read
- memory.create
- memory.update
- memory.delete
- memory.export
- agent.manage
- project.manage
- tenant.manage

Roles are simply a way of managing sets of permissions.

Final authorization should be based on:

Identity + Role + Resource Scope + Operation type.

## 7. Scope Isolation

Scope dimensions:

- Owner
- Tenant
- Workspace
- Project
- Agent

Requirements:

1. Bind a trusted Scope on write.
2. Verify the Scope on query.
3. All retrieval routes apply the same isolation rules.
4. Cache keys include the full Scope.
5. Background jobs carry the Scope.
6. Index rebuilds do not bypass the Scope.
7. Export operations perform permission verification.

Scope filtering must not be implemented only as a final-result filter.

## 8. Local Data Protection

Desktop should consider:

- Database file access permissions.
- Configuration file permissions.
- Secure storage of API keys.
- Access authentication for the local service.
- Backup file protection.
- Log redaction.
- User data directory isolation.

It is recommended to place keys in the operating system's secure storage.

Whether the database is encrypted, and which encryption scheme is adopted, must be determined after validation against platform support, performance, and backup compatibility.

It must not be claimed that SQLite database files have native encryption capability.

## 9. SaaS Data Protection

Recommendations:

- TLS transport encryption.
- Server-side storage encryption.
- Key management system.
- Database access permission restrictions.
- Backup encryption.
- Tenant isolation.
- Operation auditing.
- Data export control.
- Data retention policy.

If customer-managed keys or customer-held keys are supported in the future, the key lifecycle and recovery mechanism should be designed separately.

## 10. LLM Provider Security

Hippora's memory formation, conflict analysis, and consolidation may require sending content to external model services.

The following must be made explicit:

- Which content will be sent.
- To which Provider it will be sent.
- Which model is used.
- Whether the user permits the sending.
- Whether redaction is required.
- The Provider's data retention policy.
- How request failures are handled.

### Model Call Policy

It is recommended to establish a policy for model calls:

- Allowed Provider.
- Allowed Model.
- Data Classification.
- Sensitive Content Policy.
- Retention Policy.
- Logging Policy.

### Sensitive data handling

Consider:

- Rule-based detection.
- PII recognition.
- Redaction.
- Sending minimal context.
- Local models.
- Prohibiting external calls.

One must not rely solely on the LLM's own judgment to decide whether sensitive information may be sent.

## 11. Prompt Injection and Memory Poisoning

A long-term memory system must prevent malicious input from being solidified into trusted facts.

For example:

- Conversation content instructing the system to ignore existing rules.
- External web pages forging user preferences.
- Agent output asserting unverified facts.
- Malicious content requesting deletion or overwriting of existing memory.

Recommendations:

1. Distinguish explicit user statements, Agent inferences, and external sources.
2. Store source credibility.
3. Updates to important facts require higher verification.
4. External content must not automatically gain user-level credibility.
5. High-risk operations must not be triggered directly by memory content.
6. Instructions within memory must not automatically become system instructions.
7. Conflicts and anomalous changes enter a review process.

Memory content is data, not system authority or executable instructions.

## 12. Source Provenance

Each memory should retain, as far as possible:

- Source Type
- Source Reference
- Source Timestamp
- Evidence Pointer
- Extraction Method
- Model Version
- Confidence

It is not necessary to replicate the entire original conversation in order to trace provenance.

If the source file has been deleted or is inaccessible, the source must be explicitly marked as unavailable.

## 13. Deletion and Forgetting

Users should be able to delete:

- A single memory.
- All memories of a given Agent.
- All memories of a given Project.
- All memories of a given Workspace.
- The entire data of a Tenant.

The deletion process must:

1. Verify permissions.
2. Record the deletion request.
3. Immediately block reads.
4. Invalidate caches.
5. Prevent background jobs from regenerating data.
6. Clean up full-text and vector indexes.
7. Clean up data in backups according to policy.
8. Retain necessary audit information that does not contain the deleted content.

For data in backups, the backup retention period and expiry cleanup policy should be clearly defined.

## 14. Logging and Auditing

Logs should not contain, by default:

- Complete raw conversations.
- Complete memory bodies.
- API keys.
- Authorization headers.
- Sensitive personal information.

It is recommended to record:

- Request ID.
- Actor ID.
- Operation type.
- Resource ID.
- Scope.
- Operation result.
- Time.
- Necessary change summaries.

Audit logs themselves also require permission control and a retention policy.

## 15. Security Testing

The first version should at least cover:

### Authentication

- Invalid token.
- Revoked token.
- Expired token.
- Incorrect permissions.

### Scope Isolation

- Cross-Agent access.
- Cross-Project access.
- Cross-Tenant access.
- Cross-Workspace access.

### Retrieval Security

- Vector retrieval privilege escalation.
- Full-text retrieval privilege escalation.
- Cache privilege escalation.
- Multi-route fusion privilege escalation.

### Deletion Security

- Retrieval after deletion.
- Cache after deletion.
- Index rebuild after deletion.
- Background job retry after deletion.
- Consolidation after deletion.

### Secret Security

- Configuration file leakage.
- Log leakage.
- Crash report leakage.
- Backup leakage.

## 16. Security Incident Response

SaaS needs a basic response process:

1. Identify the incident.
2. Assess the scope of impact.
3. Isolate affected resources.
4. Revoke or rotate credentials.
5. Fix the vulnerability.
6. Restore service.
7. Record the incident.
8. Notify affected parties as required by applicable requirements.

## 17. Security Acceptance Criteria

- All memory access performs authorization.
- All retrieval routes perform Scope isolation.
- API keys do not appear in logs.
- Deleted data cannot be recovered through retrieval.
- Background jobs cannot bypass deletion markers.
- Model calls follow the Provider Policy.
- Sending sensitive data has explicit control.
- Security tests have automated test cases.

## 18. Architectural Conclusion

Hippora's security boundary must cover the entire process of memory formation, storage, retrieval, consolidation, and forgetting.

The most important principle is:

**Memory may be used by Agents, but it must not thereby gain authority beyond that of the caller; memory may be processed by models, but it must not thereby lose the user's control over the data.**
