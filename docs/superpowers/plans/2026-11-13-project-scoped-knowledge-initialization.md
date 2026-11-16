# Project-scoped Knowledge Initialization Implementation Plan

> **For agentic workers:** Implement inline in this session. Keep the existing per-project knowledge lock; the new OpenWiki gate is process-wide.

**Goal:** Serialize OpenWiki-backed generation across projects and show each operation only in its owning project's Knowledge Base view.

**Architecture:** `knowledgesync.Service` owns a process-local active OpenWiki project ID and returns a typed busy error to competing generation requests. The HTTP API returns a structured 409 response with that ID. The Vue client keeps live operation state keyed by project ID, hides foreign progress, and resolves conflicts to a project name.

**Tech Stack:** Go, `net/http`, Vue 3 Composition API, TypeScript.

---

## Files and responsibilities

- `internal/knowledgesync/service.go`: process-wide OpenWiki admission gate and owner-bearing busy error; guard the full compile/Proposal path.
- `internal/httpapi/server.go`: serialize the busy error as HTTP 409 with stable code and owner project ID.
- `web/src/api.ts`: parse structured API errors while preserving existing plain-text errors.
- `web/src/App.vue`: project-keyed operation/progress state, early owner notice, current-project-only rendering, and stale-load guards.

## Task 1: Add authoritative OpenWiki serialization

**Files:**

- Modify `internal/knowledgesync/service.go`
- Modify `internal/httpapi/server.go`

- [x] Add a typed `OpenWikiBusyError` carrying `ActiveProjectID`; its message identifies the busy project ID, and its `Is` behavior matches a package sentinel for HTTP error mapping.
- [x] Add `openWikiProjectID string` to `Service`, guarded by the existing `Service.mu`.
- [x] Implement `acquireOpenWiki(projectID string) (func(), error)`: under `Service.mu`, return `OpenWikiBusyError` when an owner exists; otherwise record this project and return an idempotent release closure that clears only its own owner.
- [x] In `compilePreview`, acquire the existing project lock first, then the OpenWiki gate. `checkUpdates` also acquires both in that order before its check phase, then calls the locked compile helper if it generates a Proposal. This ensures competing update checks have a clear owner before deciding whether generation is needed. `AdoptExisting` remains outside the OpenWiki gate.
- [x] In `writeKnowledgeSyncError`, detect `OpenWikiBusyError` before generic errors and return HTTP 409 JSON with fields `code: "openwiki_busy"`, `projectId: <active owner>`, and `message: "OpenWiki generation is already running"`.
- [x] Keep other error responses and same-project `ErrProjectSyncBusy` behavior unchanged.

## Task 2: Preserve structured busy details in the frontend API client

**Files:**

- Modify `web/src/api.ts`

- [x] Add an `ApiError` class with `status`, optional `code`, and optional `projectId` fields.
- [x] For non-2xx responses, parse JSON bodies when the response content type is JSON. Construct `ApiError` from `message`, `code`, and `projectId`; for current text responses, preserve the existing text-based `Error` message.

## Task 3: Scope Knowledge operations and progress by project

**Files:**

- Modify `web/src/App.vue`

- [x] Replace the single `knowledgeOperation`, `knowledgeProgressRun`, start time, elapsed time, and graph-rebuild flag with an operation-state record keyed by project ID. Each entry stores operation kind, `usesOpenWiki`, start time, elapsed seconds, latest run, and graph-rebuild status.
- [x] Derive the current project's operation from `currentProject.id`. Use it for the header chip, operation button labels, status panel, and progress bar. No operation owned by another project may render in the selected project's panel.
- [x] Derive the active OpenWiki owner from operation entries whose `usesOpenWiki` is true. Before starting `initialize`, `enrich`, or update checking, if another project owns OpenWiki, show `该项目正在初始化` with the owner's project name and return without sending a second request. Do not apply this precheck to `adopt`.
- [x] If the backend returns `ApiError` with code `openwiki_busy`, resolve `projectId` against `projects` and show the same owner-specific message; fall back to the ID when the project is not in the client list.
- [x] Change `pollKnowledgeProgress(projectId)` to continue while that project's operation entry exists, even while another project is selected. Update only that project's entry; update the visible run list only when that project is selected.
- [x] In each operation's `finally`, remove only the entry for its captured `projectId`; do not clear another project's progress.
- [x] In `loadKnowledgeSync(projectId)` and `loadKnowledgeExport(projectId)`, apply results or errors only if `projectId` is still selected when the request finishes. This prevents late responses for A from replacing B's visible KB state.
- [x] When loading a project's run list, preserve any running run for that project as its progress snapshot without assigning it to other project state.

## Task 4: Review the result

**Files:**

- Review only `internal/knowledgesync/service.go`, `internal/httpapi/server.go`, `web/src/api.ts`, and `web/src/App.vue`.

- [x] Inspect the diff for owner-lock release on every return path, owner-specific 409 details, project-ID checks on async UI updates, and progress rendering scoped to `currentProject.id`.
- [x] Confirm no test or build command was run; the user did not request implementation verification.

## Acceptance checklist

- While A runs an OpenWiki-backed generation, B displays no A progress.
- Starting an OpenWiki-backed operation in B while A owns the gate reports A's name and does not invoke OpenWiki for B.
- The same conflict works when the competing request comes from another browser tab and is rejected by the backend gate.
- Returning to A shows A's latest project-scoped run progress.
- Once A finishes or fails, B can acquire the gate.
- An `adopt` operation does not acquire the OpenWiki gate and has its own project's UI state.
- A late load from A cannot overwrite B's visible KB profile, run list, proposal, or export.
