# Retire Workflow Surfaces Implementation Plan

> **For agentic workers:** Use inline execution in this task and complete the checklist in order. Do not perform Git write operations.

**Goal:** Remove the product's workflow triggers, graph editor, run/evaluation surfaces, and active multica workflow prompts while preserving project management, model routing, and KnowledgeBase capabilities.

**Architecture:** Delete workflow-owned template assets and detach catalog/API/UI code from workflow graph and workflow-run concepts. Remove TaskRun/evaluation skill entrypoints and their workflow-facing surfaces. Retire the active multica role-prompt dispatch path while retaining stored task history for inspection; preserve KB retrieval, maintenance, curator skills, and their prompt assets.

**Tech Stack:** Go HTTP/API and catalog, Vue 3, Python orchestrator, Markdown/YAML template assets.

---

### Task 1: Remove template workflow entrypoints and assets

**Files:**
- Delete: `templates/.agents/skills/wf-*/`
- Delete: `templates/.agents/skills/nexus-taskrun-submit/`
- Delete: `templates/.agents/skills/nexus-evaluation-review/`
- Delete: `templates/.claude/commands/wf-*.md`
- Delete: `templates/.opencode/commands/wf-*.md`
- Delete: `templates/.claude/workflows/`
- Modify: `templates/AGENTS.md`
- Modify: `templates/.claude/rules/go-00-routing.md`
- Modify: `templates/.claude/rules/unity-00-routing.md`
- Modify: `internal/catalog/template_initializer.go`
- Modify: `internal/catalog/template_initializer_test.go`
- Modify: `scripts/verify_template_catalog.py`

- [x] Remove only workflow/TaskRun/evaluation assets. Keep `.agents/skills/kb-*`, `.agents/skills/nexus-knowledge-retrieval`, and all KB references, helpers, and prompts.
- [x] Remove routing instructions that point to deleted `wf-*` entries and leave ordinary language/project-specific guidance intact.
- [x] Remove workflow-specific initializer path rules and update existing catalog expectations to describe the reduced template set.

### Task 2: Remove workflow, TaskRun, and evaluation catalog/API surfaces

**Files:**
- Modify: `internal/catalog/catalog.go`
- Modify: `internal/catalog/project_scan.go`
- Delete or simplify: `internal/catalog/project_workflow.go`
- Modify: `internal/catalog/evaluation.go` and its callers
- Modify: `internal/httpapi/server.go`
- Remove workflow-only session/run dependencies from: `cmd/nexus-agents/main.go`, `internal/codexrouter/`, `internal/workflowrunner/`, `internal/taskrunsubmit/`
- Modify: corresponding catalog, HTTP API, router, and runner tests to remove retired contracts.

- [ ] Remove workflow graph types, catalog inventory, project-copy scanning/editing, and `/api/workflows*` and `/api/workflow-runs*` routes. The HTTP routes and public inventory are retired; internal graph/store helpers remain dormant.
- [x] Remove TaskRun/evaluation routes and page data dependencies as requested; keep the Codex proxy and model routing operational without workflow attribution.
- [x] Preserve all KnowledgeBase, project import, template, infrastructure, and model-route APIs.

### Task 3: Remove workflow and evaluation UI

**Files:**
- Modify: `web/src/App.vue`
- Modify: `web/src/api.ts`
- Modify: `web/src/types.ts`
- Delete: `web/src/workflow-graph.ts`
- Delete: `web/src/workflow-task-run.ts`
- Modify or remove: workflow/evaluation-specific frontend tests and styles.

- [x] Remove global/project workflow navigation, graph canvas/editor, run drawer, statistics/evaluation pages, and their API/types/state.
- [x] Keep project, agent, rule, skill, model-route, infrastructure, and KnowledgeBase screens.

### Task 4: Retire active multica workflow prompts

**Files:**
- Modify: `cmd/review_orchestrator_v2.py`
- Modify: `cmd/orchestrator/runtime/compat_effects.py`
- Modify: `cmd/orchestrator/prompt_bundle.py` and relevant adapter binding paths
- Remove active workflow role prompt assets under `docs/multi/` and `docs/multi/runtime/` while retaining non-prompt historical records as archive material.
- Modify: multica startup/runtime documentation and workflow-specific test expectations.

- [x] Stop creating or resuming new workflow-agent dispatches against the removed Zhongshu/Menxia prompt bundles; make the retired state explicit at the entrypoint.
- [x] Preserve read-only inspection of existing task records where it does not require loading retired prompts.
- [x] Retain KB search/maintenance prompt text and ensure no KB Skill directory is deleted.

### Task 5: Reconcile source documentation

**Files:**
- Modify: `README.md` and maintained source docs that describe active workflow features.
- Do not edit generated pages under `openwiki/`; they are refreshed by the scheduled OpenWiki workflow.

- [x] Remove active workflow feature claims and document the remaining project, routing, and KB capabilities.
- [ ] Check for stale executable references to deleted workflow assets across templates, source, scripts, and maintained docs.

### Task 6: Review the final change set

- [x] Confirm the KB skill directories and search-before-work prompt remain present.
- [x] Confirm active template workflow Skills, command entrypoints, bodies/graphs, and multica role-prompt bindings are retired.
- [x] Report that automated tests and validation were not run in this task.

The checked-in `web/dist` bundle was not regenerated because this task was explicitly kept build-free; rebuild it before running the Go-embedded UI. Workflow graph/store helpers and historical design/archive material remain unreachable from the active HTTP/UI entrypoints and are the remaining code-level cleanup boundary.
