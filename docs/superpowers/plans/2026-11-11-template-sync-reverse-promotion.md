# Template Revision Tracking and Reverse Promotion Plan

> **For agentic workers:** Implement inline in this session. Do not delegate.

**Goal:** Track the template library revision and let a project promote reviewed edits back to existing Nexus templates without including project-owned files or overwriting concurrent Nexus changes.

**Architecture:** Add a manifest schema version, content-derived template revision, and UTC sync timestamp to the user's per-project Nexus metadata. Add a separate reverse-preview/apply flow. It considers only paths in the managed template manifest, promotes a project edit only when the Nexus source still matches the last-synced baseline, and reports concurrent edits as conflicts. Reverse promotion never creates a new template path.

**Tech Stack:** Go catalog and HTTP API, Vue 3/TypeScript console, per-project JSON metadata.

---

### Task 1: Track manifest and library revisions

- [x] Add a manifest schema version, current template tree revision, and UTC last-synced timestamp to per-project metadata.
- [x] Preserve the new fields during project re-import/rescan and persist them after forward sync.
- [x] Compute a stable SHA-256 revision from the sorted relative paths and contents of the template tree.
- [x] Show the current revision and last-synced timestamp in the Overview sync preview.

### Task 2: Plan and apply reverse promotion

- [x] Preview only files in the saved Nexus-managed manifest; project-only paths stay out of scope.
- [x] Promote only when the project differs from the baseline and the Nexus source still equals that baseline.
- [x] Report Nexus-removed paths and concurrent project/Nexus edits; never create missing template paths or overwrite conflicts.
- [x] Revalidate the preview, project hashes, Nexus hashes, and library revision before writing source templates.
- [x] After promotion, update promoted baseline hashes, template revision, and sync time, then rescan the project.

### Task 3: Expose and explain the reverse flow

- [x] Add expiring reverse-preview and reverse-apply API routes with project-bound plan IDs.
- [x] Keep one Overview “同步 Nexus 模板” action and offer both directions in its preview flow, with promote/conflict counts and per-file reasons.
- [x] State clearly that project-only files are not submitted and conflicts require manual resolution.
- [x] Refresh the production frontend bundle without clearing existing `web/dist` assets.

### Task 4: Review and compile

- [x] Inspect the final diff while preserving pre-existing Knowledge/OpenWiki changes.
- [x] Compile changed Go packages and build the production frontend; do not add or run tests unless requested.
