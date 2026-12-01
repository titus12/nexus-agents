# Nexus 接入 Graphify：原始证据直接可查的检索 实施文档

> 状态：草案。输入需求：`2026-11-30-graphify-retrieval-requirements.md`（草案，0 项阻塞实施，3 项待确认）。
> 本文把需求的主任务展开、编排、细化成可开工的任务，并给出验证任务的测试用例；不修改需求，需求层面的问题见附录 B。

## 概览

**做什么**：给 Nexus 新增一层不依赖模型的原文索引（Go、C#、Markdown），让检索直接返回原文和文件行号并说明查了哪里；Graphify 作为按项目二选一的结构查询工具以 MCP 接入。

### 主任务与任务

| 主任务（得到什么结果） | 任务 | 状态 |
|---|---|---|
| S1 原文索引的存储与查询能力，供多个主任务使用 | T-01 建立持久化的原文分块索引，Go、C#、Markdown 的原文可按关键词查到并带文件行号 | 基于假设 |
| S2 项目只启用一种结构工具，并影响同步行为 | T-02 每个项目只启用 CodeGraph 或 Graphify 其中一种结构能力 | 基于假设 |
| M1 增删改改名后原文立刻可查，且不调用模型 | T-03 文件增删改改名后原文索引在不调用模型的情况下同步更新；T-04 检索结果直接带出原文命中，查不到时如实说无命中 | 基于假设 |
| M2 每次检索都能看出查了什么、为什么没结果 | T-05 每次检索说明引擎、范围、命中和降级原因 | 可开工 |
| M3 默认只查当前项目，必要时扩到项目组 | T-06 默认只查当前项目，按需扩到项目组并按项目分块呈现 | 基于假设 |
| M4 Graphify 接入并可查调用方，Go 与 C# 都要验证 | T-07 接入 Graphify 并让它的图随同步刷新，不可用时说明原因；T-08 Go 项目经 Graphify 查调用方，采集召回率和精确率；T-09 C# 项目经 Graphify 查调用方，采集召回率和精确率 | 部分受阻 |
| M5 agent 能直接用到所选工具 | T-10 项目模板按所选工具写入 MCP 配置；T-11 agent 指引写明结构查询返回空时须复核 | 部分受阻 |

### 需要你确认的事

- 阻塞：D-04 C# 的“谁调用谁”标准答案（T-09）；D-05 需求要求“无结果时提示可能漏报”，Nexus 无法控制 Graphify 的 MCP 输出（回流变更 CR-01，T-11）。
- 默认假设：D-01 更新 60 秒；D-02 只索引 Go、C#、Markdown；D-03 AC-08 阈值先只采集；D-06 团队在 Setting.yaml 选工具、默认 CodeGraph；D-07 本期只写 Codex 与 opencode 的 MCP 配置；D-08 原文命中的 token 上限；D-09 扩展到项目组的触发规则。
- 变更请求：CR-01（附录 B）。

### 接入方与其他团队要做的事

- 使用 Graphify 的项目所在机器需安装 Python 3.11.5 至 3.14 和 `graphifyy` 包。
- Unity 项目团队需要提供 C# 调用关系的标准答案（D-04）。
- 已有项目要让新检索客户端输出诊断，需通过现有的模板同步更新 `find-knowledge.mjs`。

## 0. 输入基线

- 需求文档：`docs/2026-11-30-graphify-retrieval-requirements.md`（草案，0 项阻塞，3 项待确认；未被 git 跟踪）。
- 外部依赖：Graphify（PyPI 包 `graphifyy`）；C# 调用关系标准答案（D-04）；项目组配置由团队维护。
- 路径简写：`kb/` = `internal/knowledgebase/`；`ks/` = `internal/knowledgesync/`；`cat/` = `internal/catalog/`。
- 代码基线：nexus-agents 分支 0.3/develop，HEAD 7d1ede7，工作区仅有需求和实施文档两个未跟踪文件；`[代码 path:line]` 的行号对应该版本，前面的任务改动同一文件后以符号名为准。
- 验证环境：Go 测试 `go test ./internal/<包> -run <用例名> -count=1`，全量 `go test ./... -count=1`；Graphify 集成用例需要 `graphify` 在 PATH（PoC 环境在 `D:\workspace\poc\graphify\venv`）；Nexus 服务本机地址 `http://127.0.0.1:8766`；项目 build tag 未发现，[待实测]。
- 外部调用超时：原文检索沿用 GBrain 查询超时，默认 10 秒（来源 `ks/find.go:93-96`）；`graphify update` 超时 180 秒（来源：PoC 全量建图 31.8 至 35.5 秒，留约 5 倍余量，见 `D:\workspace\poc\bench\update-results.json`）；原文索引单次刷新上限 120 秒，检索只等待自己的 10 秒，没完成就返回“索引建立中”（来源：PoC 三个项目合计 18174 块构建 6.2 秒，留余量；[推断]）。
- 证据图例：`[需求 R-x]` 来自需求原文；`[代码 path:line]` 来自已读代码；`[协议]`、`[设计]` 来自已读的协议或设计文档；`[推断]` 为我的合理推断；`[待实测]` 需试点、真机或联调确认。

## 1. 跨任务澄清

| 编号 | 类型 | 问题 | 影响的任务 | 结论 |
|---|---|---|---|---|
| Q-01 | 划分分叉 | 项目选择 CodeGraph 还是 Graphify，配置放哪里（新增配置项）。选项：A 在 Setting.yaml 的 codeGraph 段加 provider；B 另起新段；C 存 Nexus 项目记录。 | T-02、T-07、T-10 | 采用推荐：A，`codeGraph.provider` 取 `codegraph` 或 `graphify`，默认 `codegraph` |
| Q-02 | 划分分叉 | 项目选 Graphify 后，同步流程里取自 CodeGraph 的“受影响测试”证据怎么办。选项：A 本期不再带；B 让 Graphify 也实现一份。 | T-02（B 方案会多出一个任务） | 采用推荐：A，选 Graphify 的项目同步提案不再带该证据，其余不变 |
| Q-03 | 划分分叉 | 原文命中和诊断放进哪个对外接口。选项：A 并入现有 retrieve 接口；B 新增单独接口。 | T-04、T-05（B 方案还要改每个项目的技能） | 采用推荐：A，原文命中进 `loadedKnowledgeMarkdown`，新增 `diagnostics` 字段，旧字段保留 |

## 2. 主任务展开

**开工顺序与每个任务的验收**

开工顺序由各任务的“前置任务”推出：同一批内的任务互不依赖，上一批全部验收通过后再开下一批。

| 批次 | 任务 | 说明 |
|---|---|---|
| 1 | T-01、T-02、T-11 | 无前置，可并行；T-11 受阻于 D-05，解除前不开始 |
| 2 | T-03、T-07 | 可并行 |
| 3 | T-04、T-08、T-10 | 可并行 |
| 4 | T-05、T-09 | 可并行；T-09 受阻于 D-04，解除前不开始 |
| 5 | T-06 | 无 |

并行与交接：同一批内改动位置不重叠的任务，可各交给一个独立的 AI 会话或 subagent 并行，每个会话只领自己的任务卡和它的用例，按下面的完成闭环执行。T-04、T-05、T-06 依次改 `ks/find.go`，按批次串行；T-02 与 T-07 先后改 `ks/service.go`，按批次串行；T-10 与 T-11 都改 `internal/catalog/template_initializer_test.go`，T-11 解除阻塞后须在 T-10 之后串行做；T-08 与 T-09 都改 `ks/graphify_eval_test.go`，按批次串行。

下表给出每个任务做完后怎么验收：先看用例的通过条件（点用例编号跳转），再用命令执行。

| 任务 | 验收用例（标题） | 执行命令 |
|---|---|---|
| T-01 建立持久化的原文分块索引，Go、C#、Markdown 的原文可按关键词查到并带文件行号 | TC-01 含唯一规则句的 Markdown 被建索引，按关键词查到原文和行号；TC-02 只索引 Go、C#、Markdown，排除目录里的内容查不到 | 见用例的执行方式 |
| T-02 每个项目只启用 CodeGraph 或 Graphify 其中一种结构能力 | TC-03 同时启用 CodeGraph 与 Graphify 被拒绝；TC-04 不写 provider 时行为不变，选 graphify 时同步不取 CodeGraph 证据 | 见用例的执行方式 |
| T-03 文件增删改改名后原文索引在不调用模型的情况下同步更新 | TC-05 一次改动 35 个文件后，更新不调用模型且新内容可查；TC-06 删除函数、改名文件后，旧符号和旧路径不再出现 | 见用例的执行方式 |
| T-04 检索结果直接带出原文命中，查不到时如实说无命中 | TC-07 检索接口返回含原文和行号的命中；TC-08 答案不在仓库时返回无命中，不以无关内容充数 | 见用例的执行方式 |
| T-05 每次检索说明引擎、范围、命中和降级原因 | TC-09 四种“没有结果”的情形在诊断里可区分 | 见用例的执行方式 |
| T-06 默认只查当前项目，按需扩到项目组并按项目分块呈现 | TC-10 默认只查当前项目，无命中或点名时才扩展；TC-11 未配置项目组时明确说明无法扩展；TC-12 同名符号分属两个项目时分别列出候选 | 见用例的执行方式 |
| T-07 接入 Graphify 并让它的图随同步刷新，不可用时说明原因 | TC-13 Graphify 不可用或刷新失败时同步不失败并说明原因；TC-14 刷新后新增函数可被 Graphify 查到 | 见用例的执行方式 |
| T-08 Go 项目经 Graphify 查调用方，采集召回率和精确率 | TC-15 Go 夹具上采集调用方召回率和精确率 | 见用例的执行方式 |
| T-09 C# 项目经 Graphify 查调用方，采集召回率和精确率 | TC-16 C# 夹具上采集调用方召回率和精确率 | 见用例的执行方式 |
| T-10 项目模板按所选工具写入 MCP 配置 | TC-17 模板初始化只写入所选工具的 MCP 配置；TC-19 agent 能通过 MCP 看到并调用 Graphify 的结构查询工具 | 见用例的执行方式 |
| T-11 agent 指引写明结构查询返回空时须复核 | TC-18 agent 指引含“结构查询返回空须复核”规则 | 见用例的执行方式 |

**每个任务的完成闭环**

1. 开工前：全部测试程序集能编译，存量用例通过，作为基线。
2. 按任务卡“完成标准”里的用例先写测试并运行，确认它因目标行为尚未实现而失败（红），失败输出摘要记为“红证据”。因编译错误、环境或夹具问题失败不算红。用例验证的是已满足的既有行为（任务卡为“核对并保持”），或属人工、联调、性能类无法自动变红的，在记录里写“无红证据”及原因。
3. 按“目标行为”和“实现要点”实现；不得扩大到“覆盖需求”之外，不得碰非目标。
4. 运行本任务的全部用例，必须全绿（绿证据）；再运行全部测试程序集，不得有新增失败。
5. 在验收记录（见 4.4）里为本任务的每个用例记一行：命令、红证据、结果、证据摘要。状态为“基于假设”的，按 4.2 在所列假设下通过即可。
6. 一个主任务的所有任务完成后，核对附录 A 里该主任务相关的 AC：对应用例全部通过，才可把该 AC 记为通过。

### S1 原文索引的存储与查询能力（共享件，§3、§5）

<a id="t-01"></a>
#### T-01 建立持久化的原文分块索引，Go、C#、Markdown 的原文可按关键词查到并带文件行号

- 状态：基于假设 [D-02](#d-02)
- 前置任务：无
- 覆盖需求：[R-2-01](#r-2-01)（在下一次检索中即可得到原文）、[R-3-01](#r-3-01)（Go、C# 代码与 Markdown 文档）、[R-3-05](#r-3-05)（其他文件类型）、[R-3-06](#r-3-06)（LLM 生成知识库与提案审核流程）、[R-4-02](#r-4-02)（Graphify 不存文档正文、不产生项目间关联）、[R-4-04](#r-4-04)（现有知识库生成、提案审核流程和）、[R-5-01](#r-5-01)（代码与文档的原文可被直接检索）
- 为什么：现有检索只扫 `KnowledgeBase/`，原始源码和 docs 从不入索引，规则写在正文里就查不到。
- 审阅重点：文件枚举不能依赖 git 跟踪（sample 仓库只跟踪 1 个文件）；排除清单要挡住 `KnowledgeBase/`，否则索引会重复收录模型生成的内容。

**目标与改动**

- 对外接口：新增包 `internal/sourceindex`，包内可见的接口如下：

  ```go
  type Options struct{ MaxFileSizeKB, MaxFiles int } // 来自画像 Scan.Limits，缺省 512 与 3000
  func Open(dataDir, projectID string) (*Index, error)
  func (i *Index) Search(ctx context.Context, query string, limit int) (Result, error)
  type Result struct{ Hits []Hit; TermsUsed int }
  type Hit struct { File string; StartLine, EndLine int; Text string; Score float64 }
  ```

  - `Open` 在 `dataDir` 下按项目建一个持久化的 SQLite 文件，不存在则创建，不写项目目录。
  - `Search` 是只读调用，不修改索引；没有命中时 `Hits` 为空切片，不返回错误。
  - `TermsUsed` 是参与检索的查询词数；为 0 表示查询词都短于 3 个字符，调用方据此说明原因，不能说成“无命中”。
  - 查询受调用方传入的 `ctx` 超时约束；索引文件损坏时返回带项目 ID 的错误，不 panic。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 目录里有 Go、C#、Markdown 文件 | 切成块入索引：Markdown 按标题分节且每块不超过 50 行；代码每 40 行一块、步长 30 | TC-01 |
  | 文件位于排除目录或扩展名不在范围内 | 不入索引，包括 `KnowledgeBase/`、`openwiki/`、`graphify-out/`、`Library/`、`Temp/`、`Packages/`、`.git/` 等 | TC-02 |
  | 用关键词查询 | 返回含该词的块，带文件相对路径和起止行号，按相关度排序；同一文件内行号重叠的块合并为一条 | TC-01 |
  | 文件数超过 `MaxFiles` | 只索引前 `MaxFiles` 个，并在状态里标明“已截断” | TC-02 |
  | 查询词都短于 3 个字符 | `TermsUsed` 为 0，不做检索 | TC-01 |

- 改动位置：
  1. 先写失败用例：`internal/sourceindex/index_test.go`：TC-01、TC-02，运行确认红
  2. 新增 `internal/sourceindex/chunk.go`：Markdown 按标题分节、代码按行窗口分块；验证：TC-01
  3. 新增 `internal/sourceindex/scan.go`：遍历文件系统，按扩展名和排除目录清单过滤，超过 `MaxFileSizeKB` 的文件跳过，超过 `MaxFiles` 时截断；验证：TC-02
  4. 新增 `internal/sourceindex/index.go`：`Open`、写入、`Search`（FTS5 trigram 分词，查询词拆标识符和中文三元组）；验证：TC-01
  5. 运行本任务全部用例确认绿
- 实现要点：
  - 文件枚举走文件系统遍历，不用 git 跟踪列表；扩展名范围写成常量，便于 D-02 变更。
  - 文件大小和数量上限由调用方从画像的 `Scan.Limits` 传入（默认画像值见 `ks/profile.go:187`，用户可改），不新增配置项；包内不读画像。
  - 查询词处理照 PoC：ASCII 标识符按驼峰和下划线再拆，中文取三字符窗口；少于三字符的词不参与，全部不参与时由 `TermsUsed` 反映。
  - 相邻代码块有 10 行重叠，合并时取并集行号区间，不重复返回同一段代码。
  - trigram 分词依赖 SQLite 版本，先用 `modernc.org/sqlite` 现有版本验证 [待实测]。

**验收**

- 完成标准：[TC-01](#tc-01)（含唯一规则句的 Markdown 被建索引）、[TC-02](#tc-02)（只索引 Go、C#、Markdown）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-2-01] 在下一次检索中即可得到原文；[需求 R-3-01] Go、C#、Markdown。
  - 现状：[代码 kb/retrieve.go:45] 检索只扫 KnowledgeBase；[代码 kb/search_index.go:24] FTS5 建在内存里，每次请求重建；[设计 D:/workspace/poc/bench/results-k5.json] 原文分块检索锚点命中 40%。
  - 差距：缺少持久化的、覆盖原始源码和文档的索引。
- 建议：用 Go 和已有的 SQLite 依赖实现，索引文件放 Nexus 数据目录；备选是复用 Graphify，但它不存正文，放弃。

### S2 项目级结构工具选择（共享件，§4）

<a id="t-02"></a>
#### T-02 每个项目只启用 CodeGraph 或 Graphify 其中一种结构能力

- 状态：基于假设 [D-06](#d-06)
- 前置任务：无
- 覆盖需求：[R-3-07](#r-3-07)（已使用 CodeGraph 的项目保持原状）、[R-4-05](#r-4-05)（同一项目只启用 CodeGraph 或 Graphify 其中一种结构能力）、[R-4-06](#r-4-06)（项目由谁选择、默认哪种）、[R-7-04](#r-7-04)（两套结构工具增加维护和认知成本）
- 为什么：两套结构工具并存会增加维护成本，需求要求单项目只启用一种，并且现有 CodeGraph 项目不受影响。
- 审阅重点：不写 `provider` 的旧 Setting.yaml 必须等价于 `codegraph`；同步里依赖 CodeGraph 的三处（清单、影响面、证据）和 CodeGraph 的 ensure 路由都要跟着 provider 走。

**目标与改动**

- 对外接口：`KnowledgeBase/Setting.yaml` 的 `codeGraph` 段新增字段：

  ```yaml
  codeGraph:
    provider: codegraph   # codegraph | graphify，缺省为 codegraph
  ```

  - `provider` 是单值字段；值同时写出两种工具（如 `codegraph,graphify`）视为“同时启用”，加载或保存画像时被拒绝，提示“同一项目只能启用 CodeGraph 或 Graphify 其中一种”。
  - 取值是其他任何内容时，同样拒绝，并指出字段名 `provider`。
  - 用户在受管块之外手写的 MCP 配置不在校验范围内，见 4.3。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | Setting.yaml 没有 `provider` | 按 `codegraph` 处理，同步行为与现在一致 | TC-04 |
  | `provider: graphify` 且同步运行 | 不调用 CodeGraph（清单阶段、影响面、证据三处都不调用），提案证据里没有 CodeGraph 项，同步照常成功 | TC-04 |
  | `provider: graphify` 时请求 CodeGraph 的 ensure 路由 | 返回明确错误“该项目使用 Graphify，未启用 CodeGraph”，不执行 `codegraph` 命令 | TC-04 |
  | `provider` 值同时含两种工具或不是合法值 | 被拒绝，返回“同一项目只能启用 CodeGraph 或 Graphify 其中一种”或指出字段 `provider` | TC-03 |

- 改动位置：
  1. 先写失败用例：`ks/profile_test.go`、`ks/service_test.go`：TC-03、TC-04，运行确认红
  2. `ks/profile.go`：`CodeGraphSettings` 增加 `Provider`，默认值、校验、同时启用的拒绝；验证：TC-03
  3. `ks/service.go`：清单阶段传给 `BuildInventory` 的 CodeGraph 客户端、影响面和证据三处，改为同时要求 provider 为 codegraph；验证：TC-04
  4. `internal/httpapi/server.go`：CodeGraph ensure 路由在 provider 为 graphify 时直接返回错误；验证：TC-04
  5. 运行本任务全部用例确认绿
- 实现要点：
  - 判断逻辑只放在画像的一个方法里（例如 `UsesCodeGraph()`），所有调用点都用它，避免漏改一处。
  - 不写 `provider` 的旧文件不得被视为非法，也不得在读取时被改写。
  - Q-02 采用 A：选 Graphify 的项目，提案里不会有 CodeGraph 证据，不用替代品补位。

**验收**

- 完成标准：[TC-03](#tc-03)（同时启用 CodeGraph 与 Graphify 被拒绝）、[TC-04](#tc-04)（不写 provider 时行为不变）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-4-05] 单项目只启用一种；[需求 R-3-07] 已使用 CodeGraph 的项目保持原状。
  - 现状：[代码 ks/profile.go:102] CodeGraphSettings 已有 Enabled 等字段；[代码 ks/service.go:515] 清单阶段在非定时运行时传入 CodeGraph 客户端；[代码 ks/service.go:669] 影响面只看 `profile.CodeGraph.Enabled`；[代码 ks/service.go:832] 证据同样只看该开关；[代码 internal/httpapi/server.go:892] ensure 路由不看项目配置。
  - 差距：没有“用哪个工具”的概念，三处判断和一个路由都要改。
- 建议：字段放在已有的 `codeGraph` 段下，团队提交到 Git 即可统一；备选是另起新段，会造成两套配置，放弃。

### M1 原文可查与增量更新（§5）

<a id="t-03"></a>
#### T-03 文件增删改改名后原文索引在不调用模型的情况下同步更新

- 状态：基于假设 [D-01](#d-01)
- 前置任务：[T-01](#t-01)（建立持久化的原文分块索引）
- 覆盖需求：[R-2-01](#r-2-01)（在下一次检索中即可得到原文）、[R-3-01](#r-3-01)（Go、C# 代码与 Markdown 文档）、[R-5-01](#r-5-01)（代码与文档的原文可被直接检索）、[R-6-13](#r-6-13)（60 秒内完成）
- 为什么：不做的话，新增的规则要等生成流程才能查到，索引也会残留已删除的符号。
- 审阅重点：删除和改名要把旧块清掉；更新路径上不能出现任何模型调用。

**目标与改动**

- 对外接口：在 `internal/sourceindex` 增加三个方法：

  ```go
  func (i *Index) Refresh(ctx context.Context, root string, opts Options) (RefreshStats, error)
  func (i *Index) Stale(root string, opts Options) (bool, error)
  func (i *Index) EnsureFresh(ctx context.Context, root string, opts Options) (State, error)
  ```

  - `Refresh` 按文件大小和修改时间找出变化；删除、改名的文件对应的块会被移除；整次刷新在一个事务里提交，失败则回滚，旧索引保持可查。
  - `Stale` 只比较文件状态，不读文件内容，不写索引。
  - `EnsureFresh` 在 `Stale` 为真时启动一次 `Refresh`（用自己的 120 秒上限，不随请求取消），并等待至多调用方 `ctx` 的时长；等不到就返回 `building`，刷新继续在后台；返回 `ready`、`building`、`failed` 之一和上次成功时间。
  - 每个项目同一时刻只有一个 `Refresh` 在运行；并发的第二次调用不等待，直接返回 `building`，查询读取已提交的旧快照。
  - 索引文件损坏时删除并重建，重建期间状态为 `building`。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 一次改动 35 个文件后 | 刷新完成后新内容可查，整个过程不发出任何网络请求（不调用模型） | TC-05 |
  | 检索前文件已被修改 | `EnsureFresh` 先增量刷新再查，不依赖定时任务，下一次检索即得到新内容 | TC-05 |
  | 文件被删除或改名 | 旧路径和已删除符号不再出现，新路径可查到 | TC-06 |
  | 首次使用，索引不存在 | 后台开始构建，当次检索状态为 `building`，不阻塞 | TC-09 |
  | 刷新失败或超过 120 秒 | 回滚，旧索引不变，状态为 `failed` 并带原因；60 秒内不再重试 | TC-06 |

- 改动位置：
  1. 先写失败用例：`internal/sourceindex/refresh_test.go`：TC-05、TC-06，运行确认红
  2. `internal/sourceindex/index.go`：记录每个文件的大小和修改时间；实现 `Refresh` 的事务内差量写入和删除；验证：TC-06
  3. `internal/sourceindex/index.go`：实现 `Stale`、`EnsureFresh`、每项目互斥和失败后 60 秒内不重试；验证：TC-05
  4. 运行本任务全部用例确认绿
- 实现要点：
  - 改名按“旧路径删除加新路径新增”处理，不单独识别改名。
  - 刷新只依赖本地文件，包内不引入查询改写、发现客户端或任何网络访问。
  - 触发只来自检索时的 `EnsureFresh`，不接入同步调度器：调度器只处理开了定时同步且已有处理记录的项目，覆盖不到所有项目。
  - 刷新失败不得清空已有索引；失败原因通过状态进入诊断（T-05）。
  - 60 秒是需求写明的假设值（D-01），PoC 实测 35 个文件重建约 0.4 秒。

**验收**

- 完成标准：[TC-05](#tc-05)（一次改动 35 个文件后）、[TC-06](#tc-06)（删除函数、改名文件后）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-6-13] 60 秒内完成（假设）；[需求 R-5-01] 不调用模型。
  - 现状：[代码 ks/scheduler.go:62] 调度器只处理开了定时同步、已有处理记录且过了间隔的项目；[设计 D:/workspace/poc/bench/update-results.json] 35 个文件重建 0.36 秒。
  - 差距：没有原文层的刷新入口，更新也没有“不调用模型”的路径。
- 建议：只在检索时做轻量过期检查并增量刷新；备选是调度器后台刷新（覆盖不到无定时配置的项目）和文件监听（Windows 与 Unity 目录下事件量大），都放弃。

<a id="t-04"></a>
#### T-04 检索结果直接带出原文命中，查不到时如实说无命中

- 状态：基于假设 [D-08](#d-08)
- 前置任务：[T-03](#t-03)（文件增删改改名后原文索引在不调用模型的情况下同步更新）
- 覆盖需求：[R-2-01](#r-2-01)（在下一次检索中即可得到原文）、[R-5-01](#r-5-01)（代码与文档的原文可被直接检索）
- 为什么：不并入现有检索接口，agent 现有的检索技能就拿不到原文。
- 审阅重点：保持旧字段不变；原文命中必须带来源路径和行号；无命中不得拿无关内容充数。

**目标与改动**

- 对外接口：`GET /api/projects/{id}/knowledge/retrieve` 的响应：

  ```text
  loadedKnowledgeMarkdown 末尾追加一段：
  ## 原文命中
  ### <文件相对路径>:<起始行>-<结束行>
  <原文块>
  ```

  - 只增加内容，不改旧字段名和含义。
  - 没有原文命中时不追加该段；原文索引检索完整且知识库也无命中时，明确写“无命中”。
  - 原文命中受 token 上限约束，超出部分被省略并注明；`tokenBudget.usedTokens` 包含原文命中。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 查询词在原文索引中有命中，GBrain 成功或降级、或指定 `engine=fts5` | 三种返回路径的 `loadedKnowledgeMarkdown` 都含“原文命中”段，每条带路径和行号 | TC-07 |
  | 原文和知识库都没有命中，且原文索引已就绪 | 返回明确的“无命中”，不追加无关块 | TC-08 |
  | 查询词都短于 3 个字符 | 返回“查询词少于 3 个字符，原文索引未检索”，不写成“无命中” | TC-08 |
  | 原文索引处于 `building` 或 `failed` | 返回“原文索引尚未就绪，暂无原文结果”，不写成“无命中” | TC-08 |

- 改动位置：
  1. 先写失败用例：`ks/find_test.go`：TC-07、TC-08，运行确认红
  2. `ks/find.go`：在 `FindKnowledge` 开头调用 `EnsureFresh` 和 `Search`，先算出原文预算并把知识库的 `MaxTokens` 相应缩小；验证：TC-07
  3. `ks/find.go`：写一个追加函数，在 `engine=fts5` 提前返回、GBrain 成功、`degradedFindFallback` 三个出口都调用，并更新 `TokenBudget`；验证：TC-07
  4. `ks/find.go`：无命中、查询词过短、索引未就绪三种提示；验证：TC-08
  5. 运行本任务全部用例确认绿
- 实现要点：
  - 原文预算取 2500 与 `MaxTokens` 的 40% 中的较小值（D-08）；知识库用余下的额度，总用量不得超过请求的 `MaxTokens`。
  - 复用 `BuildContextPack` 的预算打包思路，不另写一套 token 估算。
  - 三个返回出口都要追加原文命中，GBrain 成功路径会覆盖基线的 `LoadedKnowledgeMarkdown`，追加必须发生在覆盖之后。
  - 检索超时沿用 10 秒；`EnsureFresh` 超时时用旧索引并在诊断标明，不让检索失败。

**验收**

- 完成标准：[TC-07](#tc-07)（检索接口返回含原文和行号的命中）、[TC-08](#tc-08)（答案不在仓库时返回无命中）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-2-01] 下一次检索即可得到原文；[需求 R-6-01] 返回含该句的原文，并带文件与行号。
  - 现状：[代码 ks/find.go:135] GBrain 路径直接用 GBrain 的上下文包覆盖 `LoadedKnowledgeMarkdown`，且 `ks/find.go:124` 用完整 `MaxTokens` 打包；[代码 kb/types.go:170] 现有字段 `loadedKnowledgeMarkdown` 是 agent 技能读取的内容。
  - 差距：原文命中没有进入响应，且 GBrain 路径会覆盖基线结果。
- 建议：并入现有字段，旧客户端无需改动即可受益；备选是新增接口，要改每个项目的技能，放弃。

### M2 检索诊断（§5）

<a id="t-05"></a>
#### T-05 每次检索说明引擎、范围、命中和降级原因

- 状态：可开工
- 前置任务：[T-04](#t-04)（检索结果直接带出原文命中）
- 覆盖需求：[R-2-02](#r-2-02)（每次检索都说明查了哪些项目、为何查、是否降级）、[R-5-02](#r-5-02)（每次返回说明引擎、范围、命中情况和降级原因）
- 为什么：现在用户只看到“没取到可用知识”，分不清是没资料、范围选错还是索引没跟上。
- 审阅重点：四种“没有结果”必须能区分：项目无同步配置、GBrain 降级、原文和知识库都 0 命中、原文索引还没建好；索引没建好不能说成“无命中”。

**目标与改动**

- 对外接口：响应新增 `diagnostics` 字段：

  ```json
  "diagnostics": {
    "searched": [{"projectId":"gate","reason":"current",
      "rawIndex":{"state":"ready|building|failed","refreshedAt":"","reason":""},
      "knowledgeBase":{"engine":"gbrain|fts5","degraded":false,"reason":""},
      "hits":{"raw":0,"knowledge":0}}],
    "notSearched": [{"projectId":"","reason":""}],
    "degraded": false,
    "zeroHit": false,
    "complete": true
  }
  ```

  - 字段只增不改；旧字段 `engine`、`degraded`、`fallbackReason` 保持原值。
  - `degraded` 表示任一被查项目的知识库降级；`zeroHit` 仅在 `complete` 为真且所有项目原文和知识库命中数都为 0 时为真；`complete` 为假表示有项目的原文索引为 `building` 或 `failed`。三者互相独立，可同时出现。
  - `reason` 取 `current`、`group-expanded`、`named` 之一（T-06 提供取值）。
  - `find-knowledge.mjs` 把 `diagnostics` 的摘要原样打印给用户。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 项目没有同步配置 | `knowledgeBase.reason` 写明“knowledge sync profile not found”，`degraded` 为真 | TC-09 |
  | GBrain 没有可加载文档 | `engine` 为 `fts5`，`degraded` 为真，`reason` 写明降级原因 | TC-09 |
  | 原文和知识库都没有命中，索引已就绪 | `zeroHit` 为真、`complete` 为真，与前两种可区分 | TC-09 |
  | 原文索引尚在构建 | `rawIndex.state` 为 `building`，`complete` 为假，`zeroHit` 为假 | TC-09 |

- 改动位置：
  1. 先写失败用例：`ks/find_test.go`：TC-09，运行确认红
  2. `kb/types.go`：`RetrievalResult` 增加 `Diagnostics`；验证：TC-09
  3. `ks/find.go`：在 `FindKnowledge` 的三个出口（`engine=fts5`、GBrain 成功、`degradedFindFallback`）填充诊断；验证：TC-09
  4. `templates/.agents/skills/nexus-knowledge-retrieval/find-knowledge.mjs`：打印诊断摘要；验证：TC-09
  5. 运行本任务全部用例确认绿
- 实现要点：
  - 无同步配置要单独报告，不能混进“GBrain 无文档”（当前 `find.go:70-72` 会静默 `continue`）。
  - 诊断里不得包含密钥、令牌等敏感内容。

**验收**

- 完成标准：[TC-09](#tc-09)（四种“没有结果”的情形在诊断里可区分）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-6-05] 写明所用引擎、降级原因、是否 0 命中；[需求 R-2-02] 每次检索都说明查了哪些项目。
  - 现状：[代码 ks/find.go:181] 降级只记一句原因；[代码 ks/find.go:70] 无同步配置的项目被静默跳过；[代码 kb/types.go:150] `RetrievalResult` 没有诊断字段。
  - 差距：缺少各项目状态、0 命中标识和索引新鲜度。
- 建议：新增字段并保留旧字段，旧客户端不受影响；备选是改写旧字段语义，会破坏现有客户端，放弃。

### M3 项目组检索入口（§5）

<a id="t-06"></a>
#### T-06 默认只查当前项目，按需扩到项目组并按项目分块呈现

- 状态：基于假设 [D-09](#d-09)
- 前置任务：[T-04](#t-04)（检索结果直接带出原文命中）、[T-05](#t-05)（每次检索说明引擎、范围、命中和降级原因）
- 覆盖需求：[R-2-02](#r-2-02)（每次检索都说明查了哪些项目、为何查、是否降级）、[R-2-03](#r-2-03)（同一问题可按项目组跨项目取得结果）、[R-3-03](#r-3-03)（项目组范围、来源与降级说明、重名按项目列候选）、[R-3-08](#r-3-08)（项目间关系的自动推断）、[R-5-03](#r-5-03)（默认当前项目）、[R-7-03](#r-7-03)（项目组未配置或不全）
- 为什么：现在已在项目组里的项目默认查整组，既偏离需求，又会让大仓库挤掉当前项目的答案。
- 审阅重点：这是对已在项目组里的项目的默认行为变更；同名符号不得合并成一条或自行择一。

**目标与改动**

- 对外接口：无新增路由；只有 retrieve 路由的 `findProjectKnowledge` 改为先只查当前项目，扩展由规则触发；`shadowSearchProjects` 的默认值和其他调用方不变。

  - 扩展后每个项目的结果各占一个标题块，当前项目排在最前，各块平分 token 预算。
  - 同一标识符在多个项目都有命中时，各项目分别列出，不排序取舍。
  - knowledge/directory 路由仍按原默认（项目组），两个路由的默认范围暂时不一致，见 4.3。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 默认查询 | 只查当前项目的原文索引和知识库，`searched` 只有当前项目 | TC-10 |
  | 当前项目原文和知识库都 0 命中，且项目属于某个组 | 扩到组内其他项目，`reason` 为 `group-expanded` | TC-10 |
  | 查询里出现组内其他项目的 ID 或名称 | 扩到该项目，`reason` 为 `named` | TC-10 |
  | 需要扩展但项目没有加入任何组 | 不扩展，`notSearched` 写明“未配置项目组，无法扩展” | TC-11 |
  | 同一符号在两个项目都有命中 | 两个项目各列候选，不合并、不择一 | TC-12 |

- 改动位置：
  1. 先写失败用例：`internal/httpapi/server_test.go`：TC-10、TC-11、TC-12，运行确认红
  2. `internal/httpapi/server.go`：`findProjectKnowledge` 第一遍以范围 `project` 调用 `shadowSearchProjects` 和 `FindKnowledge`，再按第一遍诊断和问题文字决定是否第二遍扩展；验证：TC-10
  3. `internal/httpapi/server.go`：未配置项目组时写 `notSearched`；验证：TC-11
  4. `internal/httpapi/server.go`：第二遍对每个被扩展的项目各调用一次 `FindKnowledge`（各自作为主项目，各自超时），结果按项目分块、当前项目在前、平分预算；验证：TC-12
  5. 运行本任务全部用例确认绿
- 实现要点：
  - 默认范围变更要写进变更说明，让已有项目组的使用者知道（行为变化）。
  - 按名称识别项目用词边界匹配，避免项目名是常见词时误扩展。
  - “0 命中”看第一遍诊断里的 `zeroHit`：它只在 `complete` 为真时才为真，原文索引没建好时不触发扩展（D-09）。
  - 每个被查项目各自受 10 秒超时约束，一个项目超时不影响其他项目；`FindKnowledge` 以参数里的主项目画像取超时，所以要逐项目调用而不是一次传入多个项目。
  - 不改 `shadowSearchProjects` 的默认逻辑：`knowledge_directory.go:30` 和 `knowledge_sync_test.go` 里的用例依赖按组默认。

**验收**

- 完成标准：[TC-10](#tc-10)（默认只查当前项目）、[TC-11](#tc-11)（未配置项目组时明确说明无法扩展）、[TC-12](#tc-12)（同名符号分属两个项目时分别列出候选）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-6-06] 默认只查当前项目，必要时扩到项目组；[需求 R-6-07] 同名按项目分别列出候选。
  - 现状：[代码 internal/httpapi/server.go:1306] 属于项目组的项目默认就查整组；[代码 ks/find.go:39] FTS5 基线只查主项目；[代码 internal/httpapi/server.go:1365] `findProjectKnowledge` 总以空范围调用；[代码 internal/httpapi/knowledge_directory.go:30] 目录路由也用空范围，[代码 internal/httpapi/knowledge_sync_test.go:362] 有用例断言按组默认。
  - 差距：默认范围与需求相反，没有按名称或无命中触发的扩展，也没有项目分块。
- 建议：每个项目索引独立，扩展时并行各查一次再汇总（PoC 单次 0.03 秒）；备选是把多个项目合并成一个索引，更新会互相牵连，放弃。

### M4 结构查询接入（§5）

<a id="t-07"></a>
#### T-07 接入 Graphify 并让它的图随同步刷新，不可用时说明原因

- 状态：可开工
- 前置任务：[T-02](#t-02)（每个项目只启用 CodeGraph 或 Graphify 其）
- 覆盖需求：[R-3-02](#r-3-02)（Graphify 以 MCP 提供）、[R-3-09](#r-3-09)（在项目里安装 git 钩子）、[R-4-01](#r-4-01)（Graphify 需要 Python 3.11.5 至 3.14 运行环境）、[R-5-04](#r-5-04)（Graphify 提供调用方、影响面查询）
- 为什么：不接入，选了 Graphify 的项目没有图可查，图过期了也没有人刷新。
- 审阅重点：刷新失败不能让同步失败；没装 Graphify 时必须有可读的原因，而不是静默。

**目标与改动**

- 对外接口：包内新增客户端，风格同 `CodeGraphCLI`：

  ```go
  type StructureGraphClient interface {
      Status(projectRoot string) GraphStatus
      Refresh(ctx context.Context, projectRoot string) (GraphStatus, error)
  }
  func NewGraphifyCLI() StructureGraphClient
  ```

  - `Status` 返回是否已安装、版本、图文件路径和上次刷新时间；找不到命令时给出原因“graphify 未安装，需要 Python 3.11.5 至 3.14”。
  - `Refresh` 在项目根目录执行 `graphify update`，超时 180 秒，输出的图落在项目的 `graphify-out/`。
  - 同一项目同时只有一次刷新在运行；运行期间再次触发直接跳过，不排队。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | provider 为 graphify 且一次同步运行完成 | 刷新图，`graph.json` 含新增函数 | TC-14 |
  | 刷新失败或超时 | 同步仍成功，记录警告，不删除旧图 | TC-13 |
  | 找不到 `graphify` 命令 | `Status` 返回未安装及原因，检索诊断带出该原因 | TC-13 |

- 改动位置：
  1. 先写失败用例：`ks/graphify_test.go`：TC-13、TC-14，运行确认红
  2. 新增 `ks/graphify.go`：`GraphifyCLI`（定位命令、执行、超时、状态）；验证：TC-13
  3. `ks/service.go`：同步成功后对 provider 为 graphify 的项目触发刷新，失败只记警告；验证：TC-13
  4. 运行本任务全部用例确认绿
- 实现要点：
  - 触发只来自同步运行完成，每次同步最多触发一次；不做定时轮询，因为 `graphify update` 单次约 22 至 36 秒且接近全量重建（PoC 实测）。
  - 不安装 git 钩子（R-3-09），也不接入调度器；没有同步配置的项目，图不会自动更新，见 4.3。
  - 没有 `graphify` 时不应导致 Nexus 启动失败，行为同 `NewCodeGraphCLI` 找不到命令返回 nil 的处理，但要有可读状态。

**验收**

- 完成标准：[TC-13](#tc-13)（Graphify 不可用或刷新失败时同步不失败并说明原因）、[TC-14](#tc-14)（刷新后新增函数可被 Graphify 查到）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-4-01] 需要 Python 3.11.5 至 3.14；[需求 R-3-09] 不在项目里装 git 钩子。
  - 现状：[代码 ks/codegraph.go:36] 找不到 `codegraph` 命令时客户端为 nil，没有原因；[设计 D:/workspace/poc/bench/scale_update] 35 个文件更新 22 秒，114 个文件 21 秒，有固定开销。
  - 差距：没有 Graphify 的调用、刷新触发和状态。
- 建议：参照 `CodeGraphCLI` 实现，并补上状态和原因；备选是让项目自装 watch 或钩子，与“更新由 Nexus 触发”的假设冲突，放弃。

<a id="t-08"></a>
#### T-08 Go 项目经 Graphify 查调用方，采集召回率和精确率

- 状态：基于假设 [D-03](#d-03)
- 前置任务：[T-07](#t-07)（接入 Graphify 并让它的图随同步刷新）
- 覆盖需求：[R-2-04](#r-2-04)（agent 能查询调用方和影响面）、[R-3-02](#r-3-02)（Graphify 以 MCP 提供）、[R-4-03](#r-4-03)（空结果不能当作“没有调用方”）、[R-5-04](#r-5-04)（Graphify 提供调用方、影响面查询）、[R-6-08](#r-6-08)（无结果时提示“可能漏报”）、[R-6-11](#r-6-11)（达到阈值）、[R-7-01](#r-7-01)（Graphify 静默漏报）
- 为什么：不验证就不知道 Graphify 在 Go 上能不能当结构查询用，也无法给出“可能漏报”的依据。
- 审阅重点：夹具里必须包含已知会漏的情形（接口调用），否则看不出静默漏报。

**目标与改动**

- 对外接口：无，仅测试夹具和度量用例。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 在 Go 夹具上对每个目标函数查一跳调用方 | 记录召回率和精确率，并与标准答案逐项比对 | TC-15 |
  | 目标只被接口调用或同名重复节点 | 记录为“返回空”，不计为“没有调用方” | TC-15 |

- 改动位置：
  1. 先写失败用例：`ks/graphify_eval_test.go`：TC-15，运行确认红
  2. 新增 `ks/testdata/structure/go/`：小型 Go 模块和 `expected_callers.json`（含接口调用、同名方法）；验证：TC-15
  3. `ks/graphify_eval_test.go`：调用 `graphify affected`，统计并输出召回率和精确率；验证：TC-15
  4. 运行本任务全部用例确认绿
- 实现要点：
  - 没有 `graphify` 时用例以“跳过”结束，验收记录里必须记“未验证”，不能记通过。
  - 当前阈值未定（D-03），用例只采集并输出数字，不对数字断言。
  - 查询名要依次尝试 `Name()`、`.Name()` 和裸名，因为方法节点带前导点（PoC 实测）。

**验收**

- 完成标准：[TC-15](#tc-15)（Go 夹具上采集调用方召回率和精确率）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-6-08] 召回率和精确率达到阈值；[需求 R-4-03] 空结果不能当作“没有调用方”。
  - 现状：[设计 D:/workspace/poc/bench/struct-results.json] 49 个 Go 函数，能查到时召回 94%、精确率 100%，24% 返回空；原因是接口调用无边和同名节点重复。
  - 差距：没有可重复的验证夹具。
- 建议：用小夹具覆盖已知情形，数字只采集；备选是直接拿真实仓库做验证，不可重复，放弃。

<a id="t-09"></a>
#### T-09 C# 项目经 Graphify 查调用方，采集召回率和精确率

- 状态：受阻于 [D-04](#d-04)
- 前置任务：[T-08](#t-08)（Go 项目经 Graphify 查调用方）
- 覆盖需求：[R-2-04](#r-2-04)（agent 能查询调用方和影响面）、[R-4-03](#r-4-03)（空结果不能当作“没有调用方”）、[R-5-04](#r-5-04)（Graphify 提供调用方、影响面查询）、[R-6-09](#r-6-09)（同 AC-08）、[R-6-12](#r-6-12)（需先建立 C# 标准答案）、[R-7-02](#r-7-02)（C# 的准确度未知）
- 为什么：C# 的准确度没有数据，Unity 项目是否该选 Graphify 无从判断。
- 审阅重点：C# 标准答案必须由独立来源（编译器分析），不能由 Graphify 自己产出。

**目标与改动**

- 对外接口：无，仅测试夹具和度量用例。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 在 C# 夹具上查一跳调用方 | 记录召回率和精确率，并与标准答案逐项比对 | TC-16 |

- 改动位置：
  1. 先写失败用例：`ks/graphify_eval_test.go`：TC-16，运行确认红
  2. 新增 `ks/testdata/structure/csharp/`：小型 C# 项目和 `expected_callers.json`；验证：TC-16
  3. `ks/graphify_eval_test.go`：采集并输出 C# 的召回率和精确率；验证：TC-16
  4. 运行本任务全部用例确认绿
- 实现要点：
  - 标准答案怎么产出未定（D-04），可选编译器分析工具或人工标注；定下来前不得用 Graphify 的输出当答案。
  - 阈值同样未定，用例只采集数字。

**验收**

- 完成标准：[TC-16](#tc-16)（C# 夹具上采集调用方召回率和精确率）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-6-12] 需先建立 C# 标准答案；[需求 R-7-02] C# 的准确度未知。
  - 现状：[设计 D:/workspace/poc/bench/struct-results.json] 只测过 Go，C# 没有标准答案。
  - 差距：缺 C# 标准答案和夹具。
- 建议：先补标准答案再动手；备选是用 Graphify 的输出人工校对，容易把它自己的漏报当成正确，放弃。

### M5 项目级工具选择与 agent 接入（§5）

<a id="t-10"></a>
#### T-10 项目模板按所选工具写入 MCP 配置

- 状态：基于假设 [D-07](#d-07)
- 前置任务：[T-02](#t-02)（每个项目只启用 CodeGraph 或 Graphify 其）、[T-07](#t-07)（接入 Graphify 并让它的图随同步刷新）
- 覆盖需求：[R-3-04](#r-3-04)（沿用项目模板初始化写入配置）、[R-3-09](#r-3-09)（在项目里安装 git 钩子）、[R-5-05](#r-5-05)（每个项目只启用一种结构能力）
- 为什么：现在模板无条件写入 CodeGraph 的 MCP 配置，选了 Graphify 的项目会同时出现两种工具。
- 审阅重点：不选 Graphify 的项目，初始化结果必须与现在逐字一致。

**目标与改动**

- 对外接口：模板初始化的预览和应用结果新增对应写入项，不新增路由。

  - 选 Graphify 时，Codex 配置块用 `graphify-mcp`，不带参数，由其默认读取项目根下的图文件。
  - `opencode.json` 中 `graphify` 项启用，`codegraph` 项禁用。
  - 项目忽略文件块增加 `graphify-out/`。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | provider 为 codegraph 或未设置 | 写入内容与现状一致 | TC-17 |
  | provider 为 graphify | 只写入 Graphify 的 MCP 项，CodeGraph 项不出现或禁用 | TC-17 |
  | 目标文件里的受管块不完整 | 报冲突，不覆盖（沿用现有处理） | TC-17 |

- 改动位置：
  1. 先写失败用例：`internal/catalog/template_initializer_test.go`：TC-17，运行确认红
  2. `internal/catalog/template_initializer.go`：受管块按 provider 选择内容，忽略块增加 `graphify-out/`；验证：TC-17
  3. `internal/catalog/template_initializer.go`：`opencode.json` 按 provider 设置两项的启用状态；验证：TC-17
  4. 在装有 Graphify 的机器上联调，确认 agent 能列出 `affected` 等工具：TC-19
  5. 运行本任务全部用例确认绿
- 实现要点：
  - 切换 provider 后再次初始化，旧工具的受管块要被替换，不能残留两套。
  - `opencode.json` 当前按模板整文件复制，要在复制后补一个字段修改，不能破坏用户手改的其他字段 [推断]。
  - Claude Code 的 MCP 配置不由模板写入，本期保持现状（D-07）。
  - 用户在受管块之外手写的 MCP 配置，Nexus 不检测也不改写，见 4.3。

**验收**

- 完成标准：[TC-17](#tc-17)（模板初始化只写入所选工具的 MCP 配置）、[TC-19](#tc-19)（agent 能通过 MCP 看到并调用 Graphify 的结构查询工具）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-3-04] 沿用项目模板初始化写入配置；[需求 R-5-05] 每个项目只启用一种，agent 能直接调用。
  - 现状：[代码 cat/template_initializer.go:300] CodeGraph 的 MCP 块写死；[代码 cat/template_initializer.go:283] 忽略块只有 `.codegraph/`；[代码 cat/template_initializer.go:505] `opencode.json` 整文件复制。
  - 差距：没有按 provider 区分的配置。
- 建议：沿用现有“受管块”机制，只让内容随 provider 变；备选是提供一份 Graphify 专用模板，维护两套文件，放弃。

<a id="t-11"></a>
#### T-11 agent 指引写明结构查询返回空时须复核

- 状态：受阻于 [D-05](#d-05)
- 前置任务：无
- 覆盖需求：[R-4-03](#r-4-03)（空结果不能当作“没有调用方”）、[R-6-08](#r-6-08)（无结果时提示“可能漏报”）、[R-7-01](#r-7-01)（Graphify 静默漏报）
- 为什么：Graphify 会静默返回空，agent 把空结果当成“没有调用方”会漏掉影响面。
- 审阅重点：这是对 AC-08“提示可能漏报”的折中做法，需要需求方在 CR-01 确认。

**目标与改动**

- 对外接口：无，仅文字规则。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 项目模板生成的 agent 指引 | 含一条规则：结构查询返回空时，不得断言没有调用方，须用原文检索或文本搜索复核 | TC-18 |

- 改动位置：
  1. 先写失败用例：`internal/catalog/template_initializer_test.go`：TC-18，运行确认红
  2. `templates/AGENTS.md`：增加上述规则，措辞不绑定具体工具；验证：TC-18
  3. 运行本任务全部用例确认绿
- 实现要点：
  - 规则文字对所有项目生效，包括 CodeGraph 项目，需在变更说明里写明。
  - 文字只写行为要求，不写 PoC 的具体数字。

**验收**

- 完成标准：[TC-18](#tc-18)（agent 指引含“结构查询返回空须复核”规则）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-6-08] 无结果时提示“可能漏报”；[需求 R-4-03] 空结果不能当作“没有调用方”。
  - 现状：Nexus 不运行 Graphify 的 MCP 服务，无法改写它的输出；[代码 templates/opencode.json:4] MCP 由客户端直接启动外部命令。
  - 差距：需求要的“提示”在 Nexus 可控范围内只能落到 agent 指引。
- 建议：用 agent 指引作为折中，并通过 CR-01 请需求方确认；备选是自己包一层 MCP 转发并补提示，范围和维护成本都更大，放弃。

## 3. 验收测试用例

### S1 原文索引

<a id="tc-01"></a>
#### TC-01 含唯一规则句的 Markdown 被建索引，按关键词查到原文和行号

- 覆盖验收：AC-01
- 验收原文：「返回含该句的原文，并带文件与行号。」
- 层级：单元
- 前置条件：临时目录里有一个含唯一规则句的 Markdown、一个 Go 文件、一个 C# 文件。
- 步骤与输入：对该目录建索引；记录索引文件的大小和修改时间；用规则句里的一个关键词查询；再用只含两个字符的词查询。
- 通过条件：返回的命中里有那个 Markdown 的相对路径、该句所在的起止行号，且文本包含完整规则句；同一文件内行号重叠的块只返回一条；查询前后索引文件的大小和修改时间不变；两个字符的词查询时 `TermsUsed` 为 0。
- 测试替身与注入点：无。
- 留存：长期，落点 `internal/sourceindex/index_test.go`。
- 执行方式：`go test ./internal/sourceindex -run TestIndexSearchFindsRuleSentence -count=1`
- 状态：可执行

<a id="tc-02"></a>
#### TC-02 只索引 Go、C#、Markdown，排除目录里的内容查不到

- 覆盖验收：[IA-02](#ia-02)
- 验收原文：无（实施内部验收）
- 层级：单元
- 前置条件：临时目录里在 `KnowledgeBase/`、`Library/` 下各放一个含同一关键词的 Markdown，另放一个 `.txt`、一个 `.js`、一个超过 `MaxFileSizeKB` 的 Go 文件，并把 `MaxFiles` 设为小于范围内文件数。
- 步骤与输入：建索引后查询该关键词。
- 通过条件：命中里不含排除目录中的文件、`.txt`、`.js` 和超大文件；范围内含同一关键词的文件被命中；索引状态标明“已截断”，已索引文件数等于 `MaxFiles`。
- 测试替身与注入点：无。
- 留存：长期，落点 `internal/sourceindex/scan_test.go`。
- 执行方式：`go test ./internal/sourceindex -run TestScanExclusions -count=1`
- 状态：基于假设 D-02

### S2 工具选择

<a id="tc-03"></a>
#### TC-03 同时启用 CodeGraph 与 Graphify 被拒绝

- 覆盖验收：AC-10
- 验收原文：「被拒绝并提示只能选一种。」
- 层级：单元
- 前置条件：三份画像，`codeGraph.provider` 分别为 `codegraph,graphify`、`bogus` 和 `graphify`。
- 步骤与输入：对每份画像调用画像校验，再通过保存画像的 HTTP 接口各提交一次。
- 通过条件：第一份被拒绝，错误文字包含“只能选一种”；第二份被拒绝，错误里含字段名 `provider`；第三份通过；被拒绝的画像没有写入磁盘。
- 测试替身与注入点：无。
- 留存：长期，落点 `internal/knowledgesync/profile_test.go`。
- 执行方式：`go test ./internal/knowledgesync -run TestProfileProviderExclusive -count=1`
- 状态：基于假设 D-06

<a id="tc-04"></a>
#### TC-04 不写 provider 时行为不变，选 graphify 时同步不取 CodeGraph 证据

- 覆盖验收：[IA-01](#ia-01)
- 验收原文：无（实施内部验收）
- 层级：集成
- 前置条件：两份画像，一份没有 `provider`，一份为 `graphify`；同步服务注入一个计数的 CodeGraph 假客户端，分别统计 `Summary` 和 `Impact` 的调用次数。
- 步骤与输入：对两个项目各执行一次非定时的同步；再对 `graphify` 项目请求 CodeGraph 的 ensure 路由，命令执行器用计数假实现。
- 通过条件：无 `provider` 的项目 `Summary` 和 `Impact` 均被调用，提案含 CodeGraph 证据；`graphify` 项目两者调用次数都为 0、提案不含 CodeGraph 证据、同步状态为成功；ensure 路由返回含“使用 Graphify”的错误，`codegraph` 命令执行次数为 0。
- 测试替身与注入点：CodeGraph 客户端接口（`Service` 的 `CodeGraph` 选项，`ks/service.go:46`）、基础设施命令执行器（`catalog/infrastructure.go:143` 处的 runner）。
- 留存：长期，落点 `internal/knowledgesync/service_test.go`。
- 执行方式：`go test ./internal/knowledgesync -run TestSyncCodeGraphByProvider -count=1`
- 状态：基于假设 D-06

### M1 原文可查与增量更新

<a id="tc-05"></a>
#### TC-05 一次改动 35 个文件后，更新不调用模型且新内容可查

- 覆盖验收：AC-02
- 验收原文：「更新过程不调用模型，60 秒内完成（假设），检索返回最新内容。」
- 层级：集成
- 前置条件：含约 800 个文件的 Go 与 Markdown 夹具目录已建好索引；测试把默认的 HTTP 传输换成计数的假传输。
- 步骤与输入：修改其中 35 个文件，各追加一条含唯一词的句子；不显式调用 `Refresh`，直接调用 `EnsureFresh`，随后查询其中 3 个唯一词。
- 通过条件：假传输收到的请求数为 0；`EnsureFresh` 耗时不超过 60 秒；3 个唯一词都能查到，且命中的是新内容。
- 测试替身与注入点：默认 HTTP 传输的计数假实现（任何出站网络请求都会被计数，包括模型调用）。
- 留存：长期，落点 `internal/sourceindex/refresh_test.go`。
- 执行方式：`go test ./internal/sourceindex -run TestRefreshThirtyFiveNoModel -count=1`
- 状态：基于假设 D-01

<a id="tc-06"></a>
#### TC-06 删除函数、改名文件后，旧符号和旧路径不再出现

- 覆盖验收：AC-03
- 验收原文：「不再返回已删除的符号和旧路径，新路径可查到。」
- 层级：单元
- 前置条件：夹具里有一个含某函数的 Go 文件，已建索引。
- 步骤与输入：删除该函数，再把文件改名，执行 `Refresh`，分别按函数名和文件内另一个符号查询；然后让一次 `Refresh` 因上下文取消而失败，再立即查询，并在 60 秒内再次调用 `EnsureFresh`。
- 通过条件：按已删除函数名查询不返回该函数；任何命中的路径都不是旧路径；按另一个符号查询返回新路径；失败后旧索引仍可查，状态为 `failed` 并带原因；60 秒内的第二次 `EnsureFresh` 没有再执行刷新。
- 测试替身与注入点：可取消的上下文、可注入的时钟。
- 留存：长期，落点 `internal/sourceindex/refresh_test.go`。
- 执行方式：`go test ./internal/sourceindex -run TestRefreshDeleteRename -count=1`
- 状态：可执行

<a id="tc-07"></a>
#### TC-07 检索接口返回含原文和行号的命中

- 覆盖验收：AC-01
- 验收原文：「返回含该句的原文，并带文件与行号。」
- 层级：集成
- 前置条件：测试项目已建好索引；之后新增一份含唯一规则句的 Markdown，不执行任何手动刷新；GBrain 假实现分两种：返回一篇文档、返回无文档；另有一次指定 `engine=fts5`。
- 步骤与输入：对三种路径各调用一次 `/api/projects/{id}/knowledge/retrieve`，请求 `maxTokens` 为 6000，查询该规则句里的关键词。
- 通过条件：三次响应的 `loadedKnowledgeMarkdown` 都含“原文命中”段，其中有该文件的相对路径、行号区间和完整规则句；旧字段 `engine`、`degraded`、`fallbackReason` 仍存在；`tokenBudget.usedTokens` 不超过 6000 且包含原文命中的用量。
- 测试替身与注入点：GBrain 协调器接口（`knowledgegraph.SearchCoordinator`）。
- 留存：长期，落点 `internal/knowledgesync/find_test.go`。
- 执行方式：`go test ./internal/knowledgesync -run TestFindKnowledgeIncludesRawHits -count=1`
- 状态：基于假设 D-08

<a id="tc-08"></a>
#### TC-08 答案不在仓库时返回无命中，不以无关内容充数

- 覆盖验收：AC-04
- 验收原文：「返回“无命中”并如实标明，不以无关内容充数。」
- 层级：集成
- 前置条件：同 TC-07 的测试项目。
- 步骤与输入：分别查询：一个在仓库中不存在的词（如随机生成的无意义字符串）；一个只有两个字符的词；索引处于 `building` 时的任意词。
- 通过条件：第一次响应明确标明“无命中”，`loadedKnowledgeMarkdown` 不含“原文命中”段，没有任何无关文件被列为命中；第二次写明“查询词少于 3 个字符”，不写“无命中”；第三次写明“原文索引尚未就绪”，不写“无命中”。
- 测试替身与注入点：同 TC-07。
- 留存：长期，落点 `internal/knowledgesync/find_test.go`。
- 执行方式：`go test ./internal/knowledgesync -run TestFindKnowledgeNoHit -count=1`
- 状态：基于假设 D-08

### M2 检索诊断

<a id="tc-09"></a>
#### TC-09 四种“没有结果”的情形在诊断里可区分

- 覆盖验收：AC-05
- 验收原文：「返回中写明所用引擎、降级原因、是否 0 命中，三者可区分。」
- 层级：集成
- 前置条件：四个测试项目：无同步配置；GBrain 无可加载文档；原文和知识库都无命中；原文索引尚在构建。
- 步骤与输入：对每个项目各发一次检索。
- 通过条件：四次响应的 `diagnostics` 互不相同：第一种的知识库原因为“knowledge sync profile not found”且 `degraded` 为真；第二种 `engine` 为 `fts5`、`degraded` 为真且原因非空；第三种 `zeroHit` 为真、`complete` 为真、`degraded` 为假；第四种 `rawIndex.state` 为 `building`、`complete` 为假、`zeroHit` 为假。
- 测试替身与注入点：GBrain 协调器接口、可控的索引状态。
- 留存：长期，落点 `internal/knowledgesync/find_test.go`。
- 执行方式：`go test ./internal/knowledgesync -run TestFindDiagnostics -count=1`
- 状态：可执行

### M3 项目组检索入口

<a id="tc-10"></a>
#### TC-10 默认只查当前项目，无命中或点名时才扩展

- 覆盖验收：AC-06
- 验收原文：「默认只查当前项目；问题含组内其他项目的标识或当前项目无命中时扩到项目组，并列出查过的项目及原因；未配置项目组时明确说明无法扩展。」
- 层级：集成
- 前置条件：项目组里有 A、B、C 三个项目，A 与 B 各有一个唯一词，C 无关。
- 步骤与输入：以 A 的身份分别查询 A 的唯一词、B 的唯一词、含项目 B 名称的问题。
- 通过条件：第一次 `searched` 只含 A，`reason` 为 `current`；第二次 A 无命中后扩展，`searched` 含 A 和 B，B 的 `reason` 为 `group-expanded`；第三次 B 的 `reason` 为 `named`；每次 `searched` 都列出了原因。
- 测试替身与注入点：项目目录和项目组由测试仓库构造。
- 留存：长期，落点 `internal/httpapi/server_test.go`。
- 执行方式：`go test ./internal/httpapi -run TestFindScopeExpansion -count=1`
- 状态：基于假设 D-09

<a id="tc-11"></a>
#### TC-11 未配置项目组时明确说明无法扩展

- 覆盖验收：AC-06
- 验收原文：「默认只查当前项目；问题含组内其他项目的标识或当前项目无命中时扩到项目组，并列出查过的项目及原因；未配置项目组时明确说明无法扩展。」
- 层级：集成
- 前置条件：项目 A 没有加入任何项目组，且查询词在 A 中没有命中。
- 步骤与输入：查询一个只在其他项目里存在的词。
- 通过条件：`notSearched` 含一条说明，文字表明“未配置项目组，无法扩展”；`zeroHit` 为真，不是静默返回空。
- 测试替身与注入点：同 TC-10。
- 留存：长期，落点 `internal/httpapi/server_test.go`。
- 执行方式：`go test ./internal/httpapi -run TestFindNoGroupStatement -count=1`
- 状态：基于假设 D-09

<a id="tc-12"></a>
#### TC-12 同名符号分属两个项目时分别列出候选

- 覆盖验收：AC-07
- 验收原文：「按项目分别列出候选，不自行择一。」
- 层级：集成
- 前置条件：项目 A、B 同在一组，各有一个同名函数（如 `Kickout`），A 中查询无命中触发扩展。
- 步骤与输入：以 A 的身份查询 `Kickout`。
- 通过条件：响应中 A 和 B 各有一个独立标题块，各自带文件路径和行号；两个块都存在，没有被合并或只保留一个。
- 测试替身与注入点：同 TC-10。
- 留存：长期，落点 `internal/httpapi/server_test.go`。
- 执行方式：`go test ./internal/httpapi -run TestFindSameNameCandidates -count=1`
- 状态：基于假设 D-09

### M4 结构查询接入

<a id="tc-13"></a>
#### TC-13 Graphify 不可用或刷新失败时同步不失败并说明原因

- 覆盖验收：[IA-03](#ia-03)
- 验收原文：无（实施内部验收）
- 层级：故障注入
- 前置条件：provider 为 graphify；命令执行器注入假实现，分别模拟找不到命令和执行超时。
- 步骤与输入：各触发一次同步；再让同一项目的两次同步几乎同时完成，执行器记录启动次数。
- 通过条件：两次同步状态都为成功；`Status` 在找不到命令时返回原因文字且包含“Python 3.11.5”；超时时旧图文件仍在，运行记录里有警告；两次几乎同时的触发只启动 1 次刷新。
- 测试替身与注入点：Graphify 命令执行器接口，参照 `CodeGraphCommandRunner`（`ks/codegraph.go:14`）。
- 留存：长期，落点 `internal/knowledgesync/graphify_test.go`。
- 执行方式：`go test ./internal/knowledgesync -run TestGraphifyUnavailableNonFatal -count=1`
- 状态：可执行

<a id="tc-14"></a>
#### TC-14 刷新后新增函数可被 Graphify 查到

- 覆盖验收：AC-08
- 验收原文：「一跳调用方的召回率和精确率达到阈值（待定，PoC 参考：能查到时 94%/100%）；无结果时提示“可能漏报”，不表述为“没有调用方”。」
- 层级：集成
- 前置条件：本机已安装 Graphify；夹具项目的 provider 为 graphify。
- 步骤与输入：在夹具里新增一个调用既有函数的新函数，触发刷新，再用 `graphify affected` 查被调函数。
- 通过条件：结果里含新增函数的名称和文件。
- 测试替身与注入点：无，使用真实 Graphify。
- 留存：长期，落点 `internal/knowledgesync/graphify_test.go`，没有 Graphify 时标“未验证”。
- 执行方式：`go test ./internal/knowledgesync -run TestGraphifyRefreshReflectsNewCaller -count=1`
- 状态：可执行

<a id="tc-15"></a>
#### TC-15 Go 夹具上采集调用方召回率和精确率

- 覆盖验收：AC-08
- 验收原文：「一跳调用方的召回率和精确率达到阈值（待定，PoC 参考：能查到时 94%/100%）；无结果时提示“可能漏报”，不表述为“没有调用方”。」
- 层级：集成
- 前置条件：本机已安装 Graphify；Go 夹具含接口调用和同名方法。
- 步骤与输入：对夹具里每个目标函数执行一跳调用方查询，与 `expected_callers.json` 逐项比对。
- 通过条件：输出每个目标的召回、精确和是否返回空，并汇总平均值；返回空的目标被单独列出，没有被计为“没有调用方”；阈值未定，不对数字做通过断言。
- 测试替身与注入点：无，使用真实 Graphify。
- 留存：长期，落点 `internal/knowledgesync/graphify_eval_test.go`，没有 Graphify 时跳过并记“未验证”。
- 执行方式：`go test ./internal/knowledgesync -run TestGraphifyGoCallers -count=1 -v`
- 状态：待阈值 D-03

<a id="tc-16"></a>
#### TC-16 C# 夹具上采集调用方召回率和精确率

- 覆盖验收：AC-09
- 验收原文：「同 AC-08，阈值待定；需先建立 C# 标准答案。」
- 层级：集成
- 前置条件：本机已安装 Graphify；C# 夹具及独立来源的标准答案（D-04）。
- 步骤与输入：同 TC-15，对象为 C# 夹具。
- 通过条件：输出每个目标的召回、精确和是否返回空，并汇总；阈值未定，不对数字做通过断言。
- 测试替身与注入点：无，使用真实 Graphify。
- 留存：长期，落点 `internal/knowledgesync/graphify_eval_test.go`，没有 Graphify 时跳过并记“未验证”。
- 执行方式：`go test ./internal/knowledgesync -run TestGraphifyCSharpCallers -count=1 -v`
- 状态：受阻于 D-04

### M5 项目级工具选择与 agent 接入

<a id="tc-17"></a>
#### TC-17 模板初始化只写入所选工具的 MCP 配置

- 覆盖验收：AC-10
- 验收原文：「被拒绝并提示只能选一种。」
- 层级：集成
- 前置条件：三个空项目目录：provider 未设置、为 `codegraph`、为 `graphify`。
- 步骤与输入：对每个目录执行模板初始化应用。
- 通过条件：前两个目录的 `.codex/config.toml` 和 `opencode.json` 与改动前逐字一致；第三个目录的 Codex 配置块里是 `graphify-mcp`，没有 `codegraph`，`opencode.json` 里 `graphify` 启用、`codegraph` 禁用，忽略文件块含 `graphify-out/`；把第三个目录的 provider 改回 `codegraph` 再初始化一次，配置块里只剩 `codegraph`，没有残留 Graphify 块。（“被拒绝并提示”由 TC-03 覆盖。）
- 测试替身与注入点：无，使用临时目录。
- 留存：长期，落点 `internal/catalog/template_initializer_test.go`。
- 执行方式：`go test ./internal/catalog -run TestTemplateInitializationProvider -count=1`
- 状态：基于假设 D-07

<a id="tc-18"></a>
#### TC-18 agent 指引含“结构查询返回空须复核”规则

- 覆盖验收：AC-08
- 验收原文：「一跳调用方的召回率和精确率达到阈值（待定，PoC 参考：能查到时 94%/100%）；无结果时提示“可能漏报”，不表述为“没有调用方”。」
- 层级：单元
- 前置条件：模板初始化产出的 agent 指引文件。
- 步骤与输入：读取产出的 `AGENTS.md`。
- 通过条件：文本里包含一条规则：结构查询返回空时不得断言没有调用方，须用原文检索或文本搜索复核。
- 测试替身与注入点：无。
- 留存：长期，落点 `internal/catalog/template_initializer_test.go`。
- 执行方式：`go test ./internal/catalog -run TestAgentGuidanceEmptyResultRule -count=1`
- 状态：受阻于 D-05

<a id="tc-19"></a>
#### TC-19 agent 能通过 MCP 看到并调用 Graphify 的结构查询工具

- 覆盖验收：AC-08
- 验收原文：「一跳调用方的召回率和精确率达到阈值（待定，PoC 参考：能查到时 94%/100%）；无结果时提示“可能漏报”，不表述为“没有调用方”。」
- 层级：联调
- 前置条件：一台装有 Graphify 和 opencode 或 Codex 的机器；项目 provider 为 graphify，已初始化并刷新过图。
- 步骤与输入：在 agent 中列出 MCP 工具，并对一个已知函数调用 `affected`。
- 通过条件：工具列表含 `affected`；对已知函数返回至少一个已知调用方。
- 测试替身与注入点：无。
- 留存：长期·人工，固定步骤由实施人在上述环境执行，结论记在验收记录。
- 执行方式：人工，步骤为列出 MCP 工具、对已知函数调用 `affected`；结论和截图记在验收记录。
- 状态：基于假设 D-07

## 4. 实施验收与出口标准

### 4.1 完成定义

- 功能：R-2-01、R-2-02、R-2-03、R-2-04、R-3-01、R-3-02、R-3-03、R-3-04、R-5-01 至 R-5-05 对应的用例通过。
- 实施内部：IA-01、IA-02、IA-03 通过。
- 决议：D-04、D-05 解除。
- 变更：CR-01 经需求方裁决并回写需求。

### 4.2 发布门槛

- 状态为“可执行”的用例必须通过。
- 状态为“基于假设”的用例，在附录 D 所列假设下通过即可；假设被推翻时按附录 D 的推翻条件重新评估。
- 状态为“待阈值”的用例只采集，不作为通过依据；阈值确认后重新执行。
- 状态为“受阻”的用例计为未通过。
- 联调用例在真机或指定环境执行；没有 Graphify 的环境里，集成用例按“未验证”处理。
- AC-08 和 AC-09 在 CR-01 裁决、阈值确定、C# 标准答案建立之前，不得在附录 A 记为通过，只能记“采集完成，未判定”；其中“提示可能漏报”部分在 CR-01 解决前保持“未验证”。

### 4.3 已知缺口

- AC-08 的阈值未定，AC-09 的标准答案未建，两者只能采集数字。
- AC-08 的“提示可能漏报”依赖 CR-01 的裁决，目前只有 agent 指引一层折中（TC-18 只检查文字规则存在，不代表 agent 一定遵守）。
- `modernc.org/sqlite` 的 trigram 分词支持、`opencode.json` 的局部修改方式都标了 [待实测]。
- 项目名称识别（T-06）只覆盖项目 ID 和名称，不处理别名。
- retrieve 路由与 knowledge/directory 路由的默认范围暂时不一致：前者默认只查当前项目，后者仍按项目组；`shadowSearchProjects` 的现有用例依赖按组默认，本期不改。
- 用户在受管块之外手写的 MCP 配置，Nexus 不检测，同一项目仍可能被手工配成两种工具；AC-10 的“被拒绝”只覆盖画像和模板初始化。
- 没有同步配置的项目，Graphify 的图不会自动更新（触发只来自同步完成），需要手工执行 `graphify update`。
- 短于 3 个字符的查询词不参与原文检索，响应会如实说明，但这类查询暂时查不到。

### 4.4 验收步骤与记录

- 验收记录文件：`docs/implementation/2026-11-30-graphify-retrieval-acceptance.md`，由实施方在执行过程中创建并逐行填写，不回写需求文档。每行字段：AC 或 IA、用例、执行命令、红证据（实现前的失败输出摘要，或“无红证据”及原因）、结果（通过 / 未通过）、证据摘要、日期。附录 A 的“证据位置”指向该文件，“状态”按记录填写。
- 收口顺序：
  1. 全部批次的任务完成，各自用例通过。
  2. 各 AC 在验收记录里全部为通过（AC-08、AC-09 须按 4.2 的限制处理）；TC-19 为固定步骤的人工验收，每次发布前重做并记录。
  3. IA-01、IA-02、IA-03 通过；D-04、D-05 解除；CR-01 收口。
  4. 按 4.2 发布门槛逐条核对，全部满足后才算本需求实施完成。
- 用例失败时先分类：实现不符合任务卡，修代码；任务卡写错但外部行为不变，只改本文受影响的任务（实现路径变更）；用户可见行为、范围或 AC 要变，提交附录 B 变更请求，受影响的任务和用例标“待复核”。

## 附录 A 追溯矩阵

| 需求编号 | 需求条目 | 任务 | 用例 | 证据位置 | 状态 |
|---|---|---|---|---|---|
| AC-01 | R-6-01 | T-01、T-04 | TC-01、TC-07 | 待验收环节填写 | 未验证 |
| AC-02 | R-6-02 | T-03 | TC-05 | 待验收环节填写 | 未验证 |
| AC-03 | R-6-03 | T-03 | TC-06 | 待验收环节填写 | 未验证 |
| AC-04 | R-6-04 | T-04 | TC-08 | 待验收环节填写 | 未验证 |
| AC-05 | R-6-05 | T-05 | TC-09 | 待验收环节填写 | 未验证 |
| AC-06 | R-6-06 | T-06 | TC-10、TC-11 | 待验收环节填写 | 未验证 |
| AC-07 | R-6-07 | T-06 | TC-12 | 待验收环节填写 | 未验证 |
| AC-08 | R-6-08 | T-07、T-08、T-09、T-10、T-11 | TC-14、TC-15、TC-16、TC-18、TC-19 | 待验收环节填写 | 未验证 |
| AC-09 | R-6-09 | T-09 | TC-16 | 待验收环节填写 | 未验证 |
| AC-10 | R-6-10 | T-02、T-10 | TC-03、TC-17 | 待验收环节填写 | 未验证 |
| R-2-01 | - | T-01、T-03、T-04 | TC-01、TC-02、TC-05、TC-06、TC-07、TC-08 | - | - |
| R-2-02 | - | T-05、T-06 | TC-09、TC-10、TC-11、TC-12 | - | - |
| R-2-03 | - | T-06 | TC-10、TC-11、TC-12 | - | - |
| R-2-04 | - | T-08、T-09 | TC-15、TC-16 | - | - |
| R-3-01 | - | T-01、T-03 | TC-01、TC-02、TC-05、TC-06 | - | - |
| R-3-02 | - | T-07、T-08 | TC-13、TC-14、TC-15 | - | - |
| R-3-03 | - | T-06 | TC-10、TC-11、TC-12 | - | - |
| R-3-04 | - | T-10 | TC-17、TC-19 | - | - |
| R-3-05 | - | T-01 | TC-01、TC-02 | - | - |
| R-3-06 | - | T-01 | TC-01、TC-02 | - | - |
| R-3-07 | - | T-02 | TC-03、TC-04 | - | - |
| R-3-08 | - | T-06 | TC-10、TC-11、TC-12 | - | - |
| R-3-09 | - | T-07、T-10 | TC-13、TC-14、TC-17、TC-19 | - | - |
| R-4-01 | - | T-07 | TC-13、TC-14 | - | - |
| R-4-02 | - | T-01 | TC-01、TC-02 | - | - |
| R-4-03 | - | T-08、T-09、T-11 | TC-15、TC-16、TC-18 | - | - |
| R-4-04 | - | T-01 | TC-01、TC-02 | - | - |
| R-4-05 | - | T-02 | TC-03、TC-04 | - | - |
| R-4-06 | - | T-02 | TC-03、TC-04 | - | - |
| R-5-01 | - | T-01、T-03、T-04 | TC-01、TC-02、TC-05、TC-06、TC-07、TC-08 | - | - |
| R-5-02 | - | T-05 | TC-09 | - | - |
| R-5-03 | - | T-06 | TC-10、TC-11、TC-12 | - | - |
| R-5-04 | - | T-07、T-08、T-09 | TC-13、TC-14、TC-15、TC-16 | - | - |
| R-5-05 | - | T-10 | TC-17、TC-19 | - | - |
| R-6-11 | - | T-08 | TC-15 | - | - |
| R-6-12 | - | T-09 | TC-16 | - | - |
| R-6-13 | - | T-03 | TC-05、TC-06 | - | - |
| R-7-01 | - | T-08、T-11 | TC-15、TC-18 | - | - |
| R-7-02 | - | T-09 | TC-16 | - | - |
| R-7-03 | - | T-06 | TC-10、TC-11、TC-12 | - | - |
| R-7-04 | - | T-02 | TC-03、TC-04 | - | - |

## 附录 B 需求变更请求和外部依赖

| 编号 | 关联决议 | 问题 | 为何超出实施范围 | 建议 |
|---|---|---|---|---|
| CR-01 | D-05 | AC-08 要求“无结果时提示‘可能漏报’”，但 Graphify 以外部 MCP 运行，Nexus 不能改写它的输出，只能控制 agent 指引文字。 | 满足原文需要自己包一层 MCP 转发，属于新增范围和维护成本，需要需求方裁决。 | 需求改为“agent 指引写明结构查询返回空时须复核，不得表述为没有调用方”；或批准 Nexus 自己包装 MCP。 |

## 附录 C 需求索引与实施内部验收

| 编号 | 类别 | 原文摘句 | 来源位置 | 需求侧编号 |
|---|---|---|---|---|
| R-2-01 | 目标 | 在下一次检索中即可得到原文，不需等模型生成 | §2<a id="r-2-01"></a> | G1 |
| R-2-02 | 目标 | 每次检索都说明查了哪些项目、为何查、是否降级 | §2<a id="r-2-02"></a> | G2 |
| R-2-03 | 目标 | 同一问题可按项目组跨项目取得结果 | §2<a id="r-2-03"></a> | G2 |
| R-2-04 | 目标 | agent 能查询调用方和影响面，Go 与 C# 项目都支持 | §2<a id="r-2-04"></a> | G3 |
| R-3-01 | 功能 | Go、C# 代码与 Markdown 文档；增删改、改名后检索同步 | §3<a id="r-3-01"></a> | 无 |
| R-3-02 | 功能 | Graphify 以 MCP 提供，Go 与 C# | §3<a id="r-3-02"></a> | 无 |
| R-3-03 | 功能 | 项目组范围、来源与降级说明、重名按项目列候选 | §3<a id="r-3-03"></a> | 无 |
| R-3-04 | 功能 | 沿用项目模板初始化写入配置（假设） | §3<a id="r-3-04"></a> | 无 |
| R-3-05 | 待定 | 其他文件类型（待确认，默认不纳入）（假设） | §3<a id="r-3-05"></a> | 无 |
| R-3-06 | 边界 | LLM 生成知识库与提案审核流程 | §3<a id="r-3-06"></a> | 无 |
| R-3-07 | 边界 | 已使用 CodeGraph 的项目保持原状（假设） | §3<a id="r-3-07"></a> | 无 |
| R-3-08 | 边界 | 项目间关系的自动推断 | §3<a id="r-3-08"></a> | 无 |
| R-3-09 | 边界 | 在项目里安装 git 钩子（假设） | §3<a id="r-3-09"></a> | 无 |
| R-3-10 | 非目标 | 文档正文的 LLM 语义抽取与概念图 | §3<a id="r-3-10"></a> | 无 |
| R-3-11 | 非目标 | 替换 CodeGraph：本期并存 | §3<a id="r-3-11"></a> | 无 |
| R-3-12 | 非目标 | 自动推断项目间关系：关系须经确认后才记录 | §3<a id="r-3-12"></a> | 无 |
| R-4-01 | 约束 | Graphify 需要 Python 3.11.5 至 3.14 运行环境 | §4<a id="r-4-01"></a> | C1 |
| R-4-02 | 约束 | Graphify 不存文档正文、不产生项目间关联（PoC 实测） | §4<a id="r-4-02"></a> | C2 |
| R-4-03 | 约束 | 空结果不能当作“没有调用方” | §4<a id="r-4-03"></a> | C3 |
| R-4-04 | 约束 | 现有知识库生成、提案审核流程和 | §4<a id="r-4-04"></a> | C4 |
| R-4-05 | 约束 | 同一项目只启用 CodeGraph 或 Graphify 其中一种结构能力（已确认） | §4<a id="r-4-05"></a> | C5 |
| R-4-06 | 待定 | 项目由谁选择、默认哪种（待确认） | §4<a id="r-4-06"></a> | C5 |
| R-5-01 | 功能 | 代码与文档的原文可被直接检索，增删改改名后及时同步，不调用模型 | §5<a id="r-5-01"></a> | M1 |
| R-5-02 | 功能 | 每次返回说明引擎、范围、命中情况和降级原因 | §5<a id="r-5-02"></a> | M2 |
| R-5-03 | 功能 | 默认当前项目，必要时扩到项目组，结果按项目标注 | §5<a id="r-5-03"></a> | M3 |
| R-5-04 | 功能 | Graphify 提供调用方、影响面查询，Go 与 C# 项目都可用 | §5<a id="r-5-04"></a> | M4 |
| R-5-05 | 功能 | 每个项目只启用一种结构能力，agent 能直接调用 | §5<a id="r-5-05"></a> | M5 |
| R-6-01 | 验收 | 返回含该句的原文，并带文件与行号 | §6<a id="r-6-01"></a> | AC-01 |
| R-6-02 | 验收 | 更新过程不调用模型，60 秒内完成（假设），检索返回最新内容 | §6<a id="r-6-02"></a> | AC-02 |
| R-6-03 | 验收 | 不再返回已删除的符号和旧路径，新路径可查到 | §6<a id="r-6-03"></a> | AC-03 |
| R-6-04 | 验收 | 返回“无命中”并如实标明，不以无关内容充数 | §6<a id="r-6-04"></a> | AC-04 |
| R-6-05 | 验收 | 返回中写明所用引擎、降级原因、是否 0 命中，三者可区分 | §6<a id="r-6-05"></a> | AC-05 |
| R-6-06 | 验收 | 默认只查当前项目；问题含组内其他项目的标识或当前项目无命中时扩到项目组，并列出查过的项目及原因；未配置项目组时明确说明无法扩展 | §6<a id="r-6-06"></a> | AC-06 |
| R-6-07 | 验收 | 按项目分别列出候选，不自行择一 | §6<a id="r-6-07"></a> | AC-07 |
| R-6-08 | 验收 | 无结果时提示“可能漏报”，不表述为“没有调用方” | §6<a id="r-6-08"></a> | AC-08 |
| R-6-09 | 验收 | 同 AC-08，阈值待定 | §6<a id="r-6-09"></a> | AC-09 |
| R-6-10 | 验收 | 被拒绝并提示只能选一种 | §6<a id="r-6-10"></a> | AC-10 |
| R-6-11 | 待定 | 达到阈值（待定，PoC 参考：能查到时 94%/100%） | §6<a id="r-6-11"></a> | AC-08 |
| R-6-12 | 待定 | 需先建立 C# 标准答案 | §6<a id="r-6-12"></a> | AC-09 |
| R-6-13 | 待定 | 60 秒内完成（假设） | §6<a id="r-6-13"></a> | AC-02 |
| R-7-01 | 风险 | Graphify 静默漏报，agent 误判“无影响” | §7<a id="r-7-01"></a> | R1 |
| R-7-02 | 风险 | C# 的准确度未知，若弱于 CodeGraph，Unity 项目只能保留 CodeGraph | §7<a id="r-7-02"></a> | R2 |
| R-7-03 | 风险 | 项目组未配置或不全，跨项目漏查 | §7<a id="r-7-03"></a> | R3 |
| R-7-04 | 风险 | 两套结构工具增加维护和认知成本 | §7<a id="r-7-04"></a> | R4 |

#### 实施内部验收（IA）

| 编号 | 类别 | 验收内容 |
|---|---|---|
| IA-01 | 实施验收 | 选 Graphify 的项目同步时不调用 CodeGraph、提案不含其证据且同步成功；未写 provider 的项目行为与现状一致<a id="ia-01"></a> |
| IA-02 | 实施验收 | 原文索引只含 Go、C#、Markdown，不含排除目录、其他扩展名和超大文件的内容<a id="ia-02"></a> |
| IA-03 | 实施验收 | Graphify 未安装或刷新失败时同步仍成功，并给出可读原因<a id="ia-03"></a> |

## 附录 D 待确认事项与决议

| 编号 | 关联需求 | 处置 | 决议或假设 | 推翻或解除条件 | 影响 | 负责人 |
|---|---|---|---|---|---|---|
| D-01 | R-6-13 | 默认假设 | 35 个文件的更新 60 秒内完成，沿用需求写明的假设值 | 在 sdk 这类大仓库实测明显超时则调整 | T-03、TC-05 | 需求方<a id="d-01"></a> |
| D-02 | R-3-05 | 默认假设 | 只索引 Go、C#、Markdown，其他类型（js、ts、lua、yaml 等）不纳入 | 需求方确认要纳入其他类型 | T-01、TC-02 | 需求方<a id="d-02"></a> |
| D-03 | R-6-11 | 默认假设 | AC-08 阈值未定前只采集召回率和精确率，不对数字做通过断言 | 需求方确认阈值后改为通过或失败判定 | T-08、TC-15 | 需求方<a id="d-03"></a> |
| D-04 | R-6-12 | 阻塞 | 缺 C# 的“谁调用谁”标准答案，来源须独立于 Graphify | 提供标准答案（编译器分析或人工标注）即可继续 | T-09、TC-16 | Unity 项目团队<a id="d-04"></a> |
| D-05 | R-6-08 | 回流变更 | “无结果时提示可能漏报”无法由 Nexus 保证，见 CR-01 | 需求方裁决 CR-01 并回写需求 | T-11、TC-18 | 需求方<a id="d-05"></a> |
| D-06 | R-4-06 | 默认假设 | 团队在 Setting.yaml 的 `codeGraph.provider` 选择，默认 `codegraph`，现有项目保持原状 | 需求方要求其他默认值或其他选择方式 | T-02、TC-03、TC-04 | 需求方<a id="d-06"></a> |
| D-07 | R-3-04 | 默认假设 | 本期只由模板写入 Codex 和 opencode 的 MCP 配置，Claude Code 由用户级配置自行添加 | 需求方要求 Nexus 也写入 Claude Code 配置 | T-10、TC-17、TC-19 | 需求方<a id="d-07"></a> |
| D-08 | R-6-01 | 默认假设 | 原文命中的 token 上限取 2500 与 `MaxTokens` 的 40% 中较小者 | 基准显示挤占知识库内容或原文被截断过多 | T-04、TC-07、TC-08 | 实施方<a id="d-08"></a> |
| D-09 | R-6-06 | 默认假设 | 当前项目原文与知识库命中数之和为 0，或问题里含组内项目 ID 或名称，即扩到项目组 | 实测误扩展或漏扩展过多则调整规则 | T-06、TC-10、TC-11、TC-12 | 实施方<a id="d-09"></a> |
