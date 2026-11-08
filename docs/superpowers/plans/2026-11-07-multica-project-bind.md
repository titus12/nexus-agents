# MultiCA Project Bind Implementation Plan

> Execute inline in this chat; no delegation or Git operations are required.

**Goal:** Deliver a portable Skill, task-scoped binding script, and shared Agent prompt for selecting one main project per Feishu topic.

**Architecture:** A standalone Skill owns its Python helper. The helper discovers the current daemon task context, uses only a task token, resolves an existing project, and verifies a single project PATCH. It never switches an already-bound topic or performs project work in the binding turn.

**Tech Stack:** Python standard library, Markdown, MultiCA existing HTTP API.

### Tasks

- [x] Add `skills/multica-project-bind/SKILL.md` and `scripts/bind_project.py`; do not depend on the retired orchestrator.
- [x] Add a shared `references/agent-prompt.md` covering binding, next-turn execution, and read-only investigation of other repositories without rebinding.
- [x] Add `cmd/test_multica_project_bind.py` with fake API cases for task identity, credential rejection, ambiguous projects, existing bindings, verification, and uncertain PATCH outcomes.
- [x] Run `rtk proxy python cmd/run_tests.py test_multica_project_bind` (21 tests passed) and Skill Creator validation (passed with UTF-8 mode).
- [x] Install the validated Skill into the local Codex skill directory without changing global model configuration; provide the prompt file for MultiCA without overwriting live Agent instructions.

### Binding invariants

- Never read the user's global MultiCA config or expose tokens.
- No session-ID override; operate only on the current daemon context.
- Exact project names, IDs, or registered local paths; ambiguity is an error.
- Existing main project is retained. Investigating another project is not a binding operation.
- Re-read before PATCH and verify after it. On uncertain results, read back rather than retrying PATCH.
- Initial binding is next-turn effective; it does not restart the current model process.
- Client checks cannot make competing cross-process updates atomic; conflicting outcomes are reported and do not trigger rollback of another actor's binding.
