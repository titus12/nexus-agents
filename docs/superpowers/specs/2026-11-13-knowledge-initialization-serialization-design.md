# Knowledge Initialization Serialization Design

Date: 2026-11-13

## Problem

The knowledge sync service currently guards runs by project ID, so separate
projects can invoke OpenWiki concurrently. Their generated files are isolated
in project/run workspaces, but OpenWiki synchronizes bundled skills into a
shared user home. The Nexus integration also documents concurrent-start `EBUSY`
risk on Windows, and its current start staggering does not cover domain planning.

The Vue app stores the active operation and progress in global refs without an
owner project ID. Switching projects can therefore show one project's progress
inside another project's Knowledge Base view.

## Decision

Allow only one OpenWiki-backed generation operation at a time per Nexus service
process. The operation owns the lock from admission through compilation and
Proposal creation, and releases it on every return path. Keep the existing
per-project guard as well. Initialization, check-and-enrich, and any update
check that could proceed to OpenWiki generation reserve this gate before the
update check begins, so competing requests have a clear first owner even when
the check determines that no generation is needed. Adopting an existing KB
does not invoke OpenWiki and does not use the gate.

When another project requests a gated operation, return HTTP 409 with the
active project ID. The frontend resolves that ID to the project name and tells
the user which project is running.

Track the active operation's project ID in the frontend. Render its progress
only when that project is selected; other projects show no foreign progress.
If the user requests generation from another project, show the active project's
name without starting a second request. Backend locking remains authoritative
for multiple tabs and clients. When returning to the active project, refresh
its project-scoped run list and display the current run. Ignore late data loads
whose project ID no longer matches the selected project.

## Data and failure boundaries

- Each OpenWiki run continues to use its isolated project/run workspace and
  project-scoped cache.
- Generated content remains a pending Proposal saved under its owning project;
  it is not applied to the project's KnowledgeBase until reviewed and applied.
- A same-project repeated `initialize` request cancels and waits for the prior
  initialization, records it as cancelled, then starts the replacement. Other
  same-project Knowledge operations continue to use the existing busy guard.
- Persisted `running` initialization records without a live in-process owner
  are marked cancelled before a replacement starts.
- A different-project request is rejected by the global OpenWiki gate and
  identifies the current owner.
- The lock is process-local. Coordination between multiple Nexus service
  processes sharing one OpenWiki home is outside this change.

## Acceptance checks

- While project A is generating, project B's Knowledge Base view does not show
  A's progress.
- Starting a gated operation from B while A owns the lock reports that A is
  running and does not invoke OpenWiki for B.
- Returning to A shows A's current run state and progress.
- Starting initialization again for A cancels the previous A initialization;
  at most one A initialization is `running` at any time.
- Starting initialization for A while A is running `enrich`, `check`, or
  another non-initialization operation remains busy and does not cancel it.
- A persisted orphaned A initialization is marked cancelled when a new A
  initialization starts.
- Once A finishes or fails, B can start a gated operation.
- Adopting an existing KB remains available while OpenWiki generation is
  active.
- Late responses for A do not replace project B's displayed KB state.
