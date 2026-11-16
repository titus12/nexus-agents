# Replace Project Knowledge Initialization Implementation Plan

> **For agentic workers:** Execute inline in this session. Keep the process-wide OpenWiki gate for different projects.

**Goal:** A new Knowledge Base initialization for a project cancels and replaces that project's older running initialization without overlapping OpenWiki processes.

**Architecture:** The knowledge sync service owns a cancellable context and completion signal for the active initialization. A replacement waits for that run to exit, records its terminal status, repairs orphaned persisted `running` records, then starts the new run. The Vue page allows replacement only for initialization and ignores stale progress and errors from the replaced request.

**Tech Stack:** Go, `net/http`, Vue 3, TypeScript, Vite.

---

## Files and responsibilities

- `internal/knowledgesync/service.go`: same-project initialization takeover, OpenWiki process cancellation, and cancelled/orphaned run persistence.
- `internal/knowledgesync/state.go`: add a cancelled run stage if required by the existing status model.
- `web/src/App.vue`: enable the initialization replacement action and scope progress/request cleanup to the operation start ID.
- `docs/superpowers/specs/2026-11-13-knowledge-initialization-serialization-design.md`: update the same-project duplicate rule while preserving the cross-project serialization design.
- `web/dist/`: rebuild embedded frontend assets; do not restart the active Nexus process.

## Task 1: Cancel and replace only same-project initialization

- [x] Track active initialization context and completion under the existing service mutex.
- [x] On a replacement, cancel the current same-project `initialize` context and wait for its release before acquiring the per-project and process-wide OpenWiki locks.
- [x] Keep active enrich/check/apply operations and another project's OpenWiki work protected by existing busy errors.
- [x] Mark persisted `running` initialization records without a live in-process owner as `cancelled` before creating the replacement run.
- [x] When cancellation propagates out of compilation, save the prior run as `cancelled`, set its end time and reason, and do not count it as a synchronization failure.
- [x] Check cancellation before persisting a generated proposal so a replaced run cannot publish a late result.

## Task 2: Let the user replace an initialization from the Knowledge Base page

- [x] Enable the initialization button when the current project's active operation or run history shows a running `initialize` run.
- [x] Label the action as a replacement while an initialization is active; keep other knowledge operation buttons disabled.
- [x] Key progress polling and result/error cleanup to the captured operation start time so an older request cannot clear or overwrite its replacement.
- [x] Display the cancelled stage/status in the existing run list.

## Task 3: Rebuild the embedded frontend without restarting Nexus

- [x] Run `cd web; npm run build` after the Vue change so the user's manual service restart serves the updated UI.
- [x] Do not run automated tests or restart the active Nexus process; the user will restart and exercise initialization.
- [x] Report the manual acceptance checks: the older same-project run becomes cancelled; exactly one replacement run is running; other-project OpenWiki work still reports busy.
