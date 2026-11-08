# Scheduled committed-change KnowledgeBase auto-sync Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let projects opt into interval-based KB synchronization that reads committed deltas, generates incremental proposals, and automatically applies only safe default-selected changes.

**Architecture:** Keep the existing per-project scheduler and `Setting.yaml` profile. Add a scheduler-only service path that reuses the current proposal generation and apply safeguards, while manual checks remain proposal-only. Expose the existing schedule fields in the KB sync page and keep all generated KB edits local for normal Git review.

**Tech Stack:** Go, Vue 3, TypeScript, YAML profiles, existing Git snapshot and KnowledgeSync services.

---

## File map

- `internal/knowledgesync/profile.go`: profile defaults and schedule validation. The profile currently defaults the schedule on, while both shipped YAML samples default it off; align the factory with the approved opt-in behavior.
- `internal/knowledgesync/service.go`: `CheckUpdates`, `checkUpdatesLocked`, `CheckAndEnrich`, and `ApplyProposal` orchestration. Keep manual checks separate from scheduled auto-apply and resume valid pending proposals without regenerating them.
- `internal/knowledgesync/proposal.go`: proposal changes carry `Selected`; add a persisted scheduled-auto-apply eligibility flag and pass an explicit selected path list because a nil path list means apply all changes.
- `internal/knowledgesync/scheduler.go`: keep the existing one-minute process poll and configured per-project interval; call the scheduler-specific service entry point.
- `web/src/App.vue`: sync policy save flow and KB sync page. Add schedule controls and explain the profile/initialization prerequisites.
- `web/src/types.ts`: `KnowledgeSyncProfile.schedule` already contains the required fields; no type change is expected.
- `templates/KnowledgeBase/Setting.yaml` and `KnowledgeBase/Setting.yaml`: both already set `schedule.enabled: false`; retain that value and verify it matches the Go factory.
- `internal/wikicompiler/workspace.go`: existing archive-based snapshot is the source boundary. Scheduled manifests and impact paths must resolve to files in the target commit before compiler input is built.

## Task 1: Align the profile default and expose schedule settings

**Files:**
- Modify: `internal/knowledgesync/profile.go:165-210`
- Modify: `web/src/App.vue:592-608`
- Modify: `web/src/App.vue:1947-2000`
- Reference: `web/src/types.ts:488`
- Reference: `templates/KnowledgeBase/Setting.yaml:72-75`
- Reference: `KnowledgeBase/Setting.yaml:278-281`

- [ ] **Step 1: Make generated profiles opt in**

In `DefaultProfile`, set the schedule to disabled while retaining the existing 30-minute interval and committed-only setting:

```go
Schedule: ScheduleSettings{Enabled: false, IntervalMinutes: 30, CommittedChangesOnly: true},
```

Keep both YAML samples at `enabled: false`; verify profile discovery inherits the disabled value through `DefaultProfile`.

- [ ] **Step 2: Add the controls to the existing policy section**

Bind the switch and numeric input to `knowledgeSyncProfile.schedule`; keep the interval within the existing 1–10080 minute validation range. Keep committed-only enabled and display it as fixed policy text:

```vue
<label class="knowledge-schedule-toggle">
  <input v-model="knowledgeSyncProfile.schedule.enabled" type="checkbox" />
  启用定时增量同步
</label>
<label>
  检查间隔（分钟）
  <input
    v-model.number="knowledgeSyncProfile.schedule.intervalMinutes"
    type="number"
    min="1"
    max="10080"
    :disabled="!knowledgeSyncProfile.schedule.enabled"
  />
</label>
<p class="muted">只检查已提交变更；没有新提交时不会调用模型。</p>
```

- [ ] **Step 3: Preserve the fields through the existing save path**

Keep the current spread of `knowledgeSyncProfile.value` in `saveKnowledgePolicyForCurrentProject`; confirm the saved profile returned by `saveKnowledgeSyncProfile` replaces the local ref. Do not add a new endpoint or duplicate profile state.

- [ ] **Step 4: Explain the missing-profile setup path**

When `knowledgeSyncProfileExists` is false, show that the user must generate and save a policy, then manually initialize or adopt the KB before enabling scheduled sync. Do not create a profile or enable scheduling as a side effect of project import.

## Task 2: Add scheduled-only automatic proposal application

**Files:**
- Modify: `internal/knowledgesync/service.go:628-645`
- Modify: `internal/knowledgesync/service.go:649-790`
- Modify: `internal/knowledgesync/service.go:795-848`
- Modify: `internal/knowledgesync/proposal.go:31-45`
- Reference: `internal/knowledgesync/proposal.go:321-421`

- [ ] **Step 1: Keep manual checks proposal-only**

Preserve `CheckUpdates` behavior for the manual API action. Route the manual and scheduled entry points through one private implementation with an explicit scheduled-mode flag:

```go
func (s *Service) CheckUpdates(ctx context.Context, request ProjectRequest) (SyncResult, error) {
    return s.checkUpdates(ctx, request, false)
}

func (s *Service) CheckScheduledUpdates(ctx context.Context, request ProjectRequest) (SyncResult, error) {
    return s.checkUpdates(ctx, request, true)
}
```

The shared method keeps the existing lock-release-before-generation sequence. Only the scheduled path attempts automatic application. It returns without applying when validation fails, the proposal is not pending, the persisted eligibility flag is false, or no proposal change is selected. Preserve the change classification from `checkUpdatesLocked` before releasing its lock and pass the eligibility decision into the internal incremental compiler before it saves the proposal. Manual `CheckUpdates` and public `CheckAndEnrich` always pass `false`.

Define `checkUpdates(ctx, request, scheduled bool)` by extracting the current `CheckUpdates` body. It calls `checkUpdatesLocked(ctx, request, scheduled)`, releases the project lock before any compile or apply call, and propagates the original check classification to the scheduled path. Add internal `checkAndEnrich(ctx, request, autoApplyEligible bool)` and `compilePreview(..., autoApplyEligible bool)` helpers; keep public `CheckAndEnrich` passing `false`. The scheduled path sets eligibility only when the check result's `ReasonCode` is `stable_change_detected` and its `ChangeClass` is not `ChangeHighRisk`.

- [ ] **Step 2: Resume an existing valid proposal**

Add `AutoApplyEligible bool` to `KnowledgeProposal` with JSON field `autoApplyEligible`; its zero value is false. Pass the scheduled-mode flag into `checkUpdatesLocked`. Return the loaded pending proposal in `SyncResult.Proposal` when it targets the current branch and `HEAD`. A valid eligible scheduled proposal resumes application instead of invoking `CheckAndEnrich` again. A same-HEAD invalid scheduled proposal remains visible and returns without model work; a manual check can explicitly retry it, and a later commit makes the old proposal stale before regenerating the full unprocessed delta. Set and persist `AutoApplyEligible` as part of `compilePreview` before the proposal is saved. Leave it false for manual proposals, initial/full proposals, and proposals created after a missing or rewritten base.

- [ ] **Step 3: Derive an explicit default-selected path list**

Add a helper in `service.go` that collects only changes already marked selected, normalizes and deduplicates their paths, and returns a stable sorted list. Import `sort` if it is not already present:

```go
func selectedProposalPaths(changes []ProposalChange) []string {
    paths := make([]string, 0, len(changes))
    seen := make(map[string]struct{}, len(changes))
    for _, change := range changes {
        if !change.Selected {
            continue
        }
        path := normalizeRelativePath(change.Path)
        if _, ok := seen[path]; ok {
            continue
        }
        seen[path] = struct{}{}
        paths = append(paths, path)
    }
    sort.Strings(paths)
    return paths
}
```

If the returned list is empty, leave the valid proposal pending for review. Never call `ApplyProposal` with `Paths: nil` from the scheduled path because nil currently means apply every proposal change.

- [ ] **Step 4: Apply through the existing guarded API**

Call the existing `ApplyProposal` with `ApplyProposalInput{Paths: selectedPaths}`. This retains validation, exact branch/HEAD checks, writable-path checks, rollback behavior, local KB validation, export refresh, and the existing processed-commit update. Do not add a Git commit or push.

- [ ] **Step 5: Keep high-risk proposals manual**

Keep the scheduler eligibility flag false for a full comparison proposal created because the base revision is missing or rewritten. Leave invalid, stale, high-risk, and unselected changes visible for manual review. An apply failure must retain the proposal and must not advance `LastProcessedCommit`.

## Task 3: Route the scheduler through the committed-only gate

**Files:**
- Modify: `internal/knowledgesync/scheduler.go:62-80`
- Modify: `internal/knowledgesync/service.go:649-790`
- Reference: `internal/knowledgesync/git.go:51-150`
- Reference: `internal/wikicompiler/workspace.go:60-103`

- [ ] **Step 1: Call the scheduled service entry point**

Change the scheduler call from `CheckUpdates` to `CheckScheduledUpdates`. Keep the existing interval check, schedule-enabled gate, blocked-state circuit breaker, and retry timestamp behavior.

- [ ] **Step 2: Preserve the no-change fast path**

Keep the `LastProcessedCommit == HEAD` return before diff classification, CodeGraph, OpenWiki, and model work. Update the last-check timestamp as today. A valid pending proposal is the only reason to resume work when `HEAD` is unchanged.

- [ ] **Step 3: Keep all compiler source paths inside the target commit**

Continue to compute the delta from `LastProcessedCommit` to the captured target `HEAD`. Before creating the compiler manifest, ensure each changed or CodeGraph-expanded path exists in the target Git tree. Build the compiler workspace from that target revision with the existing archive mechanism; never read active working-tree source files as compiler source.

- [ ] **Step 4: Advance the baseline only for completed work**

Advance `LastProcessedCommit` for irrelevant/test/generated changes through the existing no-model path, or after successful scheduled application. On generation or apply failure, retain the previous baseline and rely on the existing retry/backoff state. When a newer commit arrives, mark the older proposal stale and recalculate the full unprocessed delta.

## Task 4: Align sync-page feedback

**Files:**
- Modify: `web/src/App.vue` sync profile and status sections
- Reference: `docs/superpowers/specs/2026-11-02-scheduled-knowledge-auto-sync-design.md`

- [ ] **Step 1: Show the effective schedule and local-apply status**

Show whether scheduled sync is enabled, the configured interval, last processed commit, and whether an update is pending, auto-applied, failed, or awaiting human review. Keep the normal Git commit action in the user's existing project workflow.

- [ ] **Step 2: Keep descriptions consistent with actual behavior**

Use concise UI copy that says scheduled sync reads committed changes only, automatically applies default-selected changes, and leaves human-managed pages for review. Do not imply that importing a project alone starts model work.

## Task 5: Review the implementation against the approved design

**Files:**
- Review: `internal/knowledgesync/profile.go`
- Review: `internal/knowledgesync/service.go`
- Review: `internal/knowledgesync/scheduler.go`
- Review: `internal/knowledgesync/proposal.go`
- Review: `web/src/App.vue`
- Review: `templates/KnowledgeBase/Setting.yaml`
- Review: `KnowledgeBase/Setting.yaml`

- [ ] **Step 1: Check schedule configuration consistency**

Confirm the Go profile factory, UI controls, profile-save API, and shipped YAML samples agree: disabled by default, valid interval, and committed-only enabled.

- [ ] **Step 2: Check token and source boundaries**

Trace the no-change path to confirm it exits before CodeGraph/OpenWiki/model work. Trace a changed path from `DiffCommitted` through the target-revision workspace and verify no working-tree source content enters the manifest.

- [ ] **Step 3: Check automatic-apply safety**

Trace the scheduled path to confirm it supplies an explicit selected-path list, refuses invalid/high-risk/stale proposals, retains human-managed pages, resumes a valid pending proposal without regeneration, and advances the baseline only after completion.

- [ ] **Step 4: Check formatting and scope**

Run `rtk git diff --check`; expect no output and exit code 0. Inspect the final diff. Do not stage or commit unrelated pre-existing workspace changes.

## Acceptance checklist

- [ ] Schedule is user-controlled and disabled by default.
- [ ] No new commit means no model/OpenWiki invocation.
- [ ] Only committed delta paths from the target revision feed incremental source analysis.
- [ ] Scheduled proposals apply only valid, non-high-risk, default-selected paths.
- [ ] Human-managed pages and local Git commit behavior remain protected.
- [ ] A pending valid proposal resumes without another model generation.
- [ ] Failures retain the processed baseline and use backoff.
