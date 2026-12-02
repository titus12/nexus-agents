---
name: nexus-knowledge-retrieval
description: Find ranked cross-project entrypoints and relations when a task needs them, and maintain verified cross-project relations when work concludes.
---

# Nexus Knowledge Directory

Run from the repository root when a task needs cross-project entrypoints or relations. In-repository code location follows the `graphify` section in `AGENTS.md` and does not require this helper first:

```text
node .agents/skills/nexus-knowledge-retrieval/find-knowledge.mjs --query "<task or question>"
```

The helper finds the imported Nexus project from the working directory and prints markdown: map hits (ranked entries with `path::symbol` targets), raw source hits, and the local root of each referenced project. A line starting with `↳ L<n>:` under a target is its declaration lifted from the source file (signature, field or type line); it is omitted when the symbol is not found, so a bare target still needs a read. Add `--json` only when a script needs the raw payload.

When the helper is run, its map hits are cross-project context. For in-repository code, use the `graphify` section in `AGENTS.md`:

1. Pick the highest ranked target that fits the task.
2. When the project has a graphify graph, pass the `path::symbol` target unchanged to graphify (`get_node`, `get_neighbors`, `affected`) to reach callers, callees and related nodes. For "who directly references, calls or implements it", use `affected` with `depth=1` or `get_neighbors`; `affected` defaults to depth 2 and then also lists indirect nodes, which must be labelled as indirect in the answer. On `Ambiguous`, retry with a listed node id. On an empty result, `No unique node match`, `No node matching` or `No affected nodes found`, do not conclude from it: use `Grep` once to verify.
3. Read the files the seeds and their graph neighborhood point to. The files you actually inspect are the evidence.

If there is no relevant result, use precise source search. If the repository has not been imported, report that the directory is unavailable and use local source search when possible.

## At task close

Before the final response, check whether this task verified a durable cross-project connection that would change where a future agent starts reading. Skip the step if no such connection changed. A matching route string alone is insufficient: confirm the service identity using a shared contract, deployment/configuration evidence, a direct project reference, or team confirmation.

1. Run the helper with `--list-global` before proposing a write. Use the existing relation ID when updating a route, symbol, alias or test pointer. Store the relation in one participating project, preferably the contract owner. Use the existing owning project for updates.
2. For a confirmed change within the task's write authorization, prepare a temporary JSON input and run the helper from the owning repository with `--record-global <json-file>`. Each relation has `feature` (a stable lowercase slug), `fromProject`, `toProject` (Nexus project IDs), `interface` (e.g. a method and route), `title`, optional `queries`, `targets` and `evidence`. Targets and evidence use `projectId`, repository-relative `path`, `kind`, optional `symbol` and short `purpose`. Supported kinds are source, test, requirement, implementation, acceptance, contract and document. Supply verified paths from both projects in targets and evidence.
3. Keep uncertain or unauthorized discoveries as brief candidates in the final response. When a limit is reached, identify any confirmed superseded relation for review. Remove a confirmed obsolete relation with `--remove-global <id>` when its removal is authorized. The service enforces three relations per originating feature and 100 per workspace.

Record the link and why to read each target. Conversation text, source excerpts, logs, credentials and temporary test parameters stay out of the directory. Do not bypass the service by editing its relation file directly. Changes are local repository files; normal Git authorization and review still apply.
