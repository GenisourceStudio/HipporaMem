# Hippora — Enterprise Confidential Data & Leakage Scenarios

**Document version:** v0.1 (Draft)  
**Document status:** Security design input, pending review  
**Module:** Enterprise Security  
**Companion docs:** [Enterprise PRD](82_Enterprise_PRD.md) · [Security & Privacy Design](14_Security_And_Privacy.md)

---

## 0. About This Document

This document lists, by department, the **confidential data** in the Enterprise Edition and the **possible leakage scenarios**, to check the permission tiers and security design.

How to read:

- "Confidential data" lists the data types in that department needing special protection.
- "Possible leakage scenarios" describe concrete leakage paths along the Hippora Enterprise chain (personal memory → promotion → company knowledge base → retrieval).
- Common leakage paths and the matching permission tiers are in §7 and §8.

---

## 1. Human Resources (HR)

### Confidential Data
- Employee compensation, bonus, equity distribution details
- Performance ratings, promotion candidate lists, termination lists
- Labor arbitration / dispute records
- Executive background check materials
- Org restructuring plans (unannounced layoffs / mergers)

### Possible Leakage Scenarios
- An HRBP uses an agent to organize a compensation adjustment plan and quotes concrete numbers → the agent records these numbers in personal memory → later another HR asks "what is this year's salary adjustment budget" and the system promotes this memory into the team knowledge base, retrievable by other HR and even business leads
- A manager asks the agent "how is Zhang's performance" → if the performance data ever entered the system (even just to generate a summary), the conversation history keeps a trace → Zhang later asks the agent about his own performance and, via some prompt injection, hits this history
- During a layoff discussion, an HR feeds meeting notes to the agent to organize to-dos → the result is auto-promoted as an "SOP draft" → the title looks innocuous, but the content includes specific names and departments

---

## 2. Finance

### Confidential Data
- Unpublished quarterly / annual financial results
- Cash flow, profit, cost structure details
- Budget allocation plans (especially the inter-department bargaining details)
- Tax planning schemes
- Financial models of acquisition targets

### Possible Leakage Scenarios
- The CFO uses an agent to analyze cost structure and inputs a full cost table → the agent generates an analysis whose conclusion contains key numbers → the conclusion is promoted to company knowledge (it looks like "general experience": e.g. "our gross margin is X%") → any employee asking "how is our profitability" gets the answer
- A finance person asks the agent "is this expense compliant" → the system retrieves the expense policy (internal) and some special approval case (sensitive) → the agent inadvertently cites that case's amount and approver → the employee learns "so the CEO approved this kind of special case"
- A budget meeting is transcribed and fed to the agent for a summary → the summary says "marketing's budget was cut 30% because the CFO thinks ROI is below target" → after promotion, a marketing employee searching "budget" sees this line, creating internal conflict

---

## 3. Legal

### Confidential Data
- Ongoing litigation strategy and lawyer communications
- Contract negotiation bottom lines and concession room
- Internal compliance investigation reports
- IP filing details (unpublished)
- Regulatory correspondence

### Possible Leakage Scenarios
- Legal uses an agent to review a contract, entering the full contract plus the "negotiation bottom line" → the agent remembers "this clause is acceptable down to X" → a sales colleague later asks the agent "can we accept this clause" → if the promotion logic fails to block it, sales gets legal's bottom line directly
- In a litigation strategy discussion, legal asks the agent "help me find how similar cases were handled" → the agent retrieves the internal historical case library → one case record includes the reason for losing and the settlement amount → this info should not be known to the non-litigation team, but since it sits in the same "legal knowledge base" pool, it mixes in
- A compliance investigation report is fed to the agent for a summary → the "remediation suggestions" section is promoted as SOP → but the suggestions imply "where we violated before" → a new hire training where the agent cites this SOP effectively publicizes the company's violation history

---

## 4. R&D

### Confidential Data
- Technical plans and architecture docs for unpublished products
- Core algorithms and source IP-related details
- Security vulnerability details and unfixed patch info
- Trade-offs and rejected options in technology selection
- Third-party tech cooperation / licensing negotiation details

### Possible Leakage Scenarios
- An architect uses the agent to organize a new system plan and discusses the core idea of a proprietary algorithm → the agent generates a "tech decision summary" → this summary is promoted to the company knowledge base, titled "architecture experience of system X" → other teams and even non-technical employees can see the core idea when searching tech content
- The security team discusses an unfixed 0day internally and feeds details to the agent for analysis → the analysis conclusion is promoted → when any employee asks "what security risks does our system have", the agent may directly state the vulnerability's cause and exploitation → if an employee posts it externally, the consequence is severe
- A code review feeds a snippet with a backdoor/debug backdoor to the agent for analysis → the snippet is recorded in personal memory → later another developer asks "how do you usually implement this kind of feature" and retrieval hits that defective code pattern → the backdoor pattern propagates as "best practice"

---

## 5. Sales / Business

### Confidential Data
- Customer quote systems, discount authority, and bottom lines
- Key account contract details and special clauses
- Sales funnel / pipeline data
- Customer-side decision chains and internal politics
- Undisclosed bid proposals and competitor analysis

### Possible Leakage Scenarios
- A sales director uses the agent to organize a key account's pricing strategy, entering the floor price and discount bottom line → the conversation is recorded in personal memory → a sales rep asks the agent "how much discount can we give customer X" → retrieval hits the director's memory and returns the number → the rep negotiates with it, breaking the overall pricing strategy
- A business person feeds a contract draft to the agent for clause review → the agent remembers the hidden clause design in our favor → later a colleague asks "how are these contracts usually signed", the agent outputs that hidden clause design as "experience" → if the counterparty also has access (e.g. via a partner account), our negotiation strategy is exposed
- A sales review meeting is fed to the agent → it mentions "the real decision maker is the CFO, not the CEO, who just signs" → this is promoted as customer relationship knowledge → another sales rep who never touched this account is told "focus on the CFO" when preparing a proposal → the whole information chain is exposed

---

## 6. Executive / Strategy

### Confidential Data
- M&A targets and negotiation progress
- Board materials and undisclosed resolutions
- Strategic transformation direction (before public disclosure)
- Key personnel appointment plans
- Sensitive communications with investors / regulators

### Possible Leakage Scenarios
- The CEO uses the agent to prepare board material and enters "we are considering acquiring company XX at valuation Y" → this is top secret → but it is now in the agent's personal memory → if the CEO changes agent instance or device, this memory may be wrongly accessed during sync/migration
- The VP of strategy asks the agent "help me outline which new markets we enter next year" → the agent extracts the strategic direction from personal memory → produces a crisp "new market entry plan" → if this plan is auto-promoted (it looks like "strategic planning experience") → the consequence is obvious
- The board secretary uses the agent to organize meeting minutes → the minutes include "director A voted against the CEO's proposal because…" → if this memory is promoted to the management knowledge base due to some permission misconfiguration → other management members searching can see the disagreement among directors → political ammunition

---

## 7. Common Leakage Paths

| Path | Description | Mitigation (see [Enterprise PRD](82_Enterprise_PRD.md) §7) |
|---|---|---|
| Auto-promotion leakage | Confidential content misjudged as "reusable knowledge" and promoted to the shared pool | Tier 3 promotion forbidden (§7.4-4) |
| Conversation history residue | Sensitive conversation stays in history; later hit by someone with a different permission | Dynamic history permission validation (§7.6) |
| Output inference leakage | Multiple non-sensitive items combine into a sensitive conclusion | Partial mitigation: isolated index + answer granularity control (§7.5, §7.7) |
| Prompt injection | Induce the agent to bypass permission | Input detection + output scanning (§7.7) |
| Cross-department retrieval | Dept A's agent retrieves Dept B's sensitive memory | Scope filter + sensitive does not cross departments (§7.4-4, §7.6) |
| Human error | Employee inadvertently feeds sensitive info to the agent | Hardest to prevent; training + audit (§7.10) |

---

## 8. Matching Permission Tiers (recap)

| Tier | Typical content | Promote to company store | Retrieval restriction |
|---|---|---|---|
| **Internal** | Public rules, general processes | Allowed | No special restriction |
| **Sensitive** | Quarterly OKR, internal process, HR policy | Allowed, marked `sensitive: true` | No cross-department retrieval; output labeled "internal"; highest audit level |
| **Confidential** | Compensation data, M&A plan, unpublished finance, litigation strategy | **Promotion forbidden** | Only in the manager's personal agent work memory; scope locked to self |

---

## 9. Per-Department Tier Quick Reference

| Department | Typical confidential | Typical sensitive |
|---|---|---|
| HR | Compensation/equity details, performance ratings, layoff plans | HR policy, org adjustment background |
| Finance | Unpublished results, cash flow/profit model, tax planning, M&A model | Budget allocation principles, expense policy details |
| Legal | Litigation strategy, negotiation bottom line, compliance investigation | Contract template clauses, compliance reminders |
| R&D | Unpublished tech plan, unfixed vuln, core algorithm | Internal architecture docs, tech selection records |
| Sales | Quote bottom line, key account decision chain, competitor intel | Customer industry info, common scripts |
| Executive | M&A progress, board materials, strategic transformation | Management OKR, internal speeches |
