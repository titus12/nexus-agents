# Nexus 切换到 graphify 官方集成并移除 CodeGraph 实施文档

> 状态：已实施（2026-12-02）。实施记录与验证结果见 §9，未验证项见 §9.3。
> 输入：无独立需求文档。依据是本次在 `rtc-client-unity-webgl-sample` 的试点结果和 graphify 官方文档（https://github.com/Graphify-Labs/graphify）。
> 取代：`docs/2026-12-01-graphify-codegraph-simplification-requirements.md` 的 M2（graphify 与 CodeGraph 并存）、AC-02、AC-03、风险 R1 的缓解方式，以及 `docs/implementation/2026-12-01-graphify-codegraph-simplification-implementation.md` 的 T-06、D-08。其余 M1、M3–M6 不变。

## 1. 做什么，为什么

**核心命题：** 用 graphify 官方的助手集成（`graphify claude install` 的指引与 hook、`graphify hook install` 的自动重建）替代 Nexus 手写的“结构查询路由”规则，并移除 CodeGraph。

**为什么：**

- 官方设计里“怎么让模型用图”靠 PreToolUse hook 和写入 AGENTS.md/CLAUDE.md 的指引，不靠手写规则。Nexus 的 `structure-query-routing.md` 是在替代这套机制，且手写的分流表出现过规则重叠，导致带标识符的关系类问题被 Grep 抢走、graphify 被架空。
- graphify 的 MCP 工具名和说明由服务器自带，官方也建议 CLI 与 MCP 只选一条主路径。
- CodeGraph 与 graphify 并存时，规则只能写成“空了才核实”，覆盖不了 graphify 非空但不全的情况（旧文档 R1）。保留两套结构工具也增加了安装、迁移、状态展示和测试的成本。

## 2. 已验证的事实

### 2.1 试点（`rtc-client-unity-webgl-sample`，2026-12-02）

| 项 | 结果 |
|---|---|
| `graphify claude install` | 在 `AGENTS.md` 末尾追加 `## graphify` 段落；写入 `.claude/settings.json`：`PreToolUse`（`Bash\|Grep`、`Read\|Glob`）和 `SessionStart`（`compact`）三条 hook。该项目没有 `CLAUDE.md`，写入目标是 `AGENTS.md`。 |
| hook 生效 | 安装后同一会话内，Read 和 Bash 调用前出现 graphify 提示。 |
| hook 命令 | 含本机绝对路径（如 `C:/Users/Administrator/.local/bin/graphify.EXE hook-guard search`）。 |
| 官方段落内容 | 走 **CLI**：首次 grep/读源码前先 `graphify query "<问题>"`；改代码后 `graphify update .`；要求把此规则写进每个探索代码的子代理提示。 |
| `graphify hook install` | 在 `.git/hooks` 安装 `post-commit`、`post-checkout`、`post-merge`、`post-rewrite`，注册 merge driver，并**新建仓库根目录的 `.gitattributes`**（`graphify-out/graph.json merge=graphify`），该文件出现在 git 状态里。 |
| 移除 CodeGraph | 项目内 `.mcp.json`、`opencode.json`、`.claude/settings.local.json`、`.codex/config.toml` 的 CodeGraph 条目可直接删除，JSON 解析通过。`.codegraph/`（约 25MB）可重新生成。 |
| 备份 | 这些配置文件大多不进 git（`.claude/`、`.mcp.json`、`opencode.json`、`AGENTS.md`、`.codex/` 均被忽略或未跟踪），改动前必须先备份，迁移回滚同理。 |

### 2.2 官方文档要点

- 助手集成：`graphify <platform> install`；Claude Code 为 `graphify claude install`；Codex、OpenCode 分别有 `graphify codex install`、`graphify opencode install`（写入 AGENTS.md，OpenCode 另装插件）。
- hook：搜索类调用（Grep/Glob/Bash 搜索）、读源码前触发；严格模式（`--strict` 或 `GRAPHIFY_HOOK_STRICT=1`）下，第一次 Grep/Read 会被拒绝，直到最近 30 分钟内做过图查询；提示次数上限 `GRAPHIFY_HOOK_NUDGE_CAP`（默认 5）；图标记 `needs_update` 时不拒绝。
- 新鲜度：`graphify hook install`（提交与切分支时重建）、`graphify watch`、`graphify update .`。
- 卸载：`graphify claude uninstall`、`graphify hook uninstall`、`graphify uninstall`。
- 不要把 CLI 和 MCP 两套说明同时抄进 AGENTS.md。

### 2.3 Nexus 现状（CodeGraph 引用清单）

约 36 个非文档文件、14 个文档文件。按层归类：

| 层 | 位置 | 作用 |
|---|---|---|
| 模板 | `templates/.claude/rules/structure-query-routing.md`、`templates/AGENTS.md`、`templates/.claude/rules/01-communication.md`、`templates/.claude/rules/knowledge-retrieval.md`、`templates/.agents/skills/nexus-knowledge-retrieval/SKILL.md` 和 `find-knowledge.mjs`、`templates/opencode.json`、`templates/KnowledgeBase/Setting.yaml`（`codeGraph:` 段）、`templates/.agents/skills/kb-*` | 规则、MCP 配置、设置项 |
| 模板初始化 | `internal/catalog/template_initializer.go`（codex 的 CodeGraph 管理块、opencode/`.mcp.json` 注册、`.gitignore` 里的 `.codegraph/`、受管文件列表里的路由规则） | 向项目写配置 |
| 基础设施 | `internal/catalog/infrastructure.go`（`EnsureCodeGraph`、安装/升级/检查命令、条目 `codegraph`） | 安装和初始化 |
| 同步 | `internal/knowledgesync/codegraph.go`（`CodeGraphClient`：`Summary`、`Impact`）、`service.go`、`status.go`（`KnowledgeCodeGraphStatus`）、`profile.go`（`CodeGraphSettings`） | 影响分析客户端与状态；`Impact`/`Summary` 在非测试代码中未见调用方，实施时需复核 |
| 迁移 | `internal/migration/migrate.go`（`EnsureCodeGraph` 步骤）、`preflight.go`（`codegraph --version`）、`rollback.go`（回滚时删除 `.codegraph`） | 老项目一键迁移 |
| 接口 | `internal/httpapi/server.go`（`POST /api/projects/{id}/codegraph/ensure`） | 前端调用 |
| 前端 | `web/src/App.vue`（导入流程、知识库页统计卡、迁移面板标题）、`types.ts`、`api.ts`、`styles.css` | 展示与流程 |
| 其他 | `internal/wikicompiler/instructions.go`（“CodeGraph facts”）、`README.md`、`openwiki/domains/*` | 文案 |
| 测试 | `server_test.go`（40 处）、`template_initializer_test.go`、`migrate_test.go`、`infrastructure_custom_test.go`、`codegraph_test.go`、`find_client_test.go`、`web/tests/*` | 需随改动同步 |

当前 graphify 在 Nexus 里的接入方式：MCP 配置块（codex、opencode、`.mcp.json`）、`.graphifyignore`、`knowledgesync/graphify.go`（`graphify update` 刷新）、迁移里的首次建图、按提交 HEAD 轮询刷新（旧文档 D-05，不装 git 钩子）。**官方 hook 和 AGENTS.md 指引目前没有任何一处由 Nexus 写入。**

## 3. 决策

### 3.1 已确认

| 编号 | 决定 |
|---|---|
| K-1 | 不启用严格模式。 |
| K-2 | 整份删除 `structure-query-routing.md`，不保留项目事实说明。 |
| K-3 | 移除 CodeGraph 配置，并删除 `.codegraph/` 索引目录（本项目试点中）。 |

K-2 的后果：此前规则里的项目事实（如 `RTMClient` 同名类被图谱合并、`PackageCache` 索引范围、Unity 场景/prefab 引用盲区）不再由 Nexus 模板承载，由各项目自行决定是否另写。

### 3.2 其余决策（2026-12-02 已确认）

| 编号 | 决定 | 依据 |
|---|---|---|
| D-1 | **保留 graphify MCP 配置**（codex、opencode、`.mcp.json`、`.claude/settings.local.json` 的启用项），作为主查询路径。此前“删除”的决定作废。 | 见 §3.3。 |
| D-2 | **同时安装** Claude Code、Codex、OpenCode 三个官方集成。 | 三者都写同一个 AGENTS.md `## graphify` 段落；安装是“替换或追加”，实测重复安装不产生第二个段落。 |
| D-3 | **迁移时自动删除 `.codegraph/`**。 | 该目录可重新生成，且已被 `.gitignore` 忽略。 |
| D-4 | 保留 HEAD 轮询刷新作为兜底；检测到官方 git hook 已安装时跳过轮询触发的 `graphify update`。 | 避免同一提交触发两次建图。 |
| D-5 | `.gitattributes` 由迁移自动写入，并在迁移结果里明确列出，是否提交由用户决定。 | 官方 `hook install` 的固有产物。 |
| D-6 | 引入 `migration.version=2`：已迁移项目升级时清理 CodeGraph 残留、安装官方集成（graphify MCP 保留）。 | 版本 1 项目需要一次升级路径。 |

**D-7（已按 B 处理）：**

| 编号 | 问题 | 选项 |
|---|---|---|
| D-7 | 官方段落只引导 CLI，而 MCP 才是更快的路径，模型会被引导去用慢的那条。怎么对齐？ | A：不处理，接受官方文字，模型可能走 CLI。B：Nexus 在官方段落之外加一小段项目自有说明，“优先用 graphify MCP 工具，CLI 仅在 MCP 不可用时使用”，不改官方段落（重装会覆盖）。C：先确认 graphify 是否提供 MCP 版的 always-on 说明，再定。 |

采用 B（2026-12-02 实施）：`templates/AGENTS.md` 的 Execution baseline 里加一句项目自有说明——graphify MCP 工具已连接时优先使用，MCP 把图留在内存里（毫秒级），CLI 每次调用都要重新加载 `graph.json`（大图要几秒）。这句话在官方 `## graphify` 段落之外，重装官方集成不会覆盖它。严格模式仍关闭（K-1）；若将来开启，需要先解决 MCP 查询不写“已定向”时间戳的问题。

### 3.3 D-1 的依据：为什么保留 MCP

实测对比（用户提供，同一份 29.1 MB `graph.json`）：

| 项 | CLI（`graphify ...`） | MCP（`graphify-mcp`） |
|---|---|---|
| 进程模型 | 每次调用起一个进程，读盘加载整张图 | 常驻服务，图驻留内存 |
| 单次延迟 | 2.4–2.9 s（仅 `--version` 为 559 ms，其余是加载图） | 5–49 ms（`affected` 约 11 ms） |
| 返回内容 | `affected` → 984 字符 / 6 条 | 完全相同，逐字节一致 |

同样的结果，MCP 快约两个数量级；图越大，差距越明显。一个会话里的结构查询越多，CLI 的累计等待越长。

此前曾以“MCP 对官方机制冗余”为由决定删除，该判断只比较了功能覆盖和 hook 机制，没有比较延迟，已作废。其中仍然成立、需要正视的事实：

1. 官方 AGENTS.md 段落只引导 CLI（`graphify query`、`path`、`explain`、`section`、`update`），不提 MCP 工具。
2. 官方 hook 判断“最近已定向”靠 `graphify-out/cache/last_query_stamp`，只由 CLI 的 `query`、`path`、`explain`、`section` 写入（`cli.py` 的 `_touch_query_stamp` 共 4 处调用）；MCP 服务器不写。因此**若将来启用严格模式（当前为关，K-1），通过 MCP 查询不会被算作定向**，仍会被拒绝第一次 Grep/Read。
3. 官方文档建议 CLI 与 MCP 只选一条主路径，不要两套说明同时写进 AGENTS.md。

这三点构成“官方指引走 CLI，而我们要用 MCP”的错位，见待确认项 D-7。

更正：MCP 工具在 Claude Code 中是延迟加载，但 `ToolSearch` 每个会话加载一次，不是每次查询都要。

### 3.4 已在试点项目验证（2026-12-02）

- 已安装 Codex、OpenCode 的官方集成；graphify MCP 曾被移除，随 D-1 修订后已恢复。
- `graphify codex install` 写入 `.codex/hooks.json`，其 PreToolUse hook 是官方标注的刻意空操作（Codex Desktop 不接受 PreToolUse 的附加上下文），指引靠 AGENTS.md 提供。
- `graphify opencode install` 写入 `.opencode/plugins/graphify.js`（`tool.execute.before` 插件）。
- 两者都是项目内写入，不触碰用户全局目录。AGENTS.md 里仍只有 1 个 `## graphify` 段落。

## 4. 任务

任务按依赖顺序排列。每个任务给出范围、测试决定和验收。测试决定遵循 Nexus 现有的 `test-driven-change` 约定：行为变化先测后改，纯删除类用现有测试回归。

### T-01 模板：移除路由规则与 CodeGraph 引用

- 范围：
  - 删除 `templates/.claude/rules/structure-query-routing.md`。
  - 同步修改 `templates/AGENTS.md`、`templates/.claude/rules/01-communication.md`、`templates/.claude/rules/knowledge-retrieval.md`、`templates/.agents/skills/nexus-knowledge-retrieval/SKILL.md`、`find-knowledge.mjs` 第 188 行附近的提示，使其指向 AGENTS.md 的 graphify 段落，不再提 CodeGraph 和路由文件。
  - `templates/opencode.json` 去掉 codegraph 条目，保留 graphify MCP 条目（D-1）。
  - `templates/KnowledgeBase/Setting.yaml` 去掉 `codeGraph:` 段。
  - `templates/.agents/skills/kb-*` 里“可用时用 CodeGraph”的表述改为 graphify 或源码。
- 不放进模板：graphify 官方段落。它是 `graphify claude install` 的生成物，由 T-03 在项目内生成，避免 Nexus 复制一份后与 graphify 升级漂移。
- 测试决定：extend `template_initializer_test.go` 中受管文件列表和模板内容的断言；exception：纯文案不新增测试。
- 验收：模板目录 `grep -ri codegraph` 无命中；`grep -r structure-query-routing` 无命中。

### T-02 模板初始化：停止写入 CodeGraph，清理残留

- 范围：`internal/catalog/template_initializer.go`。
  - 删除 `nexusCodeGraphMCPBlock`、`codexCodeGraphBegin/End`、opencode 和 `.mcp.json` 里的 codegraph 注册、`.gitignore` 里的 `.codegraph/`、受管文件列表里的 `structure-query-routing.md`。graphify MCP 块、`.graphifyignore`、`graphify-out/` 的忽略项保留（D-1）。
  - 对已有项目：只移除 Nexus 自己写入的 CodeGraph 条目：codex 受管块；opencode `mcp.codegraph` 和 `.mcp.json` 的 codegraph 条目仅在命令与 Nexus 默认定义一致时删除，用户自定义的保留。graphify 条目不动。`.claude/settings.local.json` 由 Claude Code 自己写入，Nexus 不管理，不处理。旧的 `structure-query-routing.md` 不由模板初始化删除，而由迁移（T-04）按首行标题判断后移除。
  - `.mcp.json` 不是合法 JSON 时保持现有行为（不覆盖，给出原因）。
- 测试决定：new/extend。行为变化：写入不含 CodeGraph；清理旧项目残留；非法 JSON 不被覆盖。
- 验收：对一个带旧配置的夹具项目应用后，四处配置不含 `codegraph`，graphify 条目保留，其余用户自有条目不动。

### T-03 新增 graphify 官方集成安装

- 范围：新增“安装官方集成”能力，由模板初始化和迁移共用。
  - `graphify claude install`、`graphify codex install`、`graphify opencode install`（D-2）。三者共用 AGENTS.md 的同一段，安装本身是“替换或追加”，不会产生重复段落；各自额外写入 `.claude/settings.json`、`.codex/hooks.json`、`.opencode/plugins/graphify.js`。
  - `graphify hook install`（D-4、D-5），会新建 `.gitattributes`。
  - 幂等：已安装时识别（`graphify hook status`、检查 `.claude/settings.json` 与 AGENTS.md 段落），不重复写。
  - 不拼接 hook 命令：hook 里的 graphify 绝对路径由 graphify 自己生成，Nexus 不复制。
  - 未安装 graphify 时按现有 `graphifyInstallReason` 给出明确失败原因，不留半成品。
  - 默认不启用严格模式（K-1），不设置 `GRAPHIFY_HOOK_STRICT`。
- 测试决定：new。用可注入的命令执行器（已有 `GraphifyCommandRunner` 模式）验证调用序列、幂等和失败路径；不依赖真实 graphify 或网络。
- 验收：第二次执行不产生新的写入；graphify 缺失时返回明确原因且不修改项目。

### T-04 迁移：移除 CodeGraph 步骤，加入官方集成与回滚

- 范围：`internal/migration/`。
  - `migrate.go`：删除 `EnsureCodeGraph` 步骤，增加“安装官方集成”步骤（调用 T-03）。
  - `preflight.go`：去掉 `codegraph --version` 检查项。
  - `rollback.go`：快照与回滚要覆盖官方集成会写的内容：`AGENTS.md`、`.claude/settings.json`、`.codex/hooks.json`、`.opencode/plugins/graphify.js`、`.gitattributes`、`.git/hooks/post-commit|post-checkout|post-merge|post-rewrite`，以及 merge driver 的 git 配置。失败时用对应的 `uninstall` 命令加快照恢复，保证“任一步失败不留半成品”。
  - `.codegraph/` 的删除（D-3）放在**所有其他步骤成功之后、写入迁移标记之前或之后的最后一步**。回滚逻辑不再重建它，也不再因它存在与否而删除它（现有 `CodeGraphExisted` 逻辑一并移除）。删除失败只记录警告，不让迁移整体失败。
  - 版本：`migration.version` 升到 2（D-6）；版本 1 的项目重新迁移时执行 CodeGraph 残留清理和官方集成安装。
  - `profile.CodeGraph.Enabled = true` 两处赋值删除。
- 测试决定：extend `migrate_test.go`。覆盖：新项目、版本 1 项目升级、官方集成安装失败后的回滚、已迁移项目幂等。
- 验收：失败注入后，AGENTS.md、`.claude/settings.json`、`.gitattributes`、git hooks 都回到迁移前状态。

### T-05 刷新：与官方 git hook 共存

- 范围：`internal/knowledgesync/graphify.go` 的提交后刷新任务（D-4）。检测到官方 git hook 已安装时跳过轮询触发的 `graphify update`；未安装时保持现状。
- 注意：现有 `graphifyRefreshRunning` 互斥只在 Nexus 进程内有效，管不到 git hook 拉起的 `graphify update` 进程。需要确认并发写 `graph.json` 的行为，必要时轮询刷新检测到 hook 已装就不再触发。
- 测试决定：new。用可注入的 hook 状态检测验证两种分支。
- 验收：官方 hook 已装的项目，一次提交只触发一次建图。

### T-06 后端：删除 CodeGraph 基础设施与接口

- 范围：
  - 删除 `internal/knowledgesync/codegraph.go` 及 `codegraph_test.go`。实施前先复核：`CodeGraphClient.Impact`、`Summary` 在非测试代码中是否确实无调用方。
  - `service.go`、`status.go`、`profile.go`：去掉 `CodeGraph` 字段、`KnowledgeCodeGraphStatus`、`CodeGraphSettings`。`ParseProfile` 对旧 `Setting.yaml` 里的 `codeGraph:` 键按未知键忽略并产生告警，不得报错（沿用旧文档 T-02 的机制）。
  - `internal/catalog/infrastructure.go`：删除 `EnsureCodeGraph`、`CodeGraphSetup`、`codegraph` 条目及其安装/升级/检查命令。
  - `internal/httpapi/server.go`：删除 `POST /api/projects/{id}/codegraph/ensure` 路由。
  - `wikicompiler/instructions.go`：去掉“CodeGraph facts”表述。
- 接口兼容：这是一个接口移除，前端 T-07 同步移除调用；旧版前端对该接口会得到 404，需在发布说明里写明前后端同版本发布。
- 测试决定：extend 受影响的现有测试（`server_test.go`、`infrastructure_custom_test.go`、`find_client_test.go` 等）；新增一条旧 `Setting.yaml` 含 `codeGraph:` 仍可读的回归。
- 验收：`go build ./...`、`go vet ./...`、`go test ./...` 通过；`grep -ri codegraph internal` 无命中（测试夹具里的旧配置样例除外，需注明）。

### T-07 前端：去掉 CodeGraph 流程与展示

- 范围：`web/src/App.vue`（导入流程的 `ensureProjectCodeGraph`、进度文案、知识库页统计卡与状态行、“迁移到 graphify + CodeGraph”标题、导入抽屉里的 `.codegraph/` 标签）、`types.ts`、`api.ts`、`styles.css`、`web/tests/*`。
- 文案改为“graphify 官方集成”，迁移结果里要列出本次写入的文件（含 `.gitattributes`）。
- 测试决定：extend `web/tests/import-project-initialization.test.mjs`、`card-style-parity.test.mjs`。
- 验收：前端构建和测试通过；导入流程不再出现 CodeGraph 步骤。

### T-08 文档

- `README.md`、`openwiki/domains/*` 去掉 CodeGraph 并说明新的集成方式。
- 旧需求与旧实施文档不改正文，在文首加一句“M2 已被本文取代”。

## 5. 顺序与依赖

```text
T-01 → T-02 → T-03 → T-04 → T-05
                    ↘ T-06 → T-07
T-08 最后
```

- T-01、T-02 先做，保证新项目生成的配置正确。
- T-03 是 T-04 的前提。
- T-06 与 T-04 可并行，但 T-06 删除接口前必须先有 T-07 的前端改动或同版本发布。
- 每个任务单独可验证，不要一次提交全部。

## 6. 验证计划

1. 单元与集成：`go test ./...`，`web` 下的测试和构建。不运行的命令不报告为通过。
2. 新项目：用夹具项目走一遍模板初始化，核对生成的配置不含 CodeGraph，且官方集成已安装。
3. 老项目升级：用一个 `migration.version=1` 且带 CodeGraph 配置的夹具项目升级到 2；再对同一项目注入“官方集成安装失败”，确认回滚到升级前状态。
4. 回归：`rtc-client-unity-webgl-sample` 作为已完成的试点项目，核对用 Nexus 生成/迁移后的结果与手工试点一致。
5. 手工：在真实项目里提交一次代码，确认图只重建一次（T-05）。

## 7. 风险

| 风险 | 缓解 |
|---|---|
| 官方 hook 里是本机绝对路径，跨机器不通用 | 安装在每台机器上由 graphify 自己生成，Nexus 不复制、不入模板；`.claude/settings.json` 默认不进 git。 |
| hook 与全局的 `rtk hook claude` 叠加，Bash/Read 前多次提示 | 默认不开严格模式（K-1）；观察后再决定。 |
| 官方段落与项目已有 AGENTS.md 冲突或重复 | T-03 幂等检测；D-2 先不装 Codex/OpenCode 的版本。 |
| 迁移失败留下半成品（hook、`.gitattributes`、AGENTS.md 段落） | T-04 的快照与回滚覆盖这些文件，并有失败注入测试。 |
| 删除 CodeGraph 后丢失其核对能力 | graphify 非空但不全（旧 R1）时，只能靠文本搜索交叉核对；官方指引里没有这一条，是已知的能力下降，需在发布说明里写明。 |
| 前后端接口移除的发布顺序 | 同版本发布；旧前端调用已删除接口会得到 404。 |
| 迁移自动删除 `.codegraph/` 不可撤销 | D-3 已确认；放在迁移最后一步，且仅在其余步骤全部成功后执行；删除失败只告警。 |
| 三个平台的 hook 都写入本机绝对路径（`.claude/settings.json`、`.codex/hooks.json`） | 这些文件为本机生成物，不入模板、不依赖跨机器复用；换机器需重新运行迁移或安装。 |
| 官方指引与 hook 以 CLI 为准，而 Nexus 保留 MCP 为主路径，指引错位 | 见 D-7；严格模式保持关闭（K-1）。若将来要开严格模式，需先解决 MCP 查询不写定向时间戳的问题。 |

## 8. 不在本期范围

- 严格模式默认开启（K-1）。
- 项目事实（同名类合并、Unity 引用盲区等）的统一承载位置。

## 9. 实施记录（2026-12-02）

### 9.1 与计划的差异

- **旧路由规则的处理。** 模板初始化不删除项目里已有的 `structure-query-routing.md`（初始化没有“删除”动作）。迁移新增步骤 `retired-routing-rule`：仅当首行为 `# 结构查询路由`（Nexus 模板的标题）时才删除；项目自有或改过标题的规则保留，并在步骤详情里提示自行更新。
- **回滚快照。** 除 §T-04 列出的文件外，还包含 `CLAUDE.md`、`.claude/CLAUDE.md`、`.claude/AGENTS.md`、`.claude/settings.json.graphify-bak`、`.codex/hooks.json.graphify-bak`（graphify 改写已有 settings 时留下的备份）和旧路由规则。graphify 0.9.123 实测：项目已有 `CLAUDE.md` 或 `.claude/CLAUDE.md` 时，`claude install` 写该文件，`AGENTS.md` 只是没有它们时的回退目标。git hook 与合并驱动用 `graphify hook uninstall` 撤销，且仅当迁移前没装过 hook 时才撤销。恢复时先卸载 hook，再按快照还原文件。
- **导入接口的半成品保护。** `POST /api/projects/{id}/graphify/integration` 改用 `InstallIntegrationWithRollback`：安装前按上一条的文件清单快照，任一安装器失败就用同一套还原逻辑恢复，并返回 502。安装前已存在的 hook 不会被卸载。非 git 目录下 `hook install` 失败时，前面三个安装器写入的文件会被撤销。
- **“已迁移”的含义。** `migrated` 改为 `migration.version >= 2` 且图存在；`ValidateProfile` 允许 0–2。版本 1 的项目会显示迁移面板，走原地升级。
- **新接口。** `POST /api/projects/{id}/graphify/integration`（返回 `MigrateResult`），导入流程用它取代 `ensureProjectCodeGraph`。`/api/projects/{id}/codegraph/ensure` 和 `/api/infrastructure/codegraph/{check,update}` 已移除，返回 404。基础设施页不再有 CodeGraph 条目。
- **T-05 判定方式。** `knowledgesync.GraphifyGitHooksInstalled` 读取 `.git/hooks/post-commit` 里的 graphify 标记。`.git` 是文件（worktree）时判为未安装，此时 Nexus 的轮询刷新照常运行。
- **`.claude/settings.local.json`。** 文档此前写成要清理，这是错的：该文件由 Claude Code 自己写入，Nexus 不管理，已在 T-02 更正。
- **OpenWiki 生成页。** `openwiki/domains/*.md` 里仍提到 CodeGraph。按仓库 `AGENTS.md` 约定不手改生成页，等重新生成。
- **原 `Setting.yaml` 的 `codeGraph:` 段。** 模板和 `Profile` 都不再有它；旧项目里残留的该段读取时只产生“忽略了未知配置项”告警，下次保存时消失。

### 9.2 验证（本次实际运行）

| 命令 | 结果 |
|---|---|
| `go build ./...` | 通过 |
| `go vet ./...` | 无问题 |
| `go test ./... -count=1` | 481 条通过，17 个包 |
| `gofmt -l`（本次改动或新增的 Go 文件） | 无输出 |
| `web`：`node --test tests/*.test.mjs` 与 `npm run test:unit` | 17 条通过 |
| `web`：`vue-tsc -b` | 无报错 |
| `web`：`npm run build`（`vue-tsc -b && vite build`） | 通过，`web/dist` 已重新生成，bundle 不再包含 `codegraph/ensure` |
| `python scripts/verify_template_catalog.py` | `OK: template catalog verified`（先发现脚本仍要求已移除的 `enabled: true` 令牌，已更正） |

测试决定（按 Nexus 的先测后改）：

- 新增：`template_initializer_codegraph_retired_test.go`（清理 Nexus 写入的 CodeGraph 配置、保留用户自定义条目）、`profile_codegraph_retired_test.go`、`graphify_githook_test.go`、`server_graphify_integration_test.go`；迁移测试按官方集成重写，并让假的 graphify 复现真实的文件副作用（包括“已有 `CLAUDE.md` 时写 `CLAUDE.md`”），回滚测试因此能观察到文件和 hook 的真实还原。导入接口补了“中间安装器失败”和“hook 安装失败”两个回滚用例。
- 观察到红灯再改实现：T-02 模板初始化（9 条失败）、`profile` 与 `migration.version`（2 条）、T-05 git hook 跳过（1 条）、前端源码断言（失败后改）。
- 路径：HTTP 接口测试因旧接口被移除先编译失败，再补实现。

### 9.3 未验证

- **没有用真实的 graphify 跑过迁移。** 迁移测试用假的 `Runner` 复现文件副作用；`graphify hook uninstall` 对真实 `.git/config` 合并驱动和 `.gitattributes` 的回滚，需要在真实仓库演练一次。
- **迁移测试没有在旧实现上单独观察到红灯。** 迁移测试与实现是一起写的。其余任务按上表观察到红灯。
- `.codegraph/` 删除失败（`RemoveAll` 出错）的分支没有自动化测试。
- 没有启动服务做前端手工点击验证，前端只有源码断言测试和类型检查。
- 没有运行 Python 套件 `python cmd/run_tests.py`。
- Codex、OpenCode 的官方 hook 只验证了“安装命令被执行、文件被写入”，没有在这两个助手里验证 hook 是否真的触发。

## 10. 后续修复：首次建图超时（2026-12-02）

真实迁移暴露了一个问题：`rtc-integration-unity-client` 点击迁移后报

```text
graphify update: exit status 1: [graphify] WARNING: PDF text extraction skipped ... 6849 file(s) not classified ...
```

现象看起来像 graphify 自身失败，实际是**首次建图超时**：

- `MigratorOptions.GraphBuildLimit` 默认只有 180 秒，而这个 Unity 工程实测 `graphify update .` 需要 5 分 36 秒（4105 个源码文件、约 10 万节点）。
- 超时后进程被结束；在 Windows 上这表现为普通的 `exit status 1`。
- 报错只保留了输出的**前** 300 个字符，也就是 graphify 的警告和进度，真正原因（超时）和最后一行错误都看不到。

修复：

- 默认上限提高到 30 分钟，并支持 `NEXUS_GRAPH_BUILD_LIMIT`（Go duration，如 `45m`）按仓库规模调整。
- `buildGraph` 通过 `buildContext.Err()` 识别超时，错误文案改为 `graphify update timed out after <limit> (raise NEXUS_GRAPH_BUILD_LIMIT for large repositories)`。
- 命令失败时保留输出的**尾部**（`boundedOutputTail`，按 rune 截断），因为失败原因总在最后；`boundedText` 同时改为按 rune 截断，避免中文被切成半个字符。
- 新增 `TestGraphBuildTimeoutIsReportedAsTimeout`、`TestGraphBuildFailureKeepsOutputTail`、`TestBoundedTextKeepsWholeRunes`、`TestBoundedOutputTailKeepsFailureAtTheEnd`、`TestGraphBuildLimitFromEnv`。

复现结论：同一工程预热后可直接跑通，`graphify-out/graph.json` 约 173 MB；提高上限后迁移不再被 3 分钟截断。运行中的 Nexus 需要重启才能加载新上限。

## 11. 领域数量不再设上限（2026-12-03）

旧实现把领域数写死为 12（`maxPlannedDomains`）：导航计划超过 12 个直接报错，模块化计划超过 12 个静默截断，提示词也只允许 `1–12` / `3–12`。大仓库本来就可能有更多独立能力，这个上限会把它们硬合并或直接干掉。

修复：

- 删除 `maxPlannedDomains`；`parseNavigationPlan` 只拒绝空计划，`parseDomainPlan` 不再截断。
- 两处规划提示改为“按证据列出每个独立能力，不设固定数量，也不要为凑数拆分或合并领域”。
- `navigationContractVersion` 升到 `navigation-v4`，避免复用旧上限下生成的计划缓存。
- 新增 `TestNavigationPlanAcceptsEveryVerifiedCapability`、`TestParseDomainPlanKeepsEveryDomain`、`TestNavigationPlanInstructionsDoNotCapDomainCount`、`TestPlanPromptDoesNotCapDomainCount`。

仍保留的两个限制与领域数无关：每个领域最多 12 条计划路径（`maxPlanPathsPerDomain`），每个领域最多 8 个地图条目（`DefaultEntryCap`）。领域数不设上限后，每个领域仍是一次独立的 OpenWiki 调用，大仓库的生成耗时和模型调用量会随领域数线性增长。
