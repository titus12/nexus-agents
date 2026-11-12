# OpenWiki Proposal Run Diagnostics Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make the Knowledge Sync UI accurately show OpenWiki generation as ongoing and preserve bounded, redacted command output when OpenWiki times out.

**Architecture:** Keep the existing run-stage API and 20-minute deadline. In the compiler, retain the newest bytes in each existing bounded output buffer and use the current redaction/tail formatter for both primary and Domain-repair timeout errors. In the Knowledge UI, make only `compiling_openwiki` indeterminate and replace its stage-weight percentage with a Proposal-generation label.

**Tech Stack:** Go, Vue 3, TypeScript, Vite.

---

## File Map

- Modify `internal/wikicompiler/openwiki.go`: change `limitedBuffer.Write` to keep the last `MaxOutput` bytes; attach `commandFailureOutput` to the primary and Domain-repair deadline errors. The existing formatter redacts sensitive environment values and limits each output stream to 2 KiB.
- Modify `web/src/App.vue`: show `OpenWiki 正在生成 Proposal` for `compiling_openwiki`, omit its fixed stage-weight percentage, and select the existing indeterminate progress animation for this stage.
- Do not change generated OpenWiki pages, API types, model/provider settings, timeout duration, Proposal writing behavior, or unrelated files.

## Task 1: Preserve Diagnostic Output on OpenWiki Timeouts

**Files:**
- Modify: `internal/wikicompiler/openwiki.go`

- [ ] **Step 1: Make the bounded buffer retain its newest bytes**

Replace `limitedBuffer.Write` with the following implementation. It preserves the existing return contract (`Write` reports the full input length) while keeping only the last `limit` bytes:

```go
func (b *limitedBuffer) Write(data []byte) (int, error) {
	original := len(data)
	if b.limit <= 0 {
		return original, nil
	}
	if len(data) >= b.limit {
		b.buffer.Reset()
		_, _ = b.buffer.Write(data[len(data)-b.limit:])
		return original, nil
	}
	if overflow := b.buffer.Len() + len(data) - b.limit; overflow > 0 {
		remaining := append([]byte(nil), b.buffer.Bytes()[overflow:]...)
		b.buffer.Reset()
		_, _ = b.buffer.Write(remaining)
	}
	_, _ = b.buffer.Write(data)
	return original, nil
}
```

- [ ] **Step 2: Include the formatted output in both timeout errors**

In `OpenWiki.compile`, change the primary deadline branch to:

```go
if runContextErr == context.DeadlineExceeded {
	return GeneratedBundle{}, fmt.Errorf(
		"OpenWiki timed out after %s: %s",
		timeout,
		commandFailureOutput(result, input.Environment),
	)
}
```

Change the Domain-repair deadline branch to:

```go
if runCtx.Err() == context.DeadlineExceeded {
	return GeneratedBundle{}, fmt.Errorf(
		"OpenWiki timed out after %s while repairing Domain output: %s",
		timeout,
		commandFailureOutput(repairResult, input.Environment),
	)
}
```

Keep `commandFailureOutput` as the shared formatter. It already redacts environment values before applying `boundedTail(..., 2048)` separately to stderr and stdout; when both streams are empty it returns `no command output`.

- [ ] **Step 3: Review the Go diff and compile packages**

Run from the repository root:

```powershell
rtk go build ./...
```

Expected: command succeeds. Do not run test commands or start a new Proposal generation for this change.

## Task 2: Show OpenWiki as Indeterminate Progress

**Files:**
- Modify: `web/src/App.vue`

- [ ] **Step 1: Set the user-facing stage label**

In `knowledgeStageLabel`, change the `compiling_openwiki` entry to:

```ts
compiling_openwiki: "OpenWiki 正在生成 Proposal",
```

- [ ] **Step 2: Hide the fixed percentage and select indeterminate progress**

Update `knowledgeProgressLabel` and `knowledgeProgressIsIndeterminate` to:

```ts
function knowledgeProgressLabel() {
  if (knowledgeGraphRebuildInProgress.value) {
    return "正在幂等导出并索引 GBrain";
  }
  const run = knowledgeProgressRun.value;
  if (!run) return "正在提交初始化任务";
  if (run.stage === "compiling_openwiki") return knowledgeStageLabel(run.stage);
  const progress = typeof run.progress === "number" ? ` (${run.progress}%)` : "";
  return `${knowledgeStageLabel(run.stage)}${progress}`;
}

function knowledgeProgressIsIndeterminate() {
  return knowledgeGraphRebuildInProgress.value
    || !knowledgeProgressRun.value
    || knowledgeProgressRun.value.stage === "compiling_openwiki";
}
```

The existing template binds this boolean to the indeterminate CSS class and already displays `formatKnowledgeOperationElapsed()`. Do not change the timer or other stages' percentage display.

- [ ] **Step 3: Build the web application**

Run in `web`:

```powershell
rtk npm run build
```

Expected: `vue-tsc -b` and Vite complete successfully. Inspect the diff afterward and ensure generated output did not add unrelated files.

## Task 3: Check the Final Change Against the Approved Design

**Files:**
- Review: `internal/wikicompiler/openwiki.go`
- Review: `web/src/App.vue`

- [ ] **Step 1: Check whitespace and inspect only the intended source diff**

Run from the repository root:

```powershell
rtk git diff --check
rtk git diff -- internal/wikicompiler/openwiki.go web/src/App.vue
```

Expected: no whitespace errors; the diff changes only the bounded output behavior, both timeout messages, and the `compiling_openwiki` label/progress handling.

- [ ] **Step 2: Confirm the approved invariants by inspection**

Verify that `NewOpenWiki` still sets `Timeout: 20 * time.Minute`, no model/provider configuration changed, timeout still returns an error (so failed runs do not create a Proposal), and no retry or live subprocess-output UI was added. Do not generate a new Proposal as part of validation.

## Acceptance Checklist

- [ ] `compiling_openwiki` shows `OpenWiki 正在生成 Proposal`, an indeterminate bar, and the existing increasing elapsed time; it does not show `65%`.
- [ ] Primary and Domain-repair timeout errors use the existing redaction formatter and include at most 2 KiB per stream.
- [ ] Long subprocess output retains its tail within the existing per-stream buffer limit.
- [ ] The 20-minute deadline, model/provider configuration, failed-run behavior, and Proposal write boundary remain unchanged.
- [ ] Go build, web build, and `git diff --check` succeed; no automated tests are run.
