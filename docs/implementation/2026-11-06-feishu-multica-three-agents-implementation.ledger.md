# Feishu MultiCA 三 Agent 实施文档决策台账

## 输入与输出

- 需求输入：`docs/2026-11-06-feishu-multica-three-agents-requirements.md`
- 需求状态：待确认。需求文件可读；未修改。
- 实施文档目标：`docs/implementation/2026-11-06-feishu-multica-three-agents-implementation.md`
- 输出目录此前不存在；此前没有对应实施文档或台账。
- 当前处理：步骤 0 已完成；Q-01、Q-02 已答并完成 MultiCA 核对。三 Agent 的 System Prompt 已按用户确认的设计写入并重新加载核验；Skill 绑定保持原样。Q-03 至 Q-05 仍会改变实施任务边界，实施文档任务卡暂缓。

## 代码基线

- 分支：`0.2/develop`
- HEAD：`b7bbae8c3a83e5380a4a4a36d2d4cd9b609dd170`
- 工作区在开始时已有大量未提交修改和删除，包含 `README.md`、`docs/multi/README.md`、`cmd/orchestrator/`、`cmd/nexus-agents/`、`templates/` 等。后续证据以当前工作区为准，并标注其未提交状态；不恢复或改写这些变更。

## 主任务清单

- M1：三 Agent 职责与 Skill 对应 — 未展开
- M2：飞书话题中的自由对话 — 未展开
- M3：本地项目与任务产物 — 未展开
- M4：执行反馈与异常处理 — 未展开

## 调研事实

- 仓库文档将 MultiCA agent 派发标为退役，并称运行角色提示包、阶段 Skill、Agent 指令文件及需求 runner 已移除或禁用；目录只保留历史材料。[代码 `docs/multi/README.md:5-11`]
- 仓库 README 同样把中书省/门下省派发、提示词同步和需求工作流标为退役。[代码 `README.md:255-257`]
- OpenWiki 描述 Nexus 当前主进程与 HTTP/API、Codex 路由、知识服务边界；工作流说明将 Agent 执行归于外部客户端或模板，未给出当前 MultiCA Agent 注册/技能挂载的仓库落点。[代码 `openwiki/architecture/overview.md:10`；代码 `openwiki/workflows/request-and-run-lifecycle.md:28`]
- MultiCA 用户侧列表中的三个 Agent 为 `Analyst-claude-v4`（ID `71dce355-1ede-4a56-9969-9be4420d5fbc`）、`Critic-codex-luna`（ID `1a9139c5-be70-4a3b-a943-a3ff8b27b880`）、`Solver-opencode-v4`（ID `4d0e9fab-769f-4b0f-a8a3-57a170c477eb`）；当前 Skills 映射已记录在 Q-02。
- 三个 Agent 的 System Prompt 内容相同，标题为 `Shared Nexus review agent instructions`，仍包含旧 `requirements-v1`/`REQ_*`/`MENXIA_*` 阶段、JSON 协议、orchestrator 审批与结果文件协议。这与自由对话、按用户选择单独工作的角色目标冲突。[MultiCA 当前 System Prompt，三个 Agent 的 instructions 页面]
- 用户审阅后确认新提示词设计；三个 Agent 已分别写入共同协作规则和职责段，并重新加载比较字段内容一致。三份都不再包含旧阶段/JSON 协议标记；没有改动 Skill、Agent 描述或开场建议。
- 推论：需求所指的“现有 MultiCA 环境”可能位于本仓库之外；目标配置仓库、注册方式及本次交付边界尚无证据。[推断]
- 需求明确的四个主任务：M1、M2、M3、M4；验收 AC-01 至 AC-10 均标记为 `[长期·人工]`。
- 需求侧待确认点包括话题间历史共享范围、项目指定规则和中断恢复边界。[需求 `docs/2026-11-06-feishu-multica-three-agents-requirements.md:30,65,68`]

## 待答问题

| 编号 | 类型 | 关联需求 | 问题 | 影响任务 | 状态 |
|---|---|---|---|---|---|
| Q-01 | 划分分叉/需求冲突 | 约束、M1-M4 | 当前仓库把 MultiCA 派发标为退役。现有 MultiCA 与三个 Agent 的注册、Skill 挂载配置实际存放在哪里？本次交付要改仓库文件、外部配置，还是只提供仓库产物和外部操作说明？ | M1-M4 的改动位置、联调任务和外部依赖 | 已答：三个目标 Agent 已注册在用户的 MultiCA；用户已手动绑定 Skill，源目录为 `C:\Users\Administrator\.codex\skills`。本次提示词编辑目标是这些现有 Agent。 |
| Q-02 | 划分分叉/需求侧问题 | AC-01、约束 | 需求中的 `requirements-docs`、`implementation-docs` 是目标运行环境的精确 Skill ID 吗？当前会话可用名称是 `requirements-doc`、`implementation-doc`、`implementation-review`；请给出目标 MultiCA 环境中应绑定的精确名称及可核验位置/版本。 | M1 的 Skill 映射、缺失处理与集成验收 | 已答并核对：`Analyst-claude-v4` 绑定 `requirements-doc`、`implementation-doc`；`Critic-codex-luna` 绑定 `implementation-review`；`Solver-opencode-v4` 当前显示 0 个 Skill，施工角色无专用 Skill 与需求一致。 |
| Q-03 | 划分分叉/需求侧问题 | AC-06、AC-07 | 项目如何绑定：每次执行都必须重新给路径，还是同一话题内沿用已明确项目、只在切换时显式确认？新话题是否绝不继承旧话题的项目上下文？ | M2/M3 的项目上下文、确认流程和用例拆分 | 已向用户提问，待答 |
| Q-04 | 划分分叉/需求侧问题 | 范围与非目标、AC-04 | 是否确认本次不做跨话题自动共享聊天历史或长期记忆；需要旧结论时由用户提供或指定读取已有产物？若要共享，需说明共享哪些内容及触发方式。 | M2 是否只做话题隔离，或需增加共享记忆/读取任务 | 已向用户提问，待答 |
| Q-05 | 划分分叉/需求侧问题 | AC-10 | 中断后采用哪种恢复边界：只报告已知状态和可用产物、等待用户指令；还是仅在持久化证据证明安全续点时恢复？无论哪种，缺执行证据时不重做已产生副作用的操作。 | M4 的恢复任务、状态记录和验收拆分 | 已向用户提问，待答 |

## 当前决定

- 未收到答复前，不把项目绑定方式、跨话题记忆范围或自动恢复行为写成实现事实或默认假设。
- MultiCA 提示词写入已完成；本次没有更改 Skill 绑定、Agent 描述或开场建议。
- 需求所说的群主消息转入话题后初始指令可能丢失，将在 M2 调研中核验；需求已要求使用说明和验收覆盖该入口边界。[需求 `docs/2026-11-06-feishu-multica-three-agents-requirements.md:74`]
- 需求源文件和 Codex 全局配置保持未修改。
