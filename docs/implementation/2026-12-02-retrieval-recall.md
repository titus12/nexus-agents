# 知识检索：地图 → graphify 交接与短中文词召回

日期：2026-12-02　样例：`rtc-client-unity-webgl-sample`（9 域 / 53 条目 / 129 targets）

## 要解决的问题

agent 接到用业务语言描述的任务后，要用尽量少的 token 和轮次找到正确的代码入口。分工如下：

| 环节 | 职责 |
|---|---|
| OpenWiki 地图 | 把意图（中文、任务描述）翻译成种子 `path::symbol` |
| graphify | 从种子做结构展开（调用方、相关节点、影响面） |
| agent | 把两者接起来，读代码，做判断 |

系统召回 = P(地图给出正确种子) × P(种子能唯一解析为 graphify 节点) × P(邻域覆盖所需代码)。

## 证据（本机会话记录，只读）

- **agent 查询是空格分隔的中英关键词袋**：`RTC SDK 接口 版本`、`模拟器测试接口 simulator test`、`ChatRTMTokenGet IM_PROVIDER_RTC 20003 Quest is timeout RTC token 关联日志`。两字中文词（接口、版本、调用）会被切词直接丢弃。
- **交接从未发生过**：唯一一次地图给出正确种子的会话里，agent 下一步直接 `Grep "Simulator|模拟器"`，没有用种子去查 graphify。graphify 只出现在"`X` 被谁调用"这类由用户给出符号名的探测任务中。
- 原因：检索输出是一个 JSON，地图命中被转义成单行字符串；`SKILL.md` 和规则里都没有提到可以把种子交给 graphify。
- opencode 的 3 个大会话早于检索脚本安装（12-01 14:25）和地图生成（12-01 21:18），不能作为"agent 不用检索"的证据。

### 交接面实测：129 个 target 原样传给 `graphify explain`

| 结果 | 数量 |
|---|---|
| 唯一解析（含 6 个文件级目标） | 106 |
| Ambiguous（同文件重载） | 8 |
| No node matching | 15 |

15 个解析失败里，多数是地图符号没带类名（`LoginInternal`、`CanReuseSession`）；补上类名后（`RTCClient.LoginInternal`）可以解析。剩下的是属性或字段，graphify 没有为它们生成节点。

## 改动

1. **交接**（`templates/.agents/skills/nexus-knowledge-retrieval/`、`templates/.claude/rules/knowledge-retrieval.md`）
   - `find-knowledge.mjs` 默认输出可读 markdown，`--json` 保留原来的 payload。
   - 仅当有地图命中、且项目里存在 `graphify-out/graph.json` 时，追加"下一步"提示：把 `路径::符号` 原样交给 graphify，Ambiguous 时按候选 id 重试，No node 时直接读文件。
   - `SKILL.md`、`openai.yaml` 和规则写明"先用种子，再做文本搜索"。已同步到样例项目。
2. **短中文词**（`internal/sourceindex/index.go`）
   - 长度恰好为 2 的 CJK 连续串作为整词保留，长串仍用 3-gram，所以长句的单元数不变。
   - trigram FTS5 无法 MATCH 少于 3 个字符的词（实测返回 0 行），这类词改走 `LIKE` 扫描。样例共 1945 个 chunk，单次扫描约 6 ms。
   - 含短词的查询按"覆盖的查询词个数"排序，覆盖数相同再比 bm25 加短词出现次数。不含短词的查询完全走原路径。
3. **地图打分**（`internal/knowledgemap/search.go`）
   - 字段权重（常量）：title 3、queries 3、symbol 2、path 2、searchText 1、purpose 1。每个查询单元取命中字段中的最高权重。
   - 排序：加权分 → 命中单元数 → fresh 优先 → ID（仅用于保证确定性）。
   - `purpose` 是评测暴露出的缺口：`敏感词` 在地图里只出现在 `target.purpose` 中，加入后由零命中变为命中。
4. **graphify 种子闸门（只告警）**（`internal/knowledgesync/graph_seeds.go`）
   - 重新生成地图后，按"同文件内标签去掉 `()` 后等于符号名"检查每个 target 在 graph.json 里是否恰好对应一个节点。该规则在样例上精确复现了 graphify 的 100 + 6 / 8 / 15。
   - 无节点或歧义的写进 regenerate 的 warnings（每次最多 10 条，其余汇总）。不拦截写入，既有闸门不变；项目没有 graph 时不告警。
5. **语言校验（只告警）**（`internal/knowledgemap/language.go`）
   - `zh*` 项目里，某个域的 description 与 searchText 中汉字占字母的比例低于 30% 时，写进 warnings。不让域失败。
   - 目的是让"这个域中文查不到"变成可见事实；它本身不提升召回。

## 评测

脚本：`tools/retrieval_eval/eval.py`（`run` / `compare` / `check-truth`），查询与标注：`tools/retrieval_eval/queries.json`。

- 28 条查询：两字中文 7、3–6 字中文 3、长句 4、符号 4、文件名 2、中英混写 4、真实 agent 查询 3；其中 5 条标记为留出集，不参与调权重。
- **标注由我根据样例源码和地图起草，需要人工复核**；`check-truth` 已确认所有标注文件都存在。
- 指标在 agent 实际读到的 markdown 上计算：按出现顺序取不重复的文件（先地图 target，后原文命中），任一标注文件在前 k 个即命中。因为地图文件排在原文前面，符号类查询（正确文件是原文第 1 条）的名次会被地图拉后，这是口径问题，不代表漏检。
- 基线：用 `git archive HEAD` 导出改动前的代码，在隔离的 18766 端口、同一份地图和索引副本上运行。

### 结果

| 指标 | 基线 | 仅两字词+加权+交接（8766 重启后） | 加入 purpose |
|---|---|---|---|
| recall@5 | 0.571 | 0.750 | **0.821** |
| recall@10 | 0.643 | 0.857 | 0.893 |
| recall@20 | 0.679 | 0.893 | 0.929 |
| 地图 recall@5 | 0.536 | 0.714 | 0.786 |
| 零命中 | 8 / 28 | 1 / 28 | **0 / 28** |
| 留出集 recall@5 | 0.800 | 0.800 | **1.000** |
| token 中位数 | 2472 | 2570 | 2575 |
| P95 时延 | 29.7 ms | 48.9 ms | 46.9 ms（稳态；冷启动一次 105 ms） |

- 分类 recall@5（基线 → 最终）：两字中文 0.00 → 0.71，3–6 字中文 0.75 → 1.00，符号 0.50 → 0.75，真实 agent 查询 0.33 → 0.33，长句、文件名、中英混写保持 1.00。
- 没有任何查询从"命中"变为"未命中"，没有任何查询从"有结果"变为零命中。
- 三条查询的名次变差但仍命中：`IsCurrentGeneration` 6→8、`TextCheck 回调 兼容` 1→2、WebGL 文档 13→15。前两条前面多出来的是调用方、守卫相关的地图条目，对 agent 有价值，只是评测口径把地图文件排在原文前。
- 两版都有结果的查询上，token 中位数比值约 1.01，远低于 1.3 的上限。

### 仍未命中前 5 的查询

| 查询 | 名次 | 原因 |
|---|---|---|
| 重连 | 无 | 地图写的是"重登"，需要同义词扩展，改打分解决不了 |
| 推送 | 6 | 前 5 个文件都是推送相关入口，标注的 3 个文件排在第 6 位，标注可能过窄 |
| IsCurrentGeneration | 8 | 见上，口径问题 |
| WebGL RTC SDK v1.0.3 实施文档 | 15 | 原文索引不索引文件名，文档要靠正文提到才能命中 |
| ChatRTMTokenGet … 关联日志 | 无 | 标注本身不确定，需要人工确认 |

## 验证

- `go test ./... -count=1`：466 条通过。
- `python scripts/verify_template_catalog.py`：OK。
- `python cmd/run_tests.py`：14 条失败，与已知的既有失败一致（上一轮）。
- 每项行为改动都先写测试并确认改动前失败：两字词、字段权重、purpose、`fresh` 优先、文件名与符号可检索、graphify 种子告警、语言告警、markdown 输出与 graphify 提示的触发条件。
- 两条旧断言锁定的是"两字中文不检索"，已改为两个字母的英文短词，"查询词过短"的提示仍然被覆盖。

## 没做或撤回的

1. **排除原文索引里的 AI 配置文件**：试过，撤回。`ScanFiles` 同时决定地图写入闸门接受的目标，而 `TestGenerateDropsInvalidModelTargets` 明确把 `.claude/rules/…` 当作合法地图目标，排除会改变闸门行为。如果要做，应只作用于原文索引，需要先决定"地图能指向的文件"与"原文索引能搜到的文件"是否允许不一致。
2. **同义词扩展**（重连/重登）：需要术语来源。可选的是在地图生成时让 queries 带上同义说法，或在 Nexus 侧维护项目级术语表；两者都超出本次范围。
3. **原文索引不索引文件名**：文件名查询目前靠地图的 path 字段兜底。给 chunk 加路径列需要重建索引。
4. **地图正文对 graphify 可见**（原 P2）：评测显示地图侧召回已不是主要瓶颈，且检索链路本身不读 graph，暂不做。
5. **状态区分"过时"和"缺失"**（原 P1-2）：不影响召回，未做。
6. **端到端验证**：还没有在真实任务里观察 agent 是否会沿着种子去查 graphify。需要跑几个真实任务，对比查询日志里种子之后的调用。
7. **评测标注的人工复核**，以及用真实查询日志持续扩充评测集。

## 端到端验证（真实 agent，2026-12-02）

方法：在样例仓库里用 `claude -p`（stream-json，Bash/Read/Grep/Glob，提示词限定只读）跑真实调查任务，解析事件流，按顺序统计检索、种子、graphify 调用。每个任务只跑了一次，没有重复，所以只能说明"能不能发生"，不能说明"发生的概率"。

### 第一轮：样例仓库当前状态（graphify 未连接）

| 任务 | 检索 | graphify | 答案 |
|---|---|---|---|
| RTM 断线重连实现 | 否 | 否 | 抽查属实（停止码、退避参数、公式与源码一致） |
| RTCClient.Login 调用链 | 是 | 否 | 引用的行号抽查属实，其余未逐条核对 |
| 推送从 SDK 到业务层 | 是 | 否 | 未逐条核对 |
| LoadUid 被谁调用 | 否 | 否 | 属实（唯一调用点 1051 行，定义 1409 行） |

- 会话的 MCP 列表里只有 context7，graphify 没有连接。样例仓库当前没有 `.mcp.json`；该文件由 Nexus 的模板初始化器生成（`template_initializer.go`），样例 `.gitignore` 将它列为本地文件。更早的 Claude 会话（12-01）确实调用过 `mcp__graphify__*`，所以这是样例仓库当前的环境状态，不是设计缺口。
- 检索规则**已被加载**：agent 自述的已加载规则里包含 `knowledge-retrieval.md`、`structure-query-routing.md` 和 `AGENTS.md`。T1、T4 没有检索，是 agent 自己选择直接 grep。
- 检索结果里的"下一步"提示送达了 T2、T3，但此时没有 graphify 可用。

### 第二轮：用仓库外的临时 MCP 配置补上 graphify（`--mcp-config`，未改动样例仓库）

| 任务 | 检索 | graphify | 种子来源 |
|---|---|---|---|
| RTCClient.Login 调用链 | 是 | `get_neighbors` | **地图种子**，原样传入 `Assets/Plugins/RTC/RTCClient.cs::RTCClient.Login`，返回有效邻居 |
| 推送从 SDK 到业务层 | 是 | 未调用 | 检索后仍用 grep/read 展开，graphify 可用但没用 |
| LoadUid 被谁调用 | 否 | `affected` ×2 | 任务给出的符号名，非地图种子 |

结论：

1. **交接在设计上成立**：graphify 可用时，T2 的 agent 把地图种子原样交给 graphify，并得到可用结果。
2. **只发生了 1/2**：T3 检索了、graphify 也可用，却没有使用。样本太小，无法判断概率。
3. graphify 是否连接，决定了交接能不能发生。样例仓库当前缺 `.mcp.json`，需要用 Nexus 的模板初始化重新生成，或由你确认后手工补上。
4. 本节在第一版中把"graphify 对 Claude Code 不可见"写成结构性问题，并推断规则没被加载；这两点都已被上面的证据推翻，现已更正。

未核实：T2、T3 的答案正确性只做了行号抽查，没有逐条对照源码；是否值得为"agent 检索后不用种子"再改提示词，需要更多重复运行后再判断。
