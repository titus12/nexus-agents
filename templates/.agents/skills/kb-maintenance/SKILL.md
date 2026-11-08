---
name: kb-maintenance
description: Audit and maintain an existing OKF-compatible project KnowledgeBase by checking metadata, links, routing, staleness, duplicate hard rules, and evidence for documented workflows. Use for review, tidy, validation, refresh, or existing maintenance proposals. Use kb-system-curator when an investigation should produce new or materially restructured knowledge.
---

# KB Maintenance

Use this skill when the user asks to audit or maintain an existing `KnowledgeBase`, including metadata, links, routes, stale content, duplicate rules, or selected maintenance proposals. Use `kb-system-curator` when the task requires investigating a system or feature and creating, materially updating, moving, or restructuring domain knowledge.

1. Prefer Nexus Agents Knowledge Base reports when available:
   - validation report
   - maintenance report
   - route preview
   - knowledge sync status and committed Git revision
   - pending OpenWiki/Nexus Proposal with evidence and validation
2. Validate the smallest relevant KnowledgeBase scope first: indexes and routing before leaf documents.
3. Check OKF metadata, links, stale or oversized documents, and duplicated hard rules.
4. Default to report/proposal mode. Do not rewrite hard rules without user approval.
5. Keep `AGENTS.md` as a concise entrypoint and `KnowledgeBase` as domain knowledge.
6. If HEAD is unchanged, do not invoke OpenWiki or a model.
7. Treat Feishu as initialization-only auxiliary evidence and code/CodeGraph as current implementation truth.
8. Apply only user-approved maintenance Proposal files under `KnowledgeBase/project/**` after rechecking the target HEAD.
