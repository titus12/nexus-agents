# Managed Template Sync and Cleanup Implementation Plan

> **For agentic workers:** Implement inline in this session; no subagent delegation is authorized. Steps use checkbox syntax for tracking.

**Goal:** Make Overview template sync preview and apply safe creates, updates, and removals while preserving project-owned files.

**Architecture:** Persist per-project managed template paths and last-applied hashes in the user's Nexus project index. Build a read-only plan from current templates, the saved manifest, and a one-time previous-template hash index for the 2026-11-08 library cleanup; apply only after the preview plan is revalidated. Unknown and locally modified paths are retained and reported.

**Tech Stack:** Go catalog and HTTP API, Vue 3/TypeScript console, JSON metadata.

---

### Task 1: Record managed template paths per project

**Files:**
- Modify: `internal/catalog/local_import.go`
- Modify: `internal/catalog/project_template_sync.go`
- Create: `internal/catalog/template_sync_legacy.json`

- [x] Add a `templateSyncFiles` map of normalized relative paths to SHA-256 hashes to `UserProjectRecord`.
- [x] Preserve the map when `upsertUserProjectRecord` refreshes project metadata, and add a helper that updates it by project root without dropping other index fields.
- [x] Generate the previous-template hash index from every regular template file at `5caa996^`; include the source commit in the JSON header.
- [x] On first run, adopt target files that exactly match current templates, update files that exactly match the previous template hash, delete retired files that exactly match the previous template hash, and preserve/report mismatches.

### Task 2: Build and apply a revalidated sync plan

**Files:**
- Modify: `internal/catalog/project_template_sync.go`
- Modify: `internal/catalog/catalog.go`

- [x] Define preview file actions `create`, `update`, `unchanged`, `delete`, `preserve_modified`, and `preserve_unmanaged`, each with a relative path and source/target hash.
- [x] Keep the existing project-type and KnowledgeBase protections for both writes and deletes.
- [x] For paths already in the project manifest, update or delete only when the current target hash still equals the last-applied hash; otherwise preserve and report.
- [x] For current template paths absent from the project manifest, create when missing, adopt as managed when byte-identical to current or previous Nexus content, and preserve as unmanaged when an existing file differs from both.
- [x] Detect absent source paths through the saved project manifest. On first migration only, also inspect the previous-template hash index.
- [x] Treat LF/CRLF-only differences as the same text content when checking removed historical templates; preserve all other content differences.
- [x] Before applying, re-read source and target hashes and reject stale plans. Write current files, remove exact managed deletions, merge the managed `.gitignore` block, then persist the new manifest.

### Task 3: Expose preview and apply through the API

**Files:**
- Modify: `internal/httpapi/server.go`

- [x] Add expiring template-sync plans keyed by opaque plan ID, separate from initializer plans.
- [x] Add project template-sync preview and apply routes; require the preview plan ID for apply while keeping the old direct API route compatible.
- [x] After apply, rescan the project and return updated copies plus counts for created, updated, deleted, unchanged, and preserved files.
- [x] Reject missing, expired, stale, or wrong-project plans without writing files.

### Task 4: Make Overview preview before applying

**Files:**
- Modify: `web/src/types.ts`
- Modify: `web/src/api.ts`
- Modify: `web/src/App.vue`
- Modify: `web/src/styles.css`

- [x] Change “同步 Nexus 模板” to open a full-tree preview rather than calling the legacy direct-sync route.
- [x] Show action counts and per-path reasons, distinguishing exact retired-template matches from modified or unmanaged files.
- [x] Keep “同步预览” for Project Config Set unchanged and label the new preview distinctly.
- [x] Apply the preview by plan ID, then refresh project copies and show created/updated/deleted/preserved counts.

### Task 5: Review scope and generated frontend output

**Files:**
- Review: `web/dist/` existing user changes before deciding whether generated assets can be refreshed.
- Review: `internal/httpapi/server.go` and `web/src/App.vue` diffs to preserve pre-existing knowledge-sync edits.

- [x] Inspect the final diff and confirm project-only and modified files have no delete action.
- [x] Do not clear existing `web/dist/` assets; build with `emptyOutDir` disabled and retain existing assets.
- [x] No tests are added or run in this implementation unless separately requested.
- [x] Compile the changed Go packages and build the production frontend bundle.

