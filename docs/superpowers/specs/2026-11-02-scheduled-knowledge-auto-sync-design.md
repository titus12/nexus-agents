# Scheduled committed-change KnowledgeBase sync

**Status:** Approved design  
**Date:** 2026-11-02

## Context

The repository already has a scheduled KnowledgeBase sync path. A scheduler polls
projects, reads `KnowledgeBase/Setting.yaml`, and calls `CheckUpdates` when the
configured interval is due. `CheckUpdates` compares the current Git `HEAD` with
`LastProcessedCommit`; an unchanged `HEAD` skips OpenWiki and model calls. For a
changed `HEAD`, the service diffs committed revisions and generates an
incremental `KnowledgeProposal`.

There are two gaps in the current behavior:

1. A valid proposal remains pending until a person applies it.
2. The sync page does not expose the schedule switch or interval, and projects
   without `Setting.yaml` are skipped by the scheduler.

The earlier OpenWiki design describes scheduled work as proposal-only. This
document supersedes that behavior for scheduled incremental updates. Initial
KnowledgeBase setup remains a separate, manually initiated operation.

## Goals

- Let a project explicitly enable scheduled synchronization and configure its
  polling interval.
- Avoid model and OpenWiki work while the committed `HEAD` is unchanged.
- Build incremental updates only from committed source changes.
- Automatically apply valid proposal changes that the proposal already marks
  as selected, while preserving human-managed pages.
- Keep the generated KnowledgeBase changes local for normal Git review and
  commit; never create a Git commit automatically.

## Non-goals

- Automatically initialize or adopt a KnowledgeBase during project import.
- Include uncommitted, staged, or untracked source files in scheduled input.
- Automatically overwrite human-managed pages or apply invalid/high-risk
  proposals.
- Automatically commit, push, create a branch, or open a pull request.
- Replace the existing polling scheduler with Git hooks or a CI workflow.

## Configuration and setup

`KnowledgeBase/Setting.yaml` remains the authoritative project configuration.
The existing sync page will expose:

- a `schedule.enabled` switch;
- `schedule.intervalMinutes`;
- the committed-changes-only setting, fixed to `true` for this release.

Saving the controls uses the existing profile-save API and writes
`KnowledgeBase/Setting.yaml`. A newly created profile defaults to scheduled sync
disabled, so a project opts in explicitly. The profile factory and shipped
sample configuration must agree on this default.

Import remains lightweight. The project owner first creates/reviews its sync
profile and performs the existing manual initialize or adopt action to
establish the KnowledgeBase and Git baseline. The schedule controls are then
available to enable recurring updates. When the profile is missing, the page
must explain that policy setup and the initial manual sync are required before
scheduled work can begin.

## Scheduled polling and token use

The existing process-level poller remains. It checks for due projects using the
configured interval and skips projects whose schedule is disabled or whose
profile cannot be loaded.

For a due project:

1. Read the current branch and `HEAD`.
2. If `HEAD` equals `LastProcessedCommit` and there is no pending proposal to
   resume, update the last-check timestamp and stop. Do not run CodeGraph,
   OpenWiki, or a model call.
3. If `HEAD` changed, calculate the complete committed delta from
   `LastProcessedCommit` to that `HEAD`. Multiple commits between polls are
   handled as one update.
4. If the delta has no configured source files with knowledge impact, advance
   the processed baseline without invoking OpenWiki or a model.
5. If the delta is relevant, run the existing incremental analysis and create a
   proposal tied to the exact target commit.

If a valid proposal already targets the current `HEAD`, scheduled work resumes
its automatic-apply step from the saved proposal rather than generating another
proposal. This prevents repeated model use after a temporary apply failure.

## Committed-only input

The comparison range is always `LastProcessedCommit..target HEAD`. The compiler
must read repository source files from an isolated Git snapshot at the target
revision (using the existing archive-based workspace), not from the active
working tree. Existing KnowledgeBase pages may be used as update context, but
they do not add source files or paths to the committed delta. Uncommitted,
staged, and untracked source changes therefore cannot influence the generated
knowledge.

Classification remains in force: KnowledgeBase-only commits refresh validation
and export without OpenWiki; test-only and generated-only commits advance the
baseline without model work; relevant source/documentation commits use the
configured incremental analysis.

## Proposal application

A scheduled proposal is eligible for automatic application only when all of the
following hold:

- proposal validation is successful and contains no errors;
- the target commit and branch still match the current repository state;
- the proposal is not marked high-risk, including a missing or rewritten base
  revision that requires a full comparison;
- at least one proposal change is selected by the existing default-selection
  policy;
- every applied destination passes the existing project-relative path and
  writable-KnowledgeBase checks.

The scheduler applies exactly the changes whose saved `Selected` value is true.
Existing human-managed pages remain unselected and are never silently
overwritten. If no safe changes are selected, the proposal remains available
for review and the processed baseline does not advance.

Successful application updates local KnowledgeBase files, validates and
re-exports them, and advances `LastProcessedCommit` to the proposal target. It
does not commit those files. The existing normal Git review flow remains the
way to publish them.

## Failures and concurrency

- A changed `HEAD` during generation or before application makes the proposal
  stale. Do not apply it or advance the processed baseline; the next eligible
  check recalculates the delta against the newer `HEAD`.
- Generation, validation, or application errors are recorded in sync state and
  use the existing retry/backoff mechanism. Do not repeatedly invoke models for
  an unchanged target while a valid proposal is available to resume.
- Invalid and high-risk proposals remain visible for manual review and are not
  auto-applied.
- A later commit supersedes an older pending proposal. Regeneration uses the
  unprocessed range from the last successfully processed commit, so intervening
  commits are not lost.
- Manual initialize, adopt, proposal review, and manual apply remain available.

## Acceptance criteria

1. A user can enable scheduled sync and configure its interval from the
   KnowledgeBase sync page; saving persists those values in `Setting.yaml`.
2. A disabled or missing profile is not scheduled. A new profile defaults to
   disabled.
3. With no new commit, scheduled polling performs no OpenWiki or model work.
4. Uncommitted and untracked source changes do not appear in the generated
   proposal or its evidence.
5. Several commits between polls produce one proposal based on the full
   unprocessed committed delta.
6. A valid proposal automatically applies its default-selected changes and
   leaves human-managed changes untouched.
7. Invalid, stale, high-risk, or unselected changes are not auto-applied.
8. Successful application advances the processed commit; failed application
   does not.
9. Auto-application changes local KnowledgeBase files only and creates no Git
   commit.
10. A valid pending proposal is resumed without another model generation for
    the same target commit.

## Validation approach

The implementation review should verify unchanged-HEAD no-model behavior,
committed-snapshot input, interval/config persistence,
default-selected-only application, human-page protection, stale-target
rejection, retry behavior, and resume of a pending proposal. Any requested
repository test run must use `python cmd/run_tests.py` for Python tests and a
port separate from the active Nexus service for any service smoke check.
