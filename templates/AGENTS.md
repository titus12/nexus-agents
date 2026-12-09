# Project AI Tooling Guide

This file is the project-level entry point for AI-assisted work. Keep it short, stable, and focused on where authoritative instructions live.

## Tool entry points

| Tool | Authoritative locations | Purpose |
|---|---|---|
| Claude Code | `.claude/` | Claude agents, rules, and skills. |
| Codex | `.codex/` and `.agents/skills/` | Codex role definitions and reusable skill entries. |
| Opencode | `AGENTS.md`, `.claude/skills/`, `.agents/skills/`, and `.opencode/` | Native `AGENTS.md` rules, skill discovery, and tool-specific commands/agents. |

- Do not maintain duplicate `AGENTS.md` copies under tool-specific directories.
- Do not mix role definitions between `.claude/agents/`, `.codex/agents/`, and `.opencode/agents/`.

## Source of truth

| Content | Authoritative location |
|---|---|
| Project-wide AI entry point | `AGENTS.md` |
| Codex role definitions | `.codex/agents/` |
| Shared rules | `.claude/rules/` |
| Task-specific skills | `.claude/skills/` and `.agents/skills/` |
| Opencode commands and agents | `.opencode/commands/` and `.opencode/agents/` |

Read the authoritative source instead of copying its content into this file.

## Skill conventions

- Keep each skill independently scoped and discoverable from its own `SKILL.md`.
- Keep `SKILL.md` and `agents/openai.yaml` as UTF-8 without BOM.

## Codex conventions

- Define Codex roles only in `.codex/agents/`.
- Do not duplicate role prompts, model choices, or long task procedures here.
- Use subagents, parallel execution, or delegation only when the user explicitly requests it.
- Codex does not auto-load `.claude/rules/`. The main session must read the rule files that apply to the task by explicit path before changing code (for example `.claude/rules/coding.md` plus the single language file selected by the imported project type (`go-coding.md`, `unity-coding.md`, or `dotnet-coding.md`) for code changes, and `.claude/rules/test-driven-change.md` for any code change); a role, if the project defines one, does the same.
- The template library ships no role agents; roles are project-private and live in `.codex/agents/`.
- Keep model-routing and provider configuration outside project-local role documentation unless the project explicitly owns that configuration.

## Opencode conventions

- Opencode loads `AGENTS.md` as its project entry point and natively discovers
  skills from `.claude/skills/` and `.agents/skills/`; do not create per-tool
  skill copies.
- Opencode does not auto-load `.claude/rules/` or `.claude/commands/`. Mount
  shared rules through `opencode.json` `instructions` (e.g. glob
  `.claude/rules/*.md`) and place Opencode-specific commands and agents under
  `.opencode/commands/` and `.opencode/agents/`.
- Invoke skills via Opencode's `skill` tool by name (e.g.
  `nexus-knowledge-retrieval`), not the `$name` Codex trigger.

## Token-optimized command output (RTK)

When RTK (`rtk`) is installed, use it to keep large command output out of the
context window. Claude Code rewrites commands through its `PreToolUse: Bash`
hook; Opencode runs PowerShell without that hook, so there the `rtk` call must
be explicit.

- Skim a large file with `rtk read -l aggressive <file>` (about 90% smaller) or
  cap it with `rtk read -m <lines> <file>`. Plain `rtk read` prints the file
  unchanged and saves nothing.
- Search with `rtk rg -n <pattern> <path>` for ripgrep features (`-t cs`,
  `--glob "*.go"`); `-n` keeps line numbers so the next step can target them.
  Plain `rtk grep` proxies to the system GNU grep, so those flags fail there.
  Both trim the output before it reaches the context.
- Use RTK to scan, then read only the needed lines with the built-in read tool
  (`offset`/`limit`). Do not dump whole files with `Get-Content` or
  `python -c "print(open(...).read())"`.
- RTK keeps filtered full output on disk (`tee`), so a trimmed result can be
  revisited without rerunning the command.

## Template synchronization

- When changing an AI configuration file in a project, first check whether Nexus `templates/` contains a file with the same relative path and name.
- Only when that matching template file exists and its copied project counterpart has changed must the equivalent change be synchronized back to the corresponding Nexus template file and verified for consistency.
- If no matching template file exists, treat the file as project-specific. Do not add it to public templates without first proposing it to the user and receiving approval.
- If Nexus cannot be accessed, the path mapping is unclear, or the files conflict, report the blocker explicitly; do not silently skip synchronization.
- Template synchronization does not authorize Git write or remote operations.

## Execution baseline

- Clarify ambiguous requirements and high-risk actions before changing files or external state.
- For in-repository code location, follow the `graphify` section below (written by
  `graphify <platform> install`). When the graphify MCP tools are connected, prefer them
  over the `graphify` CLI: the MCP server keeps the graph in memory (milliseconds per call),
  while every CLI call reloads `graph.json` (seconds on a large graph).
  Run `$nexus-knowledge-retrieval` only when a task needs cross-project entrypoints
  or relations. Nexus resolves the current Project and Project Group automatically;
  do not ask the user for `projectId`, `groupId`, or `scope`.
- When Nexus is used, start with the first relevant source, document or test in the
  returned directory. Follow more entries only as needed and verify facts in the files.
- At task close, check for newly verified cross-project relationships and use
  the retrieval skill's maintenance steps when the task authorizes the update.

## Test-Driven Change Baseline

- For every code-changing task, read and follow
  `.claude/rules/test-driven-change.md` before implementation.
- For observable behavior changes and defect fixes, decide the minimum
  behavior-based test before editing production code; run it red first when
  deterministic automation is practical.
- Do not add a test merely for coverage. Retain only tests with unique
  regression or contract value; extend, parameterize, merge, or remove
  duplicates deliberately.
- A non-contract logging, comment, formatting, or behavior-preserving rename
  change normally needs no new test, but must record no behavior change and
  run proportionate existing validation.
- Any other exception must record its reason, actual substitute validation, and
  a future test trigger when applicable.
- **Git safety constraint: do not autonomously perform Git write or remote operations.** Read-only inspection such as `git status`, `git diff`, `git log`, and `git show` is allowed. `git add`, `commit`, `push`, `pull`, `fetch`, `merge`, `rebase`, `reset`, `restore`, `checkout` / `switch`, `stash`, tag or branch creation/deletion, and any force option require the user's explicit authorization for that specific action. Approval for one action does not authorize subsequent staging, committing, or pushing.
- Do not claim a task is complete, fixed, or verified without fresh evidence from this task run.
- For bugs, reproduce and confirm the root cause before changing behavior; do not apply speculative fixes.
- When the code scope is unclear, locate the relevant symbols and call paths before reading or editing broadly.
- Before reading a large file, state why it is needed and read only the relevant sections when possible.

## graphify

The knowledge graph lives in graphify-out/ (god nodes, community structure, cross-file relationships).

When the user types `/graphify`, use the installed graphify skill first.

Rules:
- Before grep or reading source to locate code, run `graphify query "<question>"`. Use `graphify path "<A>" "<B>"` for relationships and `graphify explain "<concept>"` for a concept. Read raw files only for lines the graph already located. Put this rule in every subagent prompt that explores code.
- Read graphify-out/GRAPH_REPORT.md only for broad architecture review.
- Dirty graphify-out/ files are normal; they are not a reason to skip graphify.
- Git hooks rebuild the graph after commit, checkout, merge and rebase. Run `graphify update .` (incremental, a few seconds) only when you must query the graph about uncommitted changes, once per batch of edits and never after every edit.
