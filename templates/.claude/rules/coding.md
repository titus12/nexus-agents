---
paths:
  - "**/*.{cs,go}"
---

# Coding: Comments and Logging

Applies when writing or changing code for Go, Unity C#, or .NET projects.
Import selects one project type, so only its matching language rule (`go-coding.md`,
`unity-coding.md`, or `dotnet-coding.md`) applies and is expected in that project.
That rule adds syntax details and must not contradict this file. The one allowed
narrowing: a language rule may define what "externally callable" means on its platform.

| Section | Read when |
|---|---|
| [Precedence](#precedence) | Always |
| [Comments](#comments) | Adding or changing a method or type |
| [Logging](#logging) | Adding or changing a log call |

## Design First

Design the external contract before writing code in any supported project type (Go, Unity, or .NET).

- Define inputs, outputs, error semantics (not-found vs failure vs caller
  error), side effects (does a read write state?), timeouts and retries,
  concurrency rules, and failure partial states.
- Also define the protocol or wire format, key or schema layout, versioning,
  and compatibility (how old and new formats coexist, rollout order).
- Keep the external surface minimal. Internal helpers stay private to the
  unit; implementation details do not leak into the contract.
- Contract changes (public API, wire format, error semantics) that the user has
  not already specified must be raised and confirmed before implementation.
- Match the existing interface style of the surrounding code; do not introduce
  a parallel design.

## Precedence

Highest first:

1. The project's written convention (rule file, KB entry).
2. The project's established practice: a pattern consistent across the
   codebase, such as the logger or wrapper in use, its level scheme and on/off
   switch (macro or config), and message format. Check neighboring code before
   adding a comment or log call. A one-off deviation is not a practice.
3. The defaults in this file, only where 1 and 2 are silent.

If code contradicts a written convention, follow the convention and report the
conflict. Do not rewrite untouched code to match.

## Comments

Purpose: let a reader grasp a method's intent and
contract without reading its body.

**Required:** externally callable API (by default public, protected, exported;
a language file may narrow this to its platform's real API boundary).
**Add to internal or private code only when** the name and signature cannot
convey: side effects or I/O, thread/lifecycle/ownership constraints,
non-obvious pre/postconditions, state transitions, or failure, cancellation,
timeout, and idempotency semantics. Trivial members get none.

- Lead with the purpose and, where the name does not make it obvious, the
  intent: what it is for and why it exists or works this way. State the key
  outcome. Do not restate the name or the steps.
- Descriptive text: one line preferred, three at most. Longer means the unit
  does too much or the text belongs in the KB. Structured tags (XML `param`,
  `returns`, `exception`, `remarks`) are not counted; keep only those that add
  caller-relevant information beyond the signature.
- Inline comments explain why, not what. Comment language follows
  `01-communication.md`.
- Never include KB-covered business background (cite the entry instead),
  change history, TODO/FIXME comments, or step-by-step restatements.
- Update the comment in the same change that alters the behavior. Touch only
  code you add or modify; do not backfill untouched code.

## Logging

Use the project's logger; do not add a new one.

| Level | Use for |
|---|---|
| Error | Operation failed and was not recovered |
| Warn | Recoverable abnormality, degradation, or retry |
| Info | Low-frequency lifecycle or state transitions |
| Debug | Diagnostics; off by default |

- State what happened plus tracing identifiers; keep messages stable and
  greppable. Error logs include the cause and are written once, at the
  handling boundary, not at every layer.
- Never log secrets, tokens, credentials, or personal data.
- No per-item, per-frame, or per-request logs above Debug in hot paths;
  aggregate, sample, or guard with a level check.
- A log change that affects alerts, metrics, parsing, audit, or user-visible
  output is a contract change under `test-driven-change.md`.
