# Knowledge Scan Scope Implementation Plan

> **For agentic workers:** Execute inline task-by-task in the current session, keeping changes limited to the files listed below.

**Goal:** Generate reviewed KnowledgeBase scan policies that include first-party code, documentation, selected manifests, and project-owned tests without sweeping mixed Unity asset trees or third-party/generated files into OpenWiki input.

**Architecture:** Keep the existing per-project `scan.extensions` contract for saved profiles, but give policy discovery a wider supported-text inventory. Build category-aware, module-scoped rules from that inventory; add default exclusions for dependency/generated/Unity metadata paths; and let valid AI rules refine only scoped deterministic rules instead of restoring a root wildcard. Existing `Setting.yaml` files remain project-owned and change only after a user reviews and saves a new discovery profile.

**Tech Stack:** Go, YAML profile model, existing Git inventory and OpenWiki manifest pipeline.

---

## File map

- `internal/knowledgesync/profile.go`: keep the legacy code-only fallback for callers without a saved profile; define the broader policy-discovery extension set and normalize it.
- `internal/knowledgesync/discovery.go`: collect/classify discovery candidates, recognize README and manifest paths, derive scoped rules/exclusions, and merge AI refinement without broad mixed-root includes.
- `internal/knowledgesync/discovery_client.go`: tell the model to use module-scoped code/docs/manifest rules and avoid root catch-all patterns, third-party implementation, generated files, and `.meta`.
- `internal/knowledgesync/service.go`: no behavior change is planned; it already constructs the OpenWiki manifest from `BuildInventory(...).Files` and `IncludedPaths`.
- `docs/superpowers/specs/2026-11-09-knowledge-scan-scope-design.md`: keep the approved design aligned with implementation details.
- `D:\workspace\src\entrix-sdk\UnityProject\KnowledgeBase\Setting.yaml`: do not edit automatically; the owner will regenerate/review it through the existing UI after the updated Nexus service is running.

## Task 1: Build a discovery inventory that can select docs and manifests

**Files:**
- Modify: `internal/knowledgesync/profile.go`
- Modify: `internal/knowledgesync/discovery.go`

- [x] Preserve `DefaultScanExtensions` as `cs` and `go` for legacy and direct code-only inventory callers.
- [x] Add a separate discovery allowlist for `cs`, `go`, `md`, `mdx`, `rst`, `adoc`, `json`, `asmdef`, `csproj`, `sln`, `mod`, `toml`, `xml`, and `gradle`.
- [x] Make `DiscoverPolicy` build its inventory with that discovery allowlist and make `ProfileFromDiscovery` save the same allowlist into the proposed profile.
- [x] Keep inventory selection bounded by Git tracking, the configured file-size limit, and existing binary/secret exclusions. Categorize source, docs, tests, recognized manifests, generated/dependency, and other supported text separately.
- [x] Include Markdown and recognized manifests in discovery candidates while continuing to use the saved profile's explicit extensions during ordinary sync runs.
- [x] Fix README detection to require a supported documentation extension so `README.md.meta` is never classified as a README.
- [x] Recognize `.asmdef` as a manifest. Keep JSON candidates separate from manifest selection so unrelated JSON such as resource metadata is not automatically included.

## Task 2: Generate scoped rules and preserve explicit review

**Files:**
- Modify: `internal/knowledgesync/discovery.go`
- Modify: `internal/knowledgesync/discovery_client.go`

- [x] Add default discovery exclusions for `ThirdParty`, `gen`, `generated`, `*.generated.*`, and `*.meta`; retain the existing non-overridable hard safety exclusions.
- [x] Derive include roots from recognized module manifests and safe source subtrees. For Unity paths, use a module/package root such as `Assets/CenturyGame/Entrix/**` and a separate source root such as `Assets/Scripts/**`; never collapse mixed descendants into `Assets/**`.
- [x] Emit category-specific source/test and documentation rules, plus exact paths for selected manifests. Keep project-owned tests in the scan; give docs and selected manifests high priority so they survive manifest truncation.
- [x] Drop or replace an AI include that spans mixed ownership roots; retain explicit AI excludes and report a warning when refinement is discarded or an available primary category remains uncovered.
- [x] Merge only safe deterministic rules that fill scopes the AI response did not decide. When the AI response is missing, invalid, or unsafe, use the complete deterministic policy as fallback.
- [x] Preserve the existing user review gate: the discovery response supplies rules and warnings; saving a profile is still a separate explicit action.

## Task 3: Preserve the current project configuration boundary

**Files:**
- No edits to the entrix-sdk project in this task.
- Reference: `docs/superpowers/specs/2026-11-09-knowledge-scan-scope-design.md`

- [x] Do not rewrite the current `reviewed: true` profile during Nexus startup or code upgrade.
- [ ] After the updated Nexus service is built and running, regenerate the policy in Knowledge → Sync, review first-party code/docs/tests and exclusions, then save the profile. Only then initiate a new Proposal.
- [ ] Treat any later OpenWiki `overloaded` response as the separate upstream availability failure it is; a smaller manifest is not a guarantee of service availability.

## Review checklist

- [ ] Confirm new discovery candidates include the three SDK-owned Markdown documents, first-party C# and tests, and selected SDK manifests.
- [ ] Confirm third-party implementation, generated code, `.meta`, and Unity resource files do not enter the generated manifest.
- [ ] Confirm the discovered Unity policy has no mixed-root `Assets/**` include and a valid AI policy can narrow scope without losing deterministic coverage for undecided safe modules.
- [x] Review `git diff --check` and the final source diff. Do not run automated tests or change test files in this task unless the user separately requests testing.
- [x] Do not rebuild/restart the active service or trigger OpenWiki from this implementation session.
