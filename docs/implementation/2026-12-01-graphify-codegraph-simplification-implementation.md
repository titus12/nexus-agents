# Nexus 知识检索简化（graphify + CodeGraph + 轻量地图）实施文档

> 2026-12-02 更新：T-06（两种结构工具并存）、D-08 已被 `docs/implementation/2026-12-02-graphify-official-integration-implementation.md` 取代；CodeGraph 已移除。其余任务不变。

> 状态：草案。输入需求：`docs/2026-12-01-graphify-codegraph-simplification-requirements.md`（草案，待确认 3 项，均不阻塞实施）。
> 本文把需求的主任务展开、编排、细化成可开工的任务，并给出验证任务的测试用例；不修改需求，需求层面的问题见附录 B。
>
> 修订（2026-12-01）：按需求 §3、M3、M6 保留 OpenWiki 生成能力，不另写一套生成器。T-10 改为用 OpenWiki 导航模式生成并转换到轻量地图，再经确定性闸门写入；T-12 的重新生成同样调用 OpenWiki。T-17 不再删除 `internal/wikicompiler`，只删除旧检索/知识图包和旧同步流程；D-06 改为 OpenWiki 的 provider 配置。此前版本中“移除 OpenWiki 生成”的表述作废。

## 概览

**做什么**：检索只依赖原文索引、graphify、CodeGraph 和一份由后台随 git 提交维护的轻量地图；地图由 OpenWiki 按导航模式生成并转换，写入前过确定性闸门；老项目在前端一键迁移；提案审核、gbrain、旧同步调度及其接口移除，OpenWiki 生成与提交触发的更新保留。

### 主任务与任务

| 主任务（得到什么结果） | 任务 | 状态 |
|---|---|---|
| S1 共享件：提交一变化就触发后台任务，连发提交只认最后一次，并保存自动任务历史 | T-01 按提交触发后台任务，新提交打断旧任务 | 基于假设 D-05 |
| S2 共享件：老配置文件在迁移前后都能读 | T-02 旧配置项出现或消失都不影响读取 | 可开工 |
| M1 检索不再依赖旧知识库：只查原文索引和地图，结构图谱随提交刷新 | T-03 检索通用类型搬出旧包；T-04 检索去掉旧引擎，只用原文索引；T-05 提交后 graphify 图自动刷新 | T-03、T-05 可开工；T-04 基于假设 D-04、D-10 |
| M2 graphify 与 CodeGraph 并存：三种 agent 都配齐两个工具和使用规则 | T-06 两种结构工具并存，配置和使用规则写入项目 | 基于假设 D-08 |
| M3 轻量地图：只存入口映射，随提交校验、修复、重写，过期不冒充权威 | T-07 地图文件格式与读写；T-08 地图校验器；T-09 地图条目参与检索并标注过期；T-10 OpenWiki 生成与重写并过写入闸门；T-11 提交后自动维护地图 | T-07、T-08、T-09 可开工；T-10 基于假设 D-02、D-06；T-11 基于假设 D-02、D-06、D-09 |
| M4 老项目一键迁移，地图可重新生成 | T-12 重新生成地图并取代旧文档；T-13 一键迁移（含前置检查与失败回退） | T-12 基于假设 D-01、D-06；T-13 基于假设 D-03 |
| M5 前端知识库页只剩迁移、重新生成、状态与诊断 | T-14 检索状态接口；T-15 前端知识库页与导入流程改造 | 可开工 |
| M6 旧体系移除（保留 OpenWiki 生成） | T-16 移除旧接口和旧接线；T-17 删除旧检索包并精简画像；T-18 清理模板、脚本和文档 | T-16、T-17 基于假设 D-10；T-18 基于假设 D-07 |

### 需要你确认的事

- 默认假设：D-01（重新生成取代 `KnowledgeBase/project/`，且要求该目录无未提交改动）、D-02（每个地图领域最多 8 条）、D-03（一键迁移按单项目）、D-04（检索返回的引擎名改为 `source-index` 与 `map`）、D-05（每 30 秒轮询 HEAD，不装 git 钩子）、D-06（地图用 OpenWiki 导航模式生成，沿用现有 OpenWiki provider 配置）、D-07（不删 Nexus 自身仓库的 `KnowledgeBase/`、`openwiki/` 和旧计划文档）、D-08（Claude Code 的 MCP 配置写 `.mcp.json`）、D-09（每次维护最多重写 20 个条目）、D-10（`directory` 移除、`global-relations` 保留）。
- 变更请求：CR-01（AC-08 补写“地图为迁移后的异步步骤，失败不回退已完成的配置与建图”）、CR-02（前一期 C5、AC-10 标注已被取代）、CR-03（引擎名取值变化与 `directory`、`global-relations` 的去留）、CR-04（AC-10 补充：知识库页可见自动任务历史）。
- 阻塞：无。

### 接入方与其他团队要做的事

- 用 graphify 的机器需装其 MCP 依赖，否则 graphify 的 MCP 启动不了；迁移前检查会逐项提示缺什么。
- 想自动生成和更新地图，需保证 OpenWiki 可用并配置其 provider；OpenWiki 不可用时检索与迁移照常，只是地图不生成。
- 前一期需求文档要标注 C5、AC-10 已被取代（CR-02），由需求方处理。

## 0. 输入基线

- 需求文档：`docs/2026-12-01-graphify-codegraph-simplification-requirements.md`（草案，待确认 3 项）。
- 输入状态：需求含 3 项待确认，均不阻塞实施，已登记为附录 D 的 D-01 至 D-03（默认假设）；用户答复的迁移失败处理已回流为 CR-01。
- 外部依赖：graphify（本机 0.9.123，含其 MCP 依赖需另装）、CodeGraph；OpenWiki（沿用现有 provider 配置，见 D-06）；前一期需求与验收记录。
- 路径简写：无。
- 代码基线：Nexus 仓库分支 `0.3/develop`，HEAD `7ec6b97`，未提交改动只有本需求文档、`internal/httpapi/knowledge_expansion_test.go`、`web/dist/assets/`。证据里的 `[代码 path:line]` 对应该版本，前面的任务改动同一文件后以符号名为准。
- 验证环境：Go 1.26.4，Node v24.14.1。构建 `go build ./...`；静态检查 `go vet ./...`；定向测试 `go test ./internal/<包> -run <用例名> -count=1`；全量 `go test ./... -count=1`；前端 `cd web && npm run test:unit`、`npm run build`。真实 graphify 与 CodeGraph 的集成用例用环境变量 `NEXUS_TEST_REAL_TOOLS=1` 打开，未打开时不执行并在验收记录里写“未验证”。人工联调用 Go 项目 `D:\workspace\src\nqp-server` 和 Unity 项目 `D:\workspace\src\rtc-client-unity-webgl-sample`，Nexus 默认地址 `http://127.0.0.1:8766`。
- 基线失败（本轮 `go test ./... -count=1` 实测）：`TestInfrastructureEndpoint`（httpapi）、`TestRetrievalEvalRegression`（knowledgebase）、`TestDeterministicPolicyIncludesRootFilesAndDirectoryDescendants`（knowledgesync）。这三个在基线已失败，不属本需求；前两个所在的包会随 M6 删减，届时用例随之删除或更新，在验收记录里单独说明。
- 外部调用超时：git 命令 15 秒（`internal/knowledgesync/git.go:179`）；graphify 刷新 180 秒、graphify 状态 30 秒（`internal/knowledgesync/graphify.go:16`）；OpenWiki 单次调用沿用 `wikicompiler` 现有超时（默认 60 分钟，见 `internal/wikicompiler/modular.go`）；graphify MCP 依赖自检 10 秒（新增，见 T-13）；提交轮询间隔 30 秒（新增，见 D-05）；取消旧任务后最多等待其退出 30 秒（新增，见 T-01）。
- 证据图例：`[需求 R-x]` 来自需求原文；`[代码 path:line]` 来自已读代码；`[协议]`、`[设计]` 来自已读的协议或设计文档；`[推断]` 为我的合理推断；`[待实测]` 需试点、真机或联调确认。

## 1. 跨任务澄清

| 编号 | 类型 | 问题 | 影响的任务 | 结论 |
|---|---|---|---|---|
| Q-01 | 划分分叉 | 一键迁移里地图生成失败（如 OpenWiki 不可用）时，整体回退，还是保留已完成的配置与建图。回退则地图生成并入迁移事务；保留则地图成为迁移后的独立异步任务 | T-12、T-13 | 地图生成是迁移后的异步步骤，失败不回退已完成的配置与建图；地图状态显示失败原因，可用“重新生成”补；需求文字对齐见 CR-01 |

## 2. 主任务展开

**开工顺序与每个任务的验收**

开工顺序由各任务的“前置任务”推出：同一批内的任务互不依赖，上一批全部验收通过后再开下一批。

| 批次 | 任务 | 说明 |
|---|---|---|
| 1 | [T-01](#t-01)、[T-02](#t-02)、[T-03](#t-03)、[T-06](#t-06)、[T-07](#t-07) | 无前置，可并行 |
| 2 | [T-04](#t-04)、[T-05](#t-05)、[T-08](#t-08) |  |
| 3 | [T-09](#t-09)、[T-10](#t-10) |  |
| 4 | [T-11](#t-11)、[T-12](#t-12) |  |
| 5 | [T-13](#t-13)、[T-14](#t-14) |  |
| 6 | [T-15](#t-15) |  |
| 7 | [T-16](#t-16) |  |
| 8 | [T-17](#t-17) |  |
| 9 | [T-18](#t-18) |  |

并行与交接：同一批内改动位置不重叠的任务，可各交给一个独立的 AI 会话或 subagent 并行，每个会话只领自己的任务卡和它的用例，按下面的完成闭环执行。改同一个文件的任务由同一个会话按编号串行做：批次 1 的 T-03 与 T-06 都改 `internal/httpapi/server.go`，串行；批次 2 的 T-04（`find.go`、`server.go`）、T-05（`service.go`、`main.go`）、T-08（`internal/knowledgemap/`）改动位置互不重叠，可并行；批次 5 的 T-13 与 T-14 都改 `server.go`，串行；T-11、T-16 都改 `main.go`，分属不同批次，按批次先后做；T-15 只改前端，可与同批的后端任务并行；T-17 与 T-04 都动 `knowledgesync` 包，分属不同批次。

下表给出每个任务做完后怎么验收：先看用例的通过条件（点用例编号跳转），再用命令执行。

| 任务 | 验收用例（标题） | 执行命令 |
|---|---|---|
| [T-01](#t-01) 按提交触发后台任务，新提交打断旧任务 | [TC-01](#tc-01) 连续提交时只保留最后一次提交的任务<br>[TC-02](#tc-02) 读取失败只影响自己，停止后无遗留任务<br>[TC-37](#tc-37) 自动任务历史按类别保存并在重启后保留 | 见用例的执行方式 |
| [T-02](#t-02) 旧配置项出现或消失都不影响读取 | [TC-03](#tc-03) 含旧配置项的 Setting.yaml 仍能读取 | 见用例的执行方式 |
| [T-03](#t-03) [轻量] 检索通用类型搬出旧知识库包 | [TC-04](#tc-04) 检索响应的字段集合保持不变 | 见用例的执行方式 |
| [T-04](#t-04) 检索去掉旧引擎，只用原文索引 | [TC-05](#tc-05) 前一期的检索回归用例仍通过<br>[TC-06](#tc-06) 项目里没有知识库目录时原文命中照常返回<br>[TC-36](#tc-36) 标准检索客户端不再依赖 directory 且端到端可用 | 见用例的执行方式 |
| [T-05](#t-05) 提交后 graphify 图自动刷新 | [TC-07](#tc-07) 提交新增调用后 graphify 图能查到新调用方<br>[TC-08](#tc-08) graphify 缺失或刷新失败时检索照常并说明原因 | 见用例的执行方式 |
| [T-06](#t-06) 两种结构工具并存，配置和使用规则写入项目 | [TC-09](#tc-09) 初始化项目时两个结构工具和使用规则都被写入<br>[TC-10](#tc-10) graphify 有结果时 agent 直接采用，不再调用 CodeGraph<br>[TC-11](#tc-11) graphify 没查到时 agent 改用 CodeGraph 核实 | 见用例的执行方式 |
| [T-07](#t-07) 地图文件格式与读写 | [TC-12](#tc-12) 地图文件往返无损，旧格式读成过期 | 见用例的执行方式 |
| [T-08](#t-08) 地图校验器 | [TC-13](#tc-13) 目标文件改名后条目跟随到新位置<br>[TC-14](#tc-14) 被删除的文件或符号使目标、条目、领域依次移除<br>[TC-15](#tc-15) 目标文件内容变化但引用有效时条目标为过期 | 见用例的执行方式 |
| [T-09](#t-09) 地图条目参与检索并标注过期 | [TC-16](#tc-16) 地图命中带过期标注，失效目标不返回 | 见用例的执行方式 |
| [T-10](#t-10) OpenWiki 生成与重写并过写入闸门 | [TC-17](#tc-17) OpenWiki 输出过闸门才写入，含不存在的路径或符号时保留原条目<br>[TC-18](#tc-18) 重复生成不新增同义领域<br>[TC-19](#tc-19) 领域条目数不超过上限<br>[TC-20](#tc-20) OpenWiki 不可用时返回明确错误且不改地图 | 见用例的执行方式 |
| [T-11](#t-11) 提交后自动维护地图 | [TC-21](#tc-21) 连续提交后最终地图对应最后一次提交<br>[TC-22](#tc-22) 提交删除或改动文件后地图自动修复，检索不再返回失效入口 | 见用例的执行方式 |
| [T-12](#t-12) 重新生成地图并取代旧文档 | [TC-23](#tc-23) 重新生成成功后新地图取代旧文档<br>[TC-24](#tc-24) 重新生成失败时旧文档原样保留<br>[TC-25](#tc-25) 目录有未提交改动或已有任务在运行时拒绝执行 | 见用例的执行方式 |
| [T-13](#t-13) 一键迁移 | [TC-26](#tc-26) 迁移前检查逐项指出缺少的依赖<br>[TC-27](#tc-27) Go 项目一键迁移成功后检索、诊断、两种结构查询可用<br>[TC-28](#tc-28) C#（Unity）项目一键迁移成功且 graphify 能查到调用方<br>[TC-29](#tc-29) 迁移中任一步失败回退到迁移前状态<br>[TC-30](#tc-30) 地图任务失败不回退迁移结果 | 见用例的执行方式 |
| [T-14](#t-14) 检索状态接口 | [TC-31](#tc-31) 状态接口给出图谱、原文索引、地图和缺失原因 | 见用例的执行方式 |
| [T-15](#t-15) 前端知识库页与导入流程改造 | [TC-32](#tc-32) 知识库页没有旧入口，有迁移、重新生成、状态和诊断 | 见用例的执行方式 |
| [T-16](#t-16) 移除旧接口和旧接线 | [TC-33](#tc-33) 旧接口返回 404，保留的接口行为不变 | 见用例的执行方式 |
| [T-17](#t-17) 删除旧检索包并精简画像（保留 OpenWiki） | [TC-03](#tc-03) 含旧配置项的 Setting.yaml 仍能读取<br>[TC-34](#tc-34) 构建依赖里没有旧检索包，项目 JSON 没有知识摘要 | 见用例的执行方式 |
| [T-18](#t-18) 清理模板、脚本和文档 | [TC-35](#tc-35) 新初始化的项目不含旧知识库技能与框架文档 | 见用例的执行方式 |

**每个任务的完成闭环**

1. 开工前：全部测试程序集能编译，存量用例通过，作为基线（已有失败见章 0）。
2. 按任务卡“完成标准”里的用例先写测试并运行，确认它因目标行为尚未实现而失败（红），失败输出摘要记为“红证据”。因编译错误、环境或夹具问题失败不算红。用例验证的是已满足的既有行为（任务卡为“核对并保持”），或属人工、联调、性能类无法自动变红的，在记录里写“无红证据”及原因。
3. 按“目标行为”和“实现要点”实现；不得扩大到“覆盖需求”之外，不得碰非目标。
4. 运行本任务的全部用例，必须全绿（绿证据）；再运行全部测试程序集，不得有新增失败。
5. 在验收记录（见 4.4）里为本任务的每个用例记一行：命令、红证据、结果、证据摘要。状态为“基于假设”的，按 4.2 在所列假设下通过即可。
6. 一个主任务的所有任务完成后，核对附录 A 里该主任务相关的 AC：对应用例全部通过，才可把该 AC 记为通过。

### S1 共享件：按提交触发的后台任务（§4 C5）

<a id="t-01"></a>
#### T-01 按提交触发后台任务，新提交打断旧任务

- 状态：基于假设 [D-05](#d-05)
- 前置任务：无
- 覆盖需求：[R-4-05](#r-4-05)（更新由 git 提交触发）、[R-6-05](#r-6-05)（新提交打断尚未完成的更新）、[R-6-10](#r-6-10)（看不到同步配置、提案审核、OpenWiki、gbrain 入口）
- 为什么：没有它，图谱刷新和地图维护没有统一的触发点，连发提交还会叠加出重复任务。
- 审阅重点：新任务必须等旧任务退出后才启动；注册时读到的 HEAD 只当基线，不触发任务。

**目标与改动**

- 对外接口：

  ```go
  type ProjectRef struct{ ID, Root string }
  type Job func(ctx context.Context, p ProjectRef, head string) error
  func NewWatcher(opts WatcherOptions) *Watcher // Clock、HeadReader、Interval、StateDir 可注入
  func (w *Watcher) Register(p ProjectRef, jobs ...Job)
  func (w *Watcher) Unregister(projectID string)
  func (w *Watcher) TriggerNow(projectID string) // 手动触发，等同出现新提交
  func (w *Watcher) WithExclusive(projectID string, fn func(ctx context.Context) error) error // 暂停并等待该项目任务，独占执行 fn，结束后补跑一次

  // 自动任务历史
  type HistoryEntry struct {
      Kind, Commit, Summary, Reason string // Kind: graph | map | regenerate | migrate
      At time.Time
      OK bool
  }
  func (h *History) Record(projectID string, e HistoryEntry)
  func (h *History) List(projectID string) map[string][]HistoryEntry // 每类最近 20 条，新的在前
  func (w *Watcher) Start(ctx context.Context)
  func (w *Watcher) Stop()
  ```

  - 每个周期对每个已注册项目读一次 HEAD，不写仓库。
  - 同一项目的任务按注册顺序依次执行；某个任务返回错误只记录日志，后面的任务和下一次触发照常。
  - 每个项目最近一次已处理的 HEAD 保存在 `StateDir` 下的小文件里，重启后据此补跑。
  - `Register` 对同一项目是替换：后一次的任务列表取代前一次，不叠加。
  - 自动任务历史按项目保存在数据目录的小文件里，每类只留最近 20 条；写文件先写临时文件再改名；只记时间、提交、结果摘要和失败原因，不记密钥和提示正文。
  - 取消旧任务后最多等待 30 秒；超时则继续启动新任务，旧任务每次落盘前检查 ctx，已取消的不再写盘。
  - HEAD 读取沿用 git 命令 15 秒超时；轮询间隔默认值见 D-05。
  - `Stop` 返回后没有遗留 goroutine。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 注册时没有已处理记录 | 当前 HEAD 记为基线，不启动任务 | TC-01 |
  | 注册时有已处理记录且与当前 HEAD 不同（进程停止期间有提交） | 补跑一次，参数为最新 HEAD | TC-01 |
  | 读到的 HEAD 与基线不同 | 以新 HEAD 启动该项目的全部任务 | TC-01 |
  | 任务运行中又读到新 HEAD | 取消运行中任务的 ctx，等其返回，再以最新 HEAD 启动；中间出现过的 HEAD 不再单独启动 | TC-01 |
  | HEAD 无变化 | 不启动任务 | TC-01 |
  | 读取 HEAD 失败 | 记录日志，本周期跳过该项目，其他项目照常 | TC-02 |
  | `Unregister` 或 `Stop` | 取消该项目（或全部）运行中的任务并等待退出 | TC-02 |
  | `WithExclusive` | 取消并等待该项目运行中的任务，期间不启动新任务；`fn` 返回后以最新 HEAD 补跑一次 | TC-02 |
  | 旧任务忽略取消、30 秒内不退出 | 继续启动新任务；旧任务之后的落盘被拒绝 | TC-01 |
  | 自动任务结束（成功、失败或被新提交打断） | 任务调用方写一条历史；每类只留最近 20 条，重启后仍在 | TC-37 |

- 改动位置：
  1. 先写失败用例：`internal/projectjobs/watcher_test.go`、`internal/projectjobs/history_test.go`：TC-01、TC-02、TC-37，运行确认红
  2. 新增 `internal/projectjobs/watcher.go`：轮询、基线与已处理 HEAD 持久化、取消并等待（上界 30 秒）、独占执行、停止；验证：TC-01、TC-02
  3. 新增 `internal/projectjobs/head.go`：`HeadReader` 接口和基于 `knowledgesync.ReadGitState` 的默认实现；验证：TC-02
  4. 新增 `internal/projectjobs/history.go`：历史记录存取、每类 20 条上限、原子写；验证：TC-37
  5. 运行本任务全部用例确认绿
- 实现要点：
  - 时钟、HEAD 读取、轮询间隔都做成注入项，测试用手动时钟推进。
  - 取消旧任务后必须等它返回才启动新任务，避免两个任务同时写 `graphify-out/` 或地图文件。
  - `Stop` 取消 ctx 后用 WaitGroup 等待所有项目循环和任务退出。
  - 任务只能靠 ctx 判断是否被打断，调用方的 job 要把 ctx 传到 OpenWiki 子进程和后续转换。
  - `TriggerNow` 的调用方：T-13 迁移完成后启动首次维护；`WithExclusive` 的调用方：T-12 重新生成。

**验收**

- 完成标准：[TC-01](#tc-01)（连续提交时只保留最后一次提交的任务）、[TC-02](#tc-02)（读取失败只影响自己）、[TC-37](#tc-37)（自动任务历史按类别保存并在重启后保留）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-6-05] 新提交打断尚未完成的更新，最终地图对应最后一次提交。[需求 R-4-05] 更新由 git 提交触发。
  - 现状：[代码 internal/knowledgesync/scheduler.go:27] 现有调度器按固定间隔轮询并依赖画像里的 Schedule，不读提交、不能打断任务；[代码 internal/knowledgesync/git.go:51] 已有读 HEAD 的 `ReadGitState`；现有运行记录绑定在同步流程的阶段和提案上，没有自动任务的简短历史。
  - 差距：缺按提交触发、最后一次为准、可打断的调度。
- 建议：新建独立小包，HEAD 读取和时钟可注入；不复用旧 `Scheduler`，因为它绑定 Schedule 画像且 M6 要删除。备选是用 git 钩子触发，被放弃：前一期已约定不在项目里装钩子。

### S2 共享件：旧配置文件读取兼容（§4 C4）

<a id="t-02"></a>
#### T-02 旧配置项出现或消失都不影响读取

- 状态：可开工
- 前置任务：无
- 覆盖需求：[R-4-04](#r-4-04)（老项目现有的 Setting.yaml 含旧体系的配置项）、[R-6-11](#r-6-11)（仍能读取）
- 为什么：老项目的 `Setting.yaml` 带旧体系的配置项，M6 删掉这些字段后若仍按严格模式解析，老项目会读不了。
- 审阅重点：未知键只告警不报错，但已知键的取值校验保持不变。

**目标与改动**

- 对外接口：

  ```go
  func ParseProfile(data []byte) (Profile, error) // 未知键忽略并产生告警，不再报错
  func ProfileWarnings(p Profile) []string        // 增加“忽略了未知配置项：…”
  ```

  - 已知键的取值校验保持不变，非法取值仍然报错。
  - 读取不写盘；保存时只写已知字段，旧键在下次保存时被丢弃。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 配置里有当前结构不认识的键（旧体系遗留） | 读取成功，告警里列出被忽略的键 | TC-03 |
  | 配置是现存项目的真实旧文件（含 openWiki、knowledgeGraph、schedule、ownership） | 读取成功，扫描限制等仍有效的值保持不变 | TC-03 |
  | 已知键取值非法 | 仍然报错，信息指明哪个键 | TC-03 |

- 改动位置：
  1. 先写失败用例：`internal/knowledgesync/profile_test.go`：TC-03，运行确认红
  2. `internal/knowledgesync/profile.go`：`ParseProfile` 把严格解码改为宽松解码，另用一次严格解码找出未知键写入告警；验证：TC-03
  3. 运行本任务全部用例确认绿
- 实现要点：
  - 宽松解码不能吞掉已知键的类型错误。
  - 告警只在读取路径产生，不写进 `Profile` 序列化结果。
  - 夹具用现存项目的真实旧 `Setting.yaml`（去掉敏感值），保存在测试数据目录。

**验收**

- 完成标准：[TC-03](#tc-03)（含旧配置项的 Setting.yaml 仍能读取）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-4-04] 老项目现有的 Setting.yaml 含旧体系的配置项，迁移后仍须能读取。
  - 现状：[代码 internal/knowledgesync/profile.go:259] 解码使用 `KnownFields(true)`，遇到未知键即报错。
  - 差距：删除旧字段后，含旧键的文件会整体读取失败。
- 建议：先放宽解析，再在 T-17 删字段，这样删字段不会破坏现存项目。备选是写迁移脚本批量改写旧文件，被放弃：需要改动用户仓库文件，风险大于收益。

### M1 检索去旧体系依赖（§5）

<a id="t-03"></a>
#### T-03 [轻量] 检索通用类型搬出旧知识库包

- 状态：可开工
- 前置任务：无
- 覆盖需求：[R-5-01](#r-5-01)（检索只依赖原文索引、graphify 和地图）
- 轻量判定：要做什么确定（把检索结果与诊断类型、上下文打包、默认 token 上限、共享模型配置读取搬到新包，行为不变）；改动范围明确（搬迁类型和函数，调用方只改导入，字段和 JSON 标签保持原样）；简短说明足够（边界规则：字段名、JSON 标签、取值语义不变；验证：全量构建，加 TC-04 对响应字段集合做比对）。
- 证据链：[需求 R-5-01] 检索只依赖原文索引、graphify 和地图，旧知识库包要在 T-17 删除；[代码 internal/knowledgebase/types.go:150] 检索结果与诊断类型定义在旧知识库包；[代码 internal/knowledgebase/query_rewrite.go:342] `SharedLLMSettings` 也在旧包；旧包要在 T-17 删除，这些必须先搬走。

**目标与改动**

- 目标行为：`RetrievalResult`、`RetrievalDiagnostics`、`NotSearchedProject`、`KnowledgeBaseState`、`KnowledgeSource`、`KnowledgeContextItem`、`ContextPackDocument`、`BuildContextPack`、`DefaultRetrieveMaxTokens`、`SharedLLMSettings` 迁到 `internal/retrieval`，字段和 JSON 标签不变。
- 改动位置：
  - 新增 `internal/retrieval/`：承接上述类型与函数
  - `internal/httpapi/testdata/retrieve_shape.json`：开工第一步，用搬迁前的代码生成并保存字段名树（TC-04 的基线）
  - `internal/knowledgebase/`：删除已搬走的定义，包内引用改为导入新包
  - `internal/knowledgesync/find.go`、`internal/httpapi/server.go`、`internal/httpapi/infrastructure_custom.go`：只改导入和限定名
  - `internal/catalog/user_skills.go`：`ParseFrontmatter` 在 catalog 内自带一份，不再依赖旧包

**验收**

- 完成标准：[TC-04](#tc-04)（检索响应的字段集合保持不变）

<a id="t-04"></a>
#### T-04 检索去掉旧引擎，只用原文索引

- 状态：基于假设 [D-04](#d-04)、[D-10](#d-10)
- 前置任务：[T-03](#t-03)（[轻量] 检索通用类型搬出旧知识库包）
- 覆盖需求：[R-5-01](#r-5-01)（检索只依赖原文索引、graphify 和地图）、[R-2-01](#r-2-01)（代码与文档原文、调用关系可直接查到）、[R-3-02](#r-3-02)（项目组跨项目检索、检索结果的诊断字段）、[R-3-06](#r-3-06)（前一期的原文索引与检索诊断）
- 为什么：现在每次检索先走旧知识库引擎再叠加原文命中，旧引擎要删，原文检索必须自己站得住。
- 审阅重点：响应字段集合不变，只有 `engine` 和 `knowledgeBase.engine` 的取值变化；项目组扩展、无命中、截断提示的行为保持。

**目标与改动**

- 对外接口：

  ```go
  func (s *Service) FindKnowledge(ctx context.Context, primary ProjectRequest, projects []ProjectRequest,
      query string, options FindOptions) (retrieval.RetrievalResult, error)
  ```

  - 签名只改返回类型的包名；`FindOptions.Engine` 删除，请求里的 `engine` 参数被忽略。
  - 读取类，不写存储；调用 `EnsureFresh` 刷新原文索引的行为保持。
  - 超时沿用请求 ctx；原文索引与 git 的超时不变。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 项目有 `Setting.yaml`，原文索引可用 | 返回原文命中（带文件、行号）；`engine=source-index`；`knowledgeBase.engine=map` | TC-05 |
  | 原文索引无命中 | 输出“无命中”，`zeroHit=true`，不拿无关内容充数 | TC-05 |
  | 项目没有 `Setting.yaml` | `knowledgeBase.reason=knowledge sync profile not found`，`degraded=true` | TC-05 |
  | 原文索引被截断 | 诊断带 `truncated`，`complete=false`，无命中提示后附截断说明 | TC-05 |
  | 默认只查当前项目；无命中或点名时扩到项目组 | 与前一期一致，并列出查过的项目和原因 | TC-05 |
  | 项目目录里没有 `KnowledgeBase/` | 原文命中照常返回 | TC-06 |
  | 用模板里的检索客户端 `find-knowledge.mjs` 查询 | 只请求 `retrieve`，不再请求 `directory`；`projectRoots` 来自 `retrieve` 返回的 `projectIds`，`entries` 为空数组；`--list-global` 等三个开关保持原样（见 D-10） | TC-36 |

- 改动位置：
  1. 先写失败用例：`internal/knowledgesync/find_test.go`：TC-05、TC-06（把含 GBrain、`engine=fts5` 分支的旧用例改写为新取值，并新增 TC-06），运行确认红
  2. `internal/knowledgesync/find.go`：去掉 `knowledgebase.Retrieve` 基线和 `knowledgegraph` 分支；`knowledgeBase` 状态在没有地图时写 `engine=map`、`reason=map not generated`；验证：TC-05、TC-06
  3. `internal/httpapi/server.go`：`findProjectKnowledge` 及其辅助去掉对旧引擎结果的拼接；验证：TC-05
  4. `internal/httpapi/knowledge_sync_test.go`：同步改写调用 `retrieve` 的用例；验证：TC-05
  5. `templates/.agents/skills/nexus-knowledge-retrieval/find-knowledge.mjs`：默认路径去掉对 `knowledge/directory` 的请求；验证：TC-36
  6. 运行本任务全部用例确认绿
- 实现要点：
  - `sources` 字段保留为空数组，不删字段。
  - `engine` 取值改为 `source-index`，`diagnostics.knowledgeBase.engine` 为 `map`，见 D-04。
  - 地图命中由 T-09 补进来；本任务不实现地图检索，只留位置。
  - 前一期的 TC-07 至 TC-12 里含 GBrain 的断言要删，不能改弱其余断言。

**验收**

- 完成标准：[TC-05](#tc-05)（前一期的检索回归用例仍通过）、[TC-06](#tc-06)（项目里没有知识库目录时原文命中照常返回）、[TC-36](#tc-36)（标准检索客户端不再依赖 directory 且端到端可用）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-5-01] 检索只依赖原文索引、graphify 和地图，诊断与项目组扩展行为不变。
  - 现状：[代码 internal/knowledgesync/find.go:104] `FindKnowledge` 总是先调用 `knowledgebase.Retrieve`；[代码 internal/knowledgesync/find.go:126] 再走 GBrain 的 `SearchCoordinator` 分支；[代码 templates/.agents/skills/nexus-knowledge-retrieval/find-knowledge.mjs:76] 检索客户端默认路径先请求 `knowledge/directory`，再请求 `retrieve`。
  - 差距：旧引擎是检索的底，需改为原文索引自己成立，并保持响应字段。
- 建议：先保持字段集合，只替换取值和来源，这样前端不受影响；检索客户端脚本在本任务里同步改，见改动位置。备选是同时改字段名，被放弃：需求写明诊断字段不动。

<a id="t-05"></a>
#### T-05 提交后 graphify 图自动刷新

- 状态：可开工
- 前置任务：[T-01](#t-01)（按提交触发后台任务）
- 覆盖需求：[R-2-01](#r-2-01)（代码与文档原文、调用关系可直接查到）、[R-4-05](#r-4-05)（更新由 git 提交触发）
- 为什么：图谱只在同步流程里刷新，同步流程要删，不加触发点图谱就永远停在建图那一刻。
- 审阅重点：刷新失败只记录、不阻断；缺依赖时给出可读原因；被新提交打断时子进程被终止。

**目标与改动**

- 对外接口：

  ```go
  func (s *Service) RefreshGraph(ctx context.Context, p ProjectRequest) (GraphStatus, error)
  ```

  - 在项目根执行 `graphify update .`，超时 180 秒，沿用现有常量。
  - 项目没有 `graphify-out/graph.json` 时不刷新（首次建图由 T-13 负责），返回当前状态。
  - 失败只返回错误和 `GraphStatus.Reason`，不影响检索；幂等，可重复调用，同一项目并发调用只跑一次。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 提交后项目已有图谱 | 刷新图谱；图中包含新增的调用关系 | TC-07 |
  | graphify 未安装或刷新失败 | 检索照常；状态里写明原因；下一次提交再试 | TC-08 |
  | 刷新中出现新提交 | 子进程随 ctx 被取消，由新任务重新刷新 | TC-08 |
  | 刷新结束（成功、失败或被打断） | 写一条 `graph` 历史：提交、结果、失败原因 | TC-08 |

- 改动位置：
  1. 先写失败用例：`internal/knowledgesync/graphify_test.go`：TC-07、TC-08，运行确认红
  2. `internal/knowledgesync/service.go`：新增 `RefreshGraph`，替代只在同步运行里调用的 `refreshStructureGraph`；验证：TC-07、TC-08
  3. `cmd/nexus-agents/main.go`：创建 `Watcher`，为每个有图谱的项目注册刷新任务；验证：TC-07
  4. 运行本任务全部用例确认绿
- 实现要点：
  - 刷新任务必须把 ctx 传给子进程，被打断时终止进程。
  - 图谱缺失时只返回状态，不在这里建图。
  - 失败信息经 `boundedText` 截断后写入状态，不写日志里的密钥类内容。

**验收**

- 完成标准：[TC-07](#tc-07)（提交新增调用后 graphify 图能查到新调用方）、[TC-08](#tc-08)（graphify 缺失或刷新失败时检索照常并说明原因）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-2-01] 代码与文档原文、调用关系可直接查到。
  - 现状：[代码 internal/knowledgesync/service.go:174] 刷新只在 `refreshStructureGraph` 里做，且只被同步运行调用（`service.go:690`、`service.go:911`）。
  - 差距：缺同步流程之外的刷新触发点。
- 建议：保留现有刷新函数的逻辑，改成独立方法并挂到提交触发。备选是在每次检索前刷新，被放弃：graphify 更新要几秒到十几秒，会拖慢检索。

### M2 graphify 与 CodeGraph 并存及使用顺序（§5）

<a id="t-06"></a>
#### T-06 两种结构工具并存，配置和使用规则写入项目

- 状态：基于假设 [D-08](#d-08)
- 前置任务：无
- 覆盖需求：[R-5-02](#r-5-02)（同一项目同时配置两者）、[R-3-01](#r-3-01)（Go 与 C#）、[R-3-03](#r-3-03)（CodeGraph 自身能力）、[R-4-02](#r-4-02)（graphify 对同名符号返回歧义、对部分符号查不到节点）、[R-4-03](#r-4-03)（graphify 与 CodeGraph 都查不到常量与字段的引用）、[R-7-01](#r-7-01)（graphify 返回非空但不全）
- 为什么：现在模板初始化只写一种结构工具，`codegraph/ensure` 还会拒绝 graphify 项目，两者无法并存，agent 也没有“graphify 优先、没查到再核实”的规则。
- 审阅重点：不覆盖用户已有的 `opencode.json`、`.codex/config.toml` 内容，只补缺的条目；规则文件要写明“graphify 返回非空但不全时不会触发核实”的已知缺口。

**目标与改动**

- 对外接口：

  ```go
  func PreviewTemplateInitialization(input TemplateInitializationInput) (TemplateInitializationPreview, error)
  func ApplyTemplateInitialization(input TemplateInitializationInput) (TemplateInitializationResult, error)
  ```

  - 签名不变；行为不再读取 `codeGraph.provider`，一律写入两个工具。
  - `POST /api/projects/{id}/codegraph/ensure` 不再因项目选了 graphify 返回 409。
  - 超时沿用现有；不新增外部调用。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 初始化一个项目 | `opencode.json` 同时启用 `codegraph` 与 `graphify`（后者命令为 `graphify-mcp --graph graphify-out/graph.json`） | TC-09 |
  | 同上 | `.codex/config.toml` 含两个受管块；`.mcp.json` 含两个服务；`.gitignore` 受管块含 `.codegraph/`、`graphify-out/`、`.mcp.json` | TC-09 |
  | 同上 | 写入 `.claude/rules/structure-query-routing.md`：graphify 默认，返回空或找不到节点才用 CodeGraph 核实，仍为空才用文本搜索；注明非空但不全不触发核实 | TC-09 |
  | 项目已有自己的 `opencode.json`、配置块被用户改过 | 只补缺的条目，不改用户已有键；受管块不完整时报冲突，不覆盖 | TC-09 |
  | 对选了 graphify 的项目调用 `codegraph/ensure` | 正常执行，不返回 409 | TC-09 |
  | agent 查某函数的调用方，graphify 有结果 | 采用 graphify 结果，不调用 CodeGraph | TC-10 |
  | graphify 返回空或 `No unique node match` | 改用 CodeGraph 核实，回答标明来源 | TC-11 |

- 改动位置：
  1. 先写失败用例：`internal/catalog/template_initializer_test.go`：TC-09（改写前一期的 provider 用例）；`internal/httpapi/server_test.go`：ensure 不再返回 409，运行确认红
  2. `internal/catalog/template_initializer.go`：去掉 `provider` 参数与 `templateInitializationProvider`，两个工具的受管块、opencode 条目、忽略块一律写入；验证：TC-09
  3. `internal/catalog/template_initializer.go`：新增 `.mcp.json` 的合并写入（只增缺失的服务）；验证：TC-09
  4. 新增 `templates/.claude/rules/structure-query-routing.md`：使用规则全文；验证：TC-09
  5. `internal/httpapi/server.go`：删除 `codegraph/ensure` 里对 `UsesGraphify` 的拒绝；验证：TC-09
  6. 运行本任务全部用例；在装有 opencode、Codex 和 Claude Code 的机器上执行 TC-10、TC-11
- 实现要点：
  - opencode 的合并沿用 `openCodeContent` 的保留未知键逻辑，不要整文件重写。
  - `.mcp.json` 的 `graphify` 服务命令同样带 `--graph graphify-out/graph.json`，相对项目根。
  - 规则文件的措辞照 sample 项目已验证的版本，不要加需求没有的约束。
  - Claude Code 读取 `.mcp.json` 为 `[推断]`，见 D-08，联调时确认。

**验收**

- 完成标准：[TC-09](#tc-09)（初始化项目时两个结构工具和使用规则都被写入）、[TC-10](#tc-10)（graphify 有结果时 agent 直接采用）、[TC-11](#tc-11)（graphify 没查到时 agent 改用 CodeGraph 核实）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-5-02] 同一项目同时配置两者；调用方、影响面、接口实现先用 graphify，没查到才用 CodeGraph 核实。
  - 现状：[代码 internal/catalog/template_initializer.go:376] 初始化按 provider 只写一种；[代码 internal/httpapi/server.go:907] `codegraph/ensure` 对 graphify 项目返回 409；sample 项目已手工配成并存，`opencode mcp list` 显示两者均连接 [待实测，仅 opencode]。
  - 差距：缺并存的配置写入、`.mcp.json`、使用规则文件和 `ensure` 的放行。
- 建议：以 sample 项目已验证的配置为模板，两个工具都默认启用。备选是保留 provider 并增加 `both` 取值，被放弃：需求已取消互斥，多一层配置没有收益。

### M3 轻量地图及后台维护（§5）

<a id="t-07"></a>
#### T-07 地图文件格式与读写

- 状态：可开工
- 前置任务：无
- 覆盖需求：[R-5-03](#r-5-03)（只存“问题 → 文件 + 符号 + 用途”）、[R-2-02](#r-2-02)（地图保持轻量）
- 为什么：地图是后面校验、检索、重写的共同对象，没有稳定的文件格式，几个任务各读各的会互相不一致。
- 审阅重点：条目带稳定 ID、状态和生成时的提交；旧格式条目读成“未验证”，不是“新鲜”；保存带版本比对，防止覆盖用户手改。

**目标与改动**

- 对外接口：

  ```go
  // 包 internal/knowledgemap
  type Target struct{ Path, Symbol, Kind, Purpose, Hash string } // Kind: source | test
  type Entry struct {
      ID, Title, Status, Basis string // Status: fresh | stale
      Queries, SearchText []string
      Targets []Target
  }
  type Domain struct{ ID, Description, Revision string; Entries []Entry }
  func Load(projectRoot string) ([]Domain, error)
  func SaveDomain(projectRoot string, d Domain, expectedRevision string) error // 版本不符返回 ErrConflict
  ```

  - 文件位置为 `KnowledgeBase/project/domains/<domain-id>/index.md`，内容只有 YAML front matter，无叙述正文。
  - `Revision` 是读取时文件内容的 sha256，`SaveDomain` 在版本不符时不写入。
  - `SaveDomain` 同时更新 `KnowledgeBase/project/index.md` 的领域列表；不改其他文件。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 读取带 `id`、`status`、`basis`、目标 `hash` 的新格式 | 原样读出 | TC-12 |
  | 读取旧导航格式（无 `id`、`status`、`basis`、`hash`） | 条目读为 `stale`，ID 由标题生成稳定短名 | TC-12 |
  | 读取没有 `navigation` 的旧叙述文档 | 忽略，不报错 | TC-12 |
  | 保存后再读取 | 结果与保存前一致（往返无损） | TC-12 |
  | 保存时文件已被他人改过（版本不符） | 返回 `ErrConflict`，不写入 | TC-12 |

- 改动位置：
  1. 先写失败用例：`internal/knowledgemap/map_test.go`：TC-12，运行确认红
  2. 新增 `internal/knowledgemap/types.go`：类型与常量；验证：TC-12
  3. 新增 `internal/knowledgemap/store.go`：`Load`、`SaveDomain`、旧格式兼容；验证：TC-12
  4. 运行本任务全部用例确认绿
- 实现要点：
  - 旧格式与新格式的差别只在新增字段，解析用同一结构，缺字段按旧格式处理。
  - 保存只写本包识别的字段，文件头加 `managedBy: nexus-map`，便于区分手写文档。
  - 路径统一用正斜杠，不带盘符，不允许 `..`。
  - 写文件先写同目录临时文件再改名；`index.md` 的领域列表是派生内容，每次保存按目录重新生成，不做版本比对，用户对它的手改会被覆盖。
  - `KnowledgeBase/project/index.md` 本身也带 `managedBy: nexus-map`，否则重新生成的前置检查会把它当成手写文档而拒绝替换；读取领域时跳过这个根索引文件。

**验收**

- 完成标准：[TC-12](#tc-12)（地图文件往返无损）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-5-03] 只存“问题 → 文件 + 符号 + 用途”，随提交校验、修复、重写。
  - 现状：[代码 internal/wikicompiler/navigation.go:1] 旧导航格式由 OpenWiki 生成，条目没有 ID、状态和生成时提交；nqp-server 现有 21 篇导航型文档每篇 4 至 6 条 [待实测，来自本机抽样]。
  - 差距：缺条目级版本标记和带版本比对的保存。
- 建议：沿用旧导航格式的字段名并增加几个字段，保证旧文件可读。备选是另起一种 JSON 文件，被放弃：现有文件和 agent 习惯都是 Markdown front matter。

<a id="t-08"></a>
#### T-08 地图校验器

- 状态：可开工
- 前置任务：[T-07](#t-07)（地图文件格式与读写）
- 覆盖需求：[R-5-03](#r-5-03)（只存“问题 → 文件 + 符号 + 用途”）、[R-6-04](#r-6-04)（后台校验后）、[R-6-06](#r-6-06)（条目标为过期并排队重写）
- 为什么：地图引用的文件和符号会随代码增删改名；不机械校验，失效入口会一直留在地图里被检索返回。
- 审阅重点：符号只做文本存在性检查，不判断语义；条目只有在没有任何有效目标时才删除。

**目标与改动**

- 对外接口：

  ```go
  type Change struct{ From, To string } // To 为空表示删除
  type Validator struct {
      Root, Head string
      Changes func(ctx context.Context, base, head string) ([]Change, error)
  }
  func (v Validator) Validate(ctx context.Context, d Domain) (Domain, Report, error)
  ```

  - 只读文件和 git，不写盘；调用方决定是否保存。
  - 每个目标文件每次校验只读一次；git 读取沿用 15 秒超时。
  - 纯本地计算，不调用模型。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 目标文件在、符号在、内容哈希未变 | 条目保持 `fresh` | TC-13 |
  | 目标文件被改名（git 报告重命名） | 目标路径改为新路径；内容哈希未变则保持 `fresh`，变了则标 `stale` | TC-13 |
  | 目标文件被删除且无重命名 | 删除该目标 | TC-14 |
  | 文件在但符号已找不到 | 删除该目标 | TC-14 |
  | 文件和符号都在但内容哈希变了 | 条目标 `stale`，目标保留 | TC-15 |
  | 条目的目标全部被删除 | 删除该条目；领域没有条目时删除该领域 | TC-14 |
  | 目标文件改名，但符号在新文件里找不到 | 删除该目标 | TC-14 |
  | 条目原为 `stale`，文件内容哈希未变 | 仍为 `stale`，不会因哈希未变变回 `fresh` | TC-15 |
  | 旧格式条目（无 `Basis` 或目标无 `Hash`） | 内容比较按“已变化”处理，条目为 `stale`；目标文件缺失时用最近 200 个提交里的重命名记录查找新位置，找不到再删除目标 | TC-13 |
  | 取 git 变更失败（`Basis` 已不存在、历史被改写） | `Validate` 不整体失败：改名无法跟随，缺失的目标按删除处理，`Report.RenameUnknown` 计数 | TC-14 |

- 改动位置：
  1. 先写失败用例：`internal/knowledgemap/validate_test.go`：TC-13、TC-14、TC-15，运行确认红
  2. 新增 `internal/knowledgemap/validate.go`：校验与修复；验证：TC-13、TC-14、TC-15
  3. 运行本任务全部用例确认绿
- 实现要点：
  - 重命名按条目的 `Basis` 到 `Head` 之间的净变化查找（改名链 A→B→C 取 A→C）；无 `Basis` 的旧格式条目改用最近 200 个提交里的重命名记录，上界 200。
  - 同路径删除后重建按内容哈希判断；哈希是文件内容的 sha256，读工作区文件，不依赖 git；`Basis` 取 HEAD，工作区有未提交改动的文件口径不同，见已知缺口。
  - 一个条目有多个目标时，任一目标变化则整条标 `stale`，重写按整条进行。
  - 符号取点号分隔的最后一段，用词边界匹配，C# 的 `Class.Method` 也能命中。
  - `Kind: test` 的目标同样校验，缺失同样删除。

**验收**

- 完成标准：[TC-13](#tc-13)（目标文件改名后条目跟随到新位置）、[TC-14](#tc-14)（被删除的文件或符号使目标、条目、领域依次移除）、[TC-15](#tc-15)（目标文件内容变化但引用有效时条目标为过期）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-6-04] 后台校验后，改名的条目指向新位置，找不到的条目移除；[需求 R-6-06] 目标文件已变化但引用仍有效时标过期。
  - 现状：[代码 internal/knowledgesync/git.go:130] `DiffCommitted` 已能返回带重命名的变更列表，可由调用方注入；地图校验现状没有。
  - 差距：缺确定性的路径、符号、内容变化检查。
- 建议：校验器只依赖注入的 git 变更函数，不直接导入 `knowledgesync`，避免循环依赖。备选是用图谱查符号，被放弃：文本检查对 Go 与 C# 通用且不依赖 graphify 是否可用。

<a id="t-09"></a>
#### T-09 地图条目参与检索并标注过期

- 状态：可开工
- 前置任务：[T-04](#t-04)（检索去掉旧引擎）、[T-07](#t-07)（地图文件格式与读写）
- 覆盖需求：[R-5-01](#r-5-01)（检索只依赖原文索引、graphify 和地图）、[R-6-04](#r-6-04)（后台校验后）、[R-6-06](#r-6-06)（条目标为过期并排队重写）、[R-7-02](#r-7-02)（地图过期窗口内被当作权威答案）
- 为什么：地图有价值的前提是能被检索到；过期窗口里的条目不加标注，会被当成权威答案。
- 审阅重点：目标文件在检索当下已不存在的入口直接不返回；过期标注只在条目为 `stale` 或旧格式时出现。

**目标与改动**

- 对外接口：

  ```go
  func Search(domains []Domain, query string, limit int) []Hit // Hit{Domain, Entry, Score}
  func SearchUnits(query string) []string                      // 从 sourceindex 导出，供地图复用
  ```

  - 读取类，不写盘；对目标路径只做存在性检查（`os.Stat`）。
  - 默认最多返回 5 条，计入同一个 token 预算，先于原文命中输出。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 查询词命中条目的问题、标题或要点 | 返回 `## 地图命中`：条目标题、各目标的 `路径::符号` 与用途 | TC-16 |
  | 条目是 `stale` 或旧格式 | 标题后加“（可能过期）”及原因 | TC-16 |
  | 条目的某个目标文件当前不存在 | 该目标不返回，条目加“（部分入口已失效）” | TC-16 |
  | 条目被重写为 `fresh` 之后 | 不再带过期标注 | TC-16 |
  | 命中条目数 | 写入 `diagnostics.searched[].hits.knowledge` | TC-16 |

- 改动位置：
  1. 先写失败用例：`internal/knowledgesync/find_test.go`：TC-16，运行确认红
  2. `internal/sourceindex/index.go`：把 `searchUnits` 导出为 `SearchUnits`；验证：TC-16
  3. 新增 `internal/knowledgemap/search.go`：按分词单元匹配条目；验证：TC-16
  4. `internal/knowledgesync/find.go`：读取地图、生成“地图命中”段并计入预算和诊断；验证：TC-16
  5. 运行本任务全部用例确认绿
- 实现要点：
  - 匹配范围是 `Queries`、`Title`、`SearchText`，不匹配目标路径。
  - 项目没有地图时，诊断 `knowledgeBase.reason` 写“map not generated”，不报错。
  - 渲染文字里的路径统一用正斜杠，便于 agent 直接读取。

**验收**

- 完成标准：[TC-16](#tc-16)（地图命中带过期标注）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-6-06] 期间被检索到时带“可能过期”标注。
  - 现状：[代码 internal/sourceindex/index.go:568] 分词函数 `searchUnits` 未导出；[代码 internal/knowledgesync/find.go:297] 原文命中段已有 token 预算机制。
  - 差距：检索路径里没有地图，也没有过期标注。
- 建议：复用原文索引的分词，保持中文与标识符的切分一致。备选是给地图另建一份全文索引，被放弃：条目总量只有几十到几百条，内存匹配足够。

<a id="t-10"></a>
#### T-10 OpenWiki 生成与重写并过写入闸门

- 状态：基于假设 [D-02](#d-02)、[D-06](#d-06)
- 前置任务：[T-07](#t-07)（地图文件格式与读写）、[T-08](#t-08)（地图校验器）
- 覆盖需求：[R-5-03](#r-5-03)（只存“问题 → 文件 + 符号 + 用途”）、[R-6-06](#r-6-06)（条目标为过期并排队重写）、[R-6-07](#r-6-07)（同一主题只有一个地图领域）、[R-8-02](#r-8-02)（每个地图领域的条目数上限）、[R-3-04](#r-3-04)（文档正文的语义抽取）、[R-7-03](#r-7-03)（地图描述的语义随代码漂移）
- 为什么：地图的描述语义只有生成器能写；不过确定性闸门，幻觉路径和重复领域会直接进入地图。需求明确保留 OpenWiki 生成，不另写一套生成器。
- 审阅重点：闸门是唯一的写入口；OpenWiki 生成或转换失败时现有地图不动；新领域必须不与已有领域重合；OpenWiki 的导航输出要转换成新地图格式后才能落盘。

**目标与改动**

- 对外接口：

  ```go
  // 包 internal/wikicompiler：保留 OpenWiki，新增不依赖 knowledgemap 的导航 API。
  type PlannedDomain struct{ Slug, Title, Summary string; Paths []string }
  func (o *OpenWiki) PlanNavigation(ctx context.Context, input CompileInput) ([]PlannedDomain, error)
  func (o *OpenWiki) GenerateNavigation(ctx context.Context, input CompileInput, plan PlannedDomain) (GeneratedBundle, error)
  func (o *OpenWiki) RewriteNavigation(ctx context.Context, input CompileInput, slug string, affected []string) (GeneratedBundle, error)

  // 包 internal/knowledgemap：导航输出 -> 地图领域 -> 闸门。
  type DomainRef struct{ ID, Description string }
  type DomainPlan struct{ ID, Description string; Paths []string }
  type NavigationRequest struct {
      ProjectID, ProjectRoot, Revision, Language string
      Candidates []string
      Existing   map[string][]byte // 现有导航页，交给 OpenWiki 复用主题
      Affected   []string
      Timeout    time.Duration
  }
  type NavigationBundle struct {
      Files    map[string][]byte // openwiki/domains/<slug>/domain.md
      Warnings []string
  }
  type Navigator interface {
      Generate(ctx context.Context, request NavigationRequest) (NavigationBundle, error)
      Rewrite(ctx context.Context, request NavigationRequest, domain Domain, staleIDs []string) (NavigationBundle, error)
  }
  var ErrNavigatorNotConfigured = errors.New("OpenWiki navigator is not configured")

  type Generator struct {
      Root string
      Head string
      Navigator Navigator
      Existing []Domain
      Cap int
  }
  func (g *Generator) GenerateDomains(ctx context.Context, existing []DomainRef) ([]Domain, error)
  func (g *Generator) RewriteEntries(ctx context.Context, d Domain, staleIDs []string) (Domain, error)
  func Gate(root string, d Domain, existing []Domain, cap int) error
  ```

  - 生成与重写只调用 OpenWiki 导航模式（`Navigation: true`），沿用 `internal/wikicompiler` 的 provider 配置（见 D-06）；不再新增直连模型客户端。
  - `internal/knowledgesync/openwiki_navigator.go` 提供 `knowledgemap.Navigator` 的实现：把 `NavigationRequest` 转成 `wikicompiler.CompileInput`，把 `PlannedDomain` 映射为 `DomainPlan`，把 OpenWiki 的导航页转成 `NavigationBundle`；该适配层不写盘。
  - 候选文件范围与原文索引完全一致（同样的扩展名 `.go`、`.cs`、`.md`、`.markdown`，同样的排除目录，同样的 `maxFileSizeKB` 与 `maxFilesPerRun`）；`ScanManifest`、提示里的文件树和图谱节点只取候选范围内的，`Gate` 也只认这个范围。
  - OpenWiki 的规划与单领域生成超时沿用 `wikicompiler` 现有配置（默认 60 分钟）；重试与修复沿用 OpenWiki 导航模式的修复回路。
  - 生成是幂等的（只生成内容，不写 `KnowledgeBase/project/`）；落盘由调用方经 `SaveDomain` 完成。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | OpenWiki 输出的目标路径不存在，或符号在文件里找不到 | 转换阶段丢弃该目标或该条目并记告警；同一领域仍有合法条目时继续写入，全部无效则该领域不写入，原条目保留 | TC-17 |
  | OpenWiki 输出把 Markdown 标题或带空格的短语当作符号 | 非标识符符号按空符号处理（文档入口不要求符号），不因此拒绝整个领域 | TC-17 |
  | 新领域的目标文件中有不低于 50% 已被某个已有领域引用（交集 ÷ 新领域的目标文件数） | 拒绝新建，把其条目并入该已有领域；并入后超过上限的部分丢弃并记告警 | TC-18 |
  | 一个领域的条目数超过上限（默认 8，见 D-02） | 保留 OpenWiki 输出里靠前的条目，丢弃其余，并在任务结果里记告警；规划提示要求 OpenWiki 按重要性从高到低排序 | TC-19 |
  | OpenWiki 不可用或 provider 未配置 | 返回 `ErrNavigatorNotConfigured`，错误信息列出缺什么，现有地图不动 | TC-20 |
  | 目标文件存在但不在候选范围（如 `Packages/`、`Library/`、`KnowledgeBase/`、`graphify-out/`，或扩展名、大小、数量不符） | 转换阶段丢弃该目标；`ScanManifest` 里不出现这些文件 | TC-17 |
  | OpenWiki 输出的导航页超过 6,144 字节或结构不合法 | 使用 OpenWiki 导航模式的修复回路；修复后仍不合法则该领域不写入，原条目保留 | TC-17 |
  | OpenWiki 的规划清单里出现候选范围外的路径或同一路径重复 | 只有这些路径被丢弃并记告警，其余领域与路径继续；某领域因此没有可用路径时丢弃该领域；全部丢弃才报错 | TC-17 |
| 通过闸门 | 条目 `Status=fresh`，`Basis` 为当前 HEAD，目标 `Hash` 为文件内容 sha256 | TC-17 |

- 改动位置：
  1. 先写失败用例：`internal/knowledgemap/generate_test.go`：TC-17、TC-18、TC-19、TC-20（用实现 `Navigator` 的假 OpenWiki，不调用真实 OpenWiki、不走真实网络），运行确认红
  2. 恢复并保留 `internal/wikicompiler`：`navigation.go`、`modular.go`、`openwiki.go`、`process_*`；新增不依赖 knowledgemap 的导航 API（`PlanNavigation`、`GenerateNavigation`、`RewriteNavigation`）；验证：TC-17、TC-20
  3. `internal/sourceindex/scan.go`：新增导出 `ScanFiles`，返回与原文索引相同的候选文件；验证：TC-17
  4. 新增 `internal/knowledgemap/gate.go`：路径、符号、条目数、领域重合检查；验证：TC-17、TC-18、TC-19
  5. 新增 `internal/knowledgemap/navigate.go`：组装 `NavigationRequest`（已有领域、候选清单、现有导航页）、解析 OpenWiki 导航页、转换为 `Domain`（ID/status/basis/hash）、丢弃无效目标、调用 `Gate`；新增 `internal/knowledgesync/openwiki_navigator.go`：把 `Navigator` 适配到 `wikicompiler.OpenWiki`，OpenWiki 不可用时返回 `ErrNavigatorNotConfigured`；验证：TC-17、TC-18、TC-19、TC-20
  6. `cmd/nexus-agents/main.go`、`cmd/nexus-agents/knowledge_jobs.go`：把地图生成器接线从共享模型改为 OpenWiki Navigator/Generator；验证：`go build ./...`
  7. 运行本任务全部用例确认绿
- 实现要点：
  - 转换时 `Domain.ID` 优先用 OpenWiki 规划的 slug，其次用导航页标题生成稳定短名；同一输入重复生成 ID 不变。
  - 符号只接受标识符（字母、数字、`_`、`.`、`$`、`<`、`>`、`` ` ``）；带空格、标题或句子的符号按空符号处理。代码目标仍必须能验证符号存在。
  - 已有导航页通过 `Existing` 交给 OpenWiki，提示里必须带已有领域 ID 与标题，并要求复用；闸门的重合度检查是兜底，不依赖 OpenWiki 听话。
  - 路径检查必须限制在项目根内，拒绝 `..` 和绝对路径。
  - 导航输出跟随项目语言：`Generator.Language` 由 `KnowledgeBase/Setting.yaml` 的 `knowledge.language` 提供（`knowledgesync.MapLanguage`），缺省或留空一律按 `zh-CN`（`knowledgemap.DefaultLanguage`）；标题、摘要、purpose、queries 和 searchText 都用该语言书写，代码标识符、符号和路径保留原文。检索把中文提问切成三字窗口再做子串匹配，英文 searchText 对中文提问没有贡献。
  - `normalizeProfile` 把空的 `knowledge.language` 补成 `zh-CN`，保证迁移/导入项目时 `SaveProfile` 写回的是显式中文，而不是空值；新建项目走 `DefaultProfile()`，模板 `templates/KnowledgeBase/Setting.yaml` 同为 `zh-CN`。
  - 提示词变化要同时升 `navigationContractVersion`，否则 Domain 缓存会按旧提示词的结果直接复用。
  - 日志不得包含 provider 密钥和完整提示正文。
  - 用户点“重新生成”时忽略已缓存的规划清单（同一提交的旧清单可能已经过时），重新规划；已完成领域的缓存仍按新清单里的 slug 复用。
  - 领域合并只看目标文件重合，不判断语义，是兜底规则，不保证消除所有同义领域，见已知缺口。

**验收**

- 完成标准：[TC-17](#tc-17)（OpenWiki 输出过闸门才写入）、[TC-18](#tc-18)（重复生成不新增同义领域）、[TC-19](#tc-19)（领域条目数不超过上限）、[TC-20](#tc-20)（OpenWiki 不可用时返回明确错误且不改地图）

**依据与取舍**

- 证据链：
  - 需求：需求 §3 非目标“不另写一套生成器：生成与维护继续用 OpenWiki，只收紧产出范围与大小”；M3“OpenWiki 生成与维护”；M6“保留 OpenWiki 生成与提交触发的更新”。
  - 现状：[代码 internal/wikicompiler/navigation.go:1] 已有 OpenWiki 导航模式；[代码 internal/wikicompiler/modular.go:1] 已有按领域规划和单领域生成；nqp-server 的 31 篇文档只有约 8 个主题 [推断，按名称与描述归并]。
  - 差距：旧输出是导航页并进入提案流程，缺“导航页 → 轻量地图 → 确定性闸门”的转换和自审。
- 建议：保留 OpenWiki，新增导航输出到地图的转换和闸门；不新增直连模型生成器。备选是直接 HTTP 调用模型，被放弃：需求明确要求继续用 OpenWiki。

<a id="t-11"></a>
#### T-11 提交后自动维护地图

- 状态：基于假设 [D-02](#d-02)、[D-06](#d-06)、[D-09](#d-09)
- 前置任务：[T-01](#t-01)（按提交触发后台任务）、[T-08](#t-08)（地图校验器）、[T-10](#t-10)（OpenWiki 生成与重写并过写入闸门）
- 覆盖需求：[R-5-03](#r-5-03)（只存“问题 → 文件 + 符号 + 用途”）、[R-6-04](#r-6-04)（后台校验后）、[R-6-05](#r-6-05)（新提交打断尚未完成的更新）、[R-6-06](#r-6-06)（条目标为过期并排队重写）
- 为什么：没有它地图只是一次性产物，会重蹈旧文档过期的覆辙。
- 审阅重点：校验和修复先落盘，重写再慢慢排队；被新提交打断后，没重写完的条目保持 `stale`，不留半写文件。

**目标与改动**

- 对外接口：

  ```go
  func MaintainMapJob(deps MaintainDeps) projectjobs.Job
  type MaintainDeps struct { Validator ValidatorFactory; Generator GeneratorFactory; Status StatusSink }
  ```

  - 作为 `Watcher` 的任务注册，每次提交触发一次。
  - 校验结果每个领域立即保存；重写按领域保存，每次保存带版本比对。
  - OpenWiki 调用沿用其现有超时与导航修复回路；任务可被取消，取消后不写入未完成的领域。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 提交删除或改名了地图引用的文件 | 校验后地图被修复或移除失效条目，之后检索不返回失效入口 | TC-22 |
  | 目标文件内容变化 | 条目标 `stale`，排队重写；重写通过闸门后变回 `fresh` | TC-22 |
  | 连续多次提交，任务未完成 | 前一次任务被取消，最终地图的 `Basis` 为最后一次提交 | TC-21 |
  | OpenWiki 不可用或 provider 未配置 | 只做校验、修复、标 `stale`，跳过重写；状态里写明原因 | TC-22 |
  | 保存时发现用户手改了文件（版本不符） | 跳过该领域，下一次提交再试 | TC-21 |
  | 一次任务里 `stale` 条目超过 20 个（见 D-09） | 按稳定顺序只重写前 20 个，其余保持 `stale`，下一次任务继续；本次失败的条目在同一任务内不重试 | TC-22 |
  | 任务结束（成功、失败或被新提交打断） | 写一条 `map` 历史：提交；修复、移除、标过期、重写的条目数；因版本不符跳过的领域数；因超过 20 条留待下次的数量；失败原因 | TC-22 |

- 改动位置：
  1. 先写失败用例：`internal/knowledgemap/maintain_test.go`：TC-21、TC-22（临时 git 仓库、假 OpenWiki 导航生成器、手动时钟），运行确认红
  2. 新增 `internal/knowledgemap/maintain.go`：校验、保存、重写、状态记录；验证：TC-21、TC-22
  3. `cmd/nexus-agents/main.go`：为已有地图的项目向 `Watcher` 注册 `MaintainMapJob`；验证：TC-22
  4. 运行本任务全部用例确认绿
- 实现要点：
  - 先校验再重写；校验保存后检索立即生效，不等重写完成。
  - 任务取消时当前领域要么完整保存要么不保存，不写半截文件。
  - 重新生成（T-12）通过 `WithExclusive` 独占该项目，期间提交不丢，独占结束后调度器自动补跑一次维护。
  - 地图文件由 Nexus 写入，不自动提交；工作区里会出现未提交的地图改动，由使用者决定何时提交。
  - “排队”指条目保持 `stale`，没有单独的队列实体；被打断后下一次任务按稳定顺序继续。

**验收**

- 完成标准：[TC-21](#tc-21)（连续提交后最终地图对应最后一次提交）、[TC-22](#tc-22)（提交删除或改动文件后地图自动修复）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-6-05] 新提交打断尚未完成的更新，最终地图对应最后一次提交。
  - 现状：[代码 internal/knowledgesync/service.go:951] 现有 `CheckUpdates` 是整套同步流程，要产出提案并等审核；没有只做校验和增量重写的路径。
  - 差距：缺轻量的“校验、修复、排队重写”流水线。
- 建议：校验先落盘、重写后落盘，两段独立保存。备选是整个流水线结束才保存一次，被放弃：被打断时校验成果也会丢，失效入口会继续被检索返回。

### M4 老项目一键迁移与重新生成（§5）

<a id="t-12"></a>
#### T-12 重新生成地图并取代旧文档

- 状态：基于假设 [D-01](#d-01)、[D-06](#d-06)
- 前置任务：[T-01](#t-01)（按提交触发后台任务）、[T-10](#t-10)（OpenWiki 生成与重写并过写入闸门）
- 覆盖需求：[R-5-04](#r-5-04)（写入配置、建图、写入 agent 配置与使用规则、按新方式生成地图）、[R-6-09](#r-6-09)（按新方式重建地图）、[R-8-01](#r-8-01)（重新生成成功后取代旧文档、失败时保留）、[R-7-04](#r-7-04)（迁移或重新生成误删旧文档）
- 为什么：老项目的旧文档要换成轻量地图，又不能因为生成失败而丢掉旧文档。
- 审阅重点：先写暂存目录、通过闸门后才替换；替换前要求 `KnowledgeBase/project/` 无未提交改动；替换失败要能还原。

**目标与改动**

- 对外接口：

  ```go
  // POST /api/projects/{id}/knowledge/map/regenerate
  //   202 {"jobId":"..."}   409 已有任务在运行，或 KnowledgeBase/project 有未提交改动
  func (s *Service) RegenerateMap(ctx context.Context, p ProjectRequest) (JobRef, error)
  // GET /api/projects/{id}/knowledge/map/replace-preview -> 200 {"total":0,"files":[{"path":"","managedBy":""}]}
  func (s *Service) ReplacePreview(ctx context.Context, p ProjectRequest) (ReplacePreview, error) // 只读，不写任何文件
  ```

  - 异步：接口立即返回任务 ID，进度和结果由 T-14 的状态接口给出。
  - 写入分两步：先写暂存目录，通过闸门后再替换 `KnowledgeBase/project/`；暂存与替换都不触发 git 提交。
  - OpenWiki 调用沿用其现有超时；任务可取消；失败不重试整个任务（OpenWiki 导航修复见 T-10）。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 点击重新生成，目录干净，OpenWiki 可用 | 返回 202 与任务 ID，后台生成到暂存目录 | TC-23 |
  | 生成成功且全部领域过闸门 | 暂存内容整体取代 `KnowledgeBase/project/`；旧文档被取代；检索返回新地图 | TC-23 |
  | 生成失败（OpenWiki 错误、闸门拒绝、被取消） | 丢弃暂存；`KnowledgeBase/project/` 原样保留；状态写失败原因 | TC-24 |
  | `KnowledgeBase/project/` 里有不是 `managedBy: nexus-map` 的文件存在未提交改动，或已有任务在运行 | 返回 409 并说明原因，不开始 | TC-25 |
  | 只有 Nexus 自己写入的地图文件有未提交改动 | 不阻止，替换时一并取代 | TC-25 |
  | 独占期间、替换前用户又改了旧文档 | 放弃替换，保留旧文档，状态写原因 | TC-25 |
  | 任务结束（成功、失败或取消） | 写一条 `regenerate` 历史：开始与结束时间、结果、失败原因、是否取代了旧文档、取代的旧文件数 | TC-24 |
  | 请求替换预览 | 返回将被取代的文件清单（路径与 `managedBy`）和总数，不写任何文件 | TC-23 |
  | 替换过程中失败 | 还原旧目录，状态写失败原因 | TC-24 |

- 改动位置：
  1. 先写失败用例：`internal/knowledgesync/regenerate_test.go`：TC-23、TC-24、TC-25（临时 git 仓库、假 OpenWiki 导航生成器），运行确认红
  2. 新增 `internal/knowledgesync/regenerate.go`：任务状态、暂存生成、替换与还原；验证：TC-23、TC-24
  3. 新增 `internal/knowledgesync/regenerate_guard.go`：用 `git status --porcelain -- KnowledgeBase/project` 检查未提交改动并排除地图文件；验证：TC-25
  4. `internal/httpapi/server.go`：新增 `knowledge/map/regenerate` 与 `knowledge/map/replace-preview` 路由；验证：TC-23、TC-25
  5. 运行本任务全部用例确认绿
- 实现要点：
  - 替换用“旧目录改名、暂存目录改名进来、成功后删旧目录”，任一步失败就改回名字；新目录里要写一份 `.gitkeep`。
  - 任务通过 `WithExclusive` 独占该项目：运行中的维护任务被取消并等待退出，独占结束后补跑一次维护。
  - 守卫在开始时和替换前各检查一次未提交改动，只统计不是 `managedBy: nexus-map` 的文件。
  - 运行中的状态在进程内保存；重启后以最后一条 `regenerate` 历史为准（成功或失败），不会显示成运行中。
  - 生成、转换、写入各阶段通过 `Progress` 回调写入任务状态（阶段、消息、done/total），供 T-14 状态接口和前端进度条使用。
  - 用“输出骤减”保护旧地图：现有领域不少于 3 个而本次只返回不到一半时按失败处理，提示旧地图已保留；转换阶段的告警（丢弃的越界/重复路径、被截断的条目）写进任务完成消息与历史摘要。
  - 取代范围限于 `KnowledgeBase/project/`，不碰 `KnowledgeBase/Setting.yaml` 和其他目录，见 D-01。

**验收**

- 完成标准：[TC-23](#tc-23)（重新生成成功后新地图取代旧文档）、[TC-24](#tc-24)（重新生成失败时旧文档原样保留）、[TC-25](#tc-25)（目录有未提交改动或已有任务在运行时拒绝执行）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-6-09] 按新方式重建地图；成功后取代旧文档，失败时保留旧文档（假设）。
  - 现状：[代码 internal/knowledgesync/proposal.go:1] 旧流程把生成结果做成提案，经审核才写入 `KnowledgeBase/`；没有“生成到暂存、通过后整体取代”的路径。
  - 差距：缺暂存、闸门后整体替换、失败还原和对未提交改动的保护。
- 建议：以 Git 历史作为旧文档的回退手段，所以要求目录干净才执行。备选是另存一份备份目录，被放弃：会往仓库外写不受 Git 管理的副本，且需求没有要求。

<a id="t-13"></a>
#### T-13 一键迁移（含前置检查与失败回退）

- 状态：基于假设 [D-03](#d-03)
- 前置任务：[T-01](#t-01)（按提交触发后台任务）、[T-02](#t-02)（旧配置项出现或消失都不影响读取）、[T-05](#t-05)（提交后 graphify 图自动刷新）、[T-06](#t-06)（两种结构工具并存）、[T-11](#t-11)（提交后自动维护地图）、[T-12](#t-12)（重新生成地图并取代旧文档）
- 覆盖需求：[R-5-04](#r-5-04)（写入配置、建图、写入 agent 配置与使用规则、按新方式生成地图）、[R-6-08](#r-6-08)（迁移前检查并明确提示缺少的依赖）、[R-8-03](#r-8-03)（一键迁移是否支持批量多项目）、[R-4-01](#r-4-01)（graphify 需要 Python 3.11.5 至 3.14）、[R-3-01](#r-3-01)（Go 与 C#）
- 为什么：老项目现在要手工改一串配置才能用上新体系，漏一步就半途而废。
- 审阅重点：配置和建图同步且可回退；地图是迁移后的异步任务，失败不回退迁移结果（Q-01）；前置检查缺依赖就不开始。

**目标与改动**

- 对外接口：

  ```go
  // GET  /api/projects/{id}/migrate/preflight -> 200 {"ok":bool,"items":[{"id","name","ok","blocking","detail","hint"}]}
  // POST /api/projects/{id}/migrate           -> 200 {"steps":[...],"mapJob":{"jobId":"..."}}  409 已有迁移在运行
  func (m *Migrator) Preflight(ctx context.Context, p ProjectRef) PreflightReport
  func (m *Migrator) Migrate(ctx context.Context, p ProjectRef) (MigrateResult, error)
  ```

  - 前置检查项：是 Git 仓库；graphify 已安装且 Python 在 3.11.5 至 3.14；graphify 的 MCP 依赖可用；CodeGraph 可用；OpenWiki 已安装且 provider 已配置（只提示，不阻塞，地图任务失败时再补）。
  - 同步部分的超时：graphify 首次建图沿用 180 秒，MCP 依赖自检 10 秒，git 命令 15 秒。
  - 幂等：已迁移的项目再次执行只补缺、不重复写入；同一项目同时只允许一个迁移。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 前置检查有阻塞项未通过 | 不开始迁移；逐项指出缺什么、怎么补 | TC-26 |
  | 前置检查通过，Go 项目点击迁移 | 写入配置与规则、确保 CodeGraph、首次建图、注册后台维护；返回后检索、诊断、两种结构查询可用 | TC-27 |
  | 同上，C#（Unity）项目 | 同上，graphify 能查到 C# 符号的调用方 | TC-28 |
  | 全部同步步骤成功 | 最后一步在 `Setting.yaml` 写 `migration.version: 1` 作为完成标记；已迁移 = 该标记存在且 `graphify-out/graph.json` 存在 | TC-27 |
  | 配置、规则、CodeGraph、建图中任一步失败（新项目或已有配置的老项目） | 按迁移开始前写下的日志还原所有配置类文件的原始内容或原本不存在的状态；本次新建的 `graphify-out/`、`.codegraph/` 删除，原本就有的不删不回退 | TC-29 |
  | 进程在迁移中途退出 | 下次启动发现未完成的日志，按日志还原 | TC-29 |
  | 迁移结束（成功或失败） | 写一条 `migrate` 历史：各步骤结果、失败的步骤与原因、回退到了哪里 | TC-27 |
  | 迁移同步部分成功 | 随后启动 T-12 的地图任务；地图失败只在状态里显示原因，不回退迁移结果 | TC-30 |

- 改动位置：
  1. 先写失败用例：`internal/migration/migrate_test.go`：TC-26、TC-27、TC-29、TC-30（命令用假执行器，项目用临时 git 仓库）；`internal/migration/real_test.go`：TC-28（环境变量 `NEXUS_TEST_REAL_TOOLS=1` 才执行），运行确认红
  2. 新增 `internal/migration/preflight.go`：各检查项；MCP 依赖自检见实现要点；验证：TC-26
  3. 新增 `internal/migration/migrate.go`：快照、写 `Setting.yaml`、应用模板初始化、`EnsureCodeGraph`、首次建图、注册 `Watcher`、启动地图任务；验证：TC-27、TC-30
  4. 新增 `internal/migration/rollback.go`：按快照还原或删除；验证：TC-29
  5. `internal/httpapi/server.go`：新增 `migrate/preflight` 与 `migrate` 路由；验证：TC-26、TC-27
  6. 运行本任务全部用例；在 sample 项目上执行 TC-28
- 实现要点：
  - MCP 依赖自检：运行 `graphify-mcp --graph <不存在的路径>`，输出含 “mcp not installed” 判缺依赖，其余错误判依赖正常；该判据来自本机实测的报错，见证据链，须在 TC-26 的真实环境里复核。
  - OpenWiki 前置检查：运行 `openwiki --help`/`--version` 或读取 provider 配置；不可用时只提示，不阻塞迁移；地图任务会显示具体失败原因。
  - `Setting.yaml` 不存在时写入当前 `DefaultProfile()` 的扫描限制与 `codeGraph.enabled`，再加迁移标记；已存在时按 T-02 的宽松读取合并，只补迁移需要的字段，不丢扫描限制。
  - 迁移开始前，把将被写入的配置类文件（`Setting.yaml`、`opencode.json`、`.codex/config.toml`、`.mcp.json`、`.gitignore`、规则文件）的原始字节或“不存在”写入数据目录的日志；失败或重启时据此还原，成功后删除日志；已存在的 `.codegraph/`、`graphify-out/` 是可重建的缓存，失败时不删除也不回退内容。
  - 模板初始化把 `Setting.yaml` 和 `KnowledgeBase/project/` 当受保护路径，不会写它们；`Setting.yaml` 由迁移自己写，`migration.version` 是迁移新增的画像字段。
  - 项目不是 Git 仓库时前置检查阻塞，因为提交触发依赖 Git（R-4-05）。

**验收**

- 完成标准：[TC-26](#tc-26)（迁移前检查逐项指出缺少的依赖）、[TC-27](#tc-27)（Go 项目一键迁移成功后检索、诊断、两种结构查询可用）、[TC-28](#tc-28)（C#）、[TC-29](#tc-29)（迁移中任一步失败回退到迁移前状态）、[TC-30](#tc-30)（地图任务失败不回退迁移结果）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-6-08] 迁移前检查并明确提示缺少的依赖（graphify、其 MCP 依赖、CodeGraph）；完成后检索、诊断、两种结构查询可用；任一步失败不留半成品，原有状态仍可使用。
  - 现状：[代码 web/src/App.vue:1899] 现有导入流程依次做模板初始化、确保 CodeGraph、重新扫描，再走旧的知识初始化；本机实测：`graphify update .` 对没有图谱的 sample 项目约 15 秒建出图；[待实测] 本机 graphify 缺 `mcp` 包时 `graphify-mcp` 一启动即退出，报 “mcp not installed”。
  - 差距：缺 graphify 建图、前置检查、回退、地图异步任务衔接。
- 建议：把同步步骤做成可回退的事务，地图单独异步。备选是把地图也放进事务，被放弃：OpenWiki 不可用的项目会无法迁移，且地图定为迁移后的异步步骤（见 Q-01）。

### M5 前端知识库页简化（§5）

<a id="t-14"></a>
#### T-14 检索状态接口

- 状态：可开工
- 前置任务：[T-05](#t-05)（提交后 graphify 图自动刷新）、[T-07](#t-07)（地图文件格式与读写）、[T-11](#t-11)（提交后自动维护地图）、[T-12](#t-12)（重新生成地图并取代旧文档）
- 覆盖需求：[R-5-05](#r-5-05)（去掉旧入口）、[R-6-10](#r-6-10)（看不到同步配置、提案审核、OpenWiki、gbrain 入口）
- 为什么：前端要展示图谱、原文索引、地图的状态和缺失原因，现有接口返回的是旧同步状态。
- 审阅重点：任何子状态读取失败只影响自己的字段，不让整个接口失败。

**目标与改动**

- 对外接口：

  ```go
  // GET /api/projects/{id}/knowledge/status
  // 200 {"migrated":bool,
  //      "graph":{"installed":bool,"version":"","refreshedAt":"","reason":"","mcp":{"ok":bool,"reason":""}},
  //      "codegraph":{"installed":bool,"initialized":bool},
  //      "sourceIndex":{"state":"","files":0,"truncated":false,"refreshedAt":""},
  //      "map":{"domains":0,"entries":0,"stale":0,"generatorConfigured":bool,
  //             "job":{"state":"idle|running|failed|done|unknown","phase":"scan|plan|generate|convert|write|done",
  //                    "message":"","done":0,"total":0,"startedAt":""},
  //             "maintenance":{"lastHead":"","lastError":""}},
  //      "history":{"graph":[],"map":[],"regenerate":[],"migrate":[]}} // 每条 {at,commit,ok,summary,reason}
  func (s *Service) KnowledgeStatus(ctx context.Context, p ProjectRequest) KnowledgeStatus
  ```

  - 读取类，不写存储；单个子状态读取失败时该字段给出 `reason`，接口仍返回 200。
  - 本接口替代旧的 `sync-status`，超时沿用 graphify 状态 30 秒。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 项目已迁移 | 返回图谱、CodeGraph、原文索引、地图（条目数、过期数、任务状态）；`migrated=true` | TC-31 |
| 地图任务运行中 | `job.state=running`，`phase` 为当前阶段，`done/total` 给出该阶段的进度，前端据此画阶段条与百分比 | TC-31、TC-38 |
  | 项目未迁移 | `migrated=false`，其余字段尽量给出原因 | TC-31 |
  | graphify 未安装或 MCP 依赖缺失 | `graph.installed=false` 或 `graph.mcp.ok=false`，带可读原因 | TC-31 |
  | OpenWiki 不可用或 provider 未配置 | `map.generatorConfigured=false`，并给出原因 | TC-31 |
  | 项目有自动任务历史 | `history` 按类别返回最近 20 条，新的在前 | TC-31 |

- 改动位置：
  1. 先写失败用例：`internal/httpapi/knowledge_status_test.go`：TC-31，运行确认红
  2. 新增 `internal/knowledgesync/status.go`：汇总各子状态；验证：TC-31
  3. `internal/httpapi/server.go`：新增 `knowledge/status` 路由；验证：TC-31
  4. 运行本任务全部用例确认绿
- 实现要点：
  - “已迁移”的判据是 `Setting.yaml` 里有 `migration.version` 且 `graphify-out/graph.json` 存在；前一期用 graphify 的老项目没有该标记，显示为未迁移。
  - 运行中状态来自 T-12 和 T-11 的进程内记录；重启后 `job.state` 以对应历史的最后一条为准，没有历史才是 `unknown`。
  - 不返回密钥或环境变量的值，只返回“是否已配置”。

**验收**

- 完成标准：[TC-31](#tc-31)（状态接口给出图谱、原文索引、地图和缺失原因）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-6-10] 看不到同步配置、提案审核、OpenWiki、gbrain 入口；可见迁移、重新生成、状态与诊断。
  - 现状：[代码 internal/httpapi/server.go:1023] `sync-status` 返回旧同步运行状态；[代码 internal/knowledgesync/graphify.go:62] `GraphifyCLI.Status` 已有图谱状态。
  - 差距：缺汇总图谱、原文索引、地图和任务状态的接口。
- 建议：新增一个汇总接口，旧 `sync-status` 在 T-16 删除。备选是前端分别调用多个接口，被放弃：增加请求次数，状态拼装逻辑会散落在前端。

<a id="t-15"></a>
#### T-15 前端知识库页与导入流程改造

- 状态：可开工
- 前置任务：[T-12](#t-12)（重新生成地图并取代旧文档）、[T-13](#t-13)（一键迁移）、[T-14](#t-14)（检索状态接口）
- 覆盖需求：[R-5-05](#r-5-05)（去掉旧入口）、[R-6-10](#r-6-10)（看不到同步配置、提案审核、OpenWiki、gbrain 入口）、[R-2-03](#r-2-03)（老项目在前端一键切换到新体系）、[R-3-05](#r-3-05)（项目导入、项目组、模板库、基础设施页）
- 为什么：前端知识库页现在是同步配置、提案审核、OpenWiki、gbrain 的集合，用户找不到新体系的入口。
- 审阅重点：删掉的是知识库页和导入流程里的旧步骤，项目列表、项目组、模板库、基础设施页的功能保持不变。

**目标与改动**

- 对外接口：无，仅前端内部。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 打开项目的知识库页 | 只见：状态区（图谱、CodeGraph、原文索引、地图及过期数、OpenWiki 生成器是否已配置）、检索试查（输入问题，显示诊断：引擎、降级原因、是否零命中、查过与未查的项目）、操作按钮 | TC-32 |
  | 项目未迁移 | 显示“迁移到 graphify + CodeGraph”按钮和前置检查结果；缺依赖时按钮不可用并说明 | TC-32 |
  | 项目已迁移 | 显示“重新生成地图”按钮；任务运行中顶部显示阶段进度（扫描→生成→转换→写入）、百分比和已运行时间，按钮禁用 | TC-32 |
| 任务运行中或刚启动 | 顶部操作卡显示当前阶段、消息、进度条与耗时；轮询状态接口，离开页面停止 | TC-32 |
| 任务结束 | 成功时地图区显示“已生成并替换旧文档”与用时；失败时显示原因并说明旧地图已保留 | TC-32 |
  | 点击“重新生成地图” | 先弹确认框：列出将被取代的文件总数、Nexus 管理与手写文档数量、前几个文件名（可展开全部），并标出不是 Nexus 生成的手写文档；点击“确认”按钮后才开始，点击“取消”则不执行 | TC-32 |
  | 页面其余位置 | 不再出现旧的同步配置、范围规则、OpenWiki、gbrain、定时、提案审核、同步运行记录、目录浏览、图谱状态页 | TC-32 |
  | 知识库页的“最近自动任务”区 | 按类别（图谱刷新、地图维护、重新生成、迁移）列出最近记录：时间、提交、结果、失败原因；失败项能看到原因 | TC-32 |
  | 导入项目 | 流程不再调用旧的知识初始化；导入完成后知识库页显示“未迁移” | TC-32 |
  | 项目列表与详情 | 不再显示 `knowledgeSummary` 相关信息 | TC-32 |

- 改动位置：
  1. 先改测试并确认红：`web/tests/import-project-initialization.test.mjs`（删除旧知识初始化相关断言、保留 `.codex/config.toml` 与 `.codegraph/` 相关）、`web/tests/card-style-parity.test.mjs`（去掉知识库页相关用例）；运行 `npm run test:unit` 确认因 `App.vue` 尚未改动而失败
  2. `web/src/api.ts`：删除旧接口函数，新增 `getKnowledgeStatus`、`getMigratePreflight`、`migrateProject`、`regenerateMap`；保留 `retrieveProjectKnowledge`；验证：`npm run build`
  3. `web/src/types.ts`：删除旧类型与 `Project.knowledgeSummary`，新增状态与迁移类型；验证：`npm run test:unit`
  4. `web/src/App.vue`：重写 `project-knowledge` 页；导入流程去掉 `bootstrapImportedProjectKnowledge`；侧栏与详情页去掉知识摘要；验证：TC-32、`npm run build`
  5. 运行 `npm run test:unit` 与 `npm run build` 确认绿，再执行 TC-32
- 实现要点：
  - 页面轮询状态接口只在任务运行时进行，离开页面要停止；刚提交时即使状态还没变成 running，也补一次短延迟轮询。
  - 进度条按阶段加权（扫描 2%、生成到 70%、转换到 90%、写入到 99%），阶段没有可用计数时退回不确定进度动画。
  - 迁移或重新生成点击后立即禁用按钮，等接口返回再恢复，防止重复提交。
  - `web/dist` 是内嵌资源，改完前端后要先 `npm run build`，再跑 Go 的 `TestWebUIAssetServesFromVueDist`。
  - 前端测试是对 `App.vue` 源码的正则检查，改名和删除会让它们失败，必须同步改。

**验收**

- 完成标准：[TC-32](#tc-32)（知识库页没有旧入口）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-6-10] 看不到同步配置、提案审核、OpenWiki、gbrain 入口；可见迁移、重新生成、状态与诊断。
  - 现状：[代码 web/src/App.vue:2348] 知识库页约 360 行模板，混合同步配置、提案审核、OpenWiki、gbrain、目录浏览；[代码 web/src/App.vue:1961] `bootstrapImportedProjectKnowledge` 是导入流程里的旧知识初始化；`retrieveProjectKnowledge` 在 `web/src/api.ts` 已定义但页面没用。
  - 差距：缺迁移、重新生成、状态与诊断的入口，旧入口待删。
- 建议：在原单体文件内改，不借机拆组件。备选是顺手把 `App.vue` 拆成组件，被放弃：与需求无关，会扩大改动面。

### M6 旧体系移除（§5）

<a id="t-16"></a>
#### T-16 移除旧接口和旧接线

- 状态：基于假设 [D-10](#d-10)
- 前置任务：[T-04](#t-04)（检索去掉旧引擎）、[T-15](#t-15)（前端知识库页与导入流程改造）
- 覆盖需求：[R-5-06](#r-5-06)（移除提案审核、gbrain、旧同步调度及其对外接口；保留 OpenWiki 生成）、[R-6-11](#r-6-11)（仍能读取）
- 为什么：新路线已替换这些接口，留着只会让人误用，也让旧包删不掉。
- 审阅重点：保留的接口清单要精确；删除的路由要先确认前端已不再调用（T-15 已完成）。

**目标与改动**

- 对外接口：删除下列路由；保留 `global-relations`（见 D-10）、`retrieve`、`codegraph/ensure`、`rescan`、`template-sync*`，以及本期新增的 `knowledge/status`、`migrate*`、`knowledge/map/regenerate`。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 请求 `knowledge`（ScanBundle）、`sync-profile`、`sync-status`、`discovery-preview`、`initialize-preview`、`check-updates`、`runs`、`proposals*`、`directory`、`validate`、`route`、`render`、`maintenance`、`export*`、`graph/*` | 返回 404 | TC-33 |
  | 请求保留的接口 | 行为不变 | TC-33 |
  | 服务启动 | 不再创建 gbrain、知识图服务和旧调度器；`Watcher` 已启动并注册 | TC-33 |

- 改动位置：
  1. 先写失败用例：`internal/httpapi/server_test.go`：TC-33（表驱动列出旧路由），运行确认红
  2. `internal/httpapi/server.go`：删除上表路由和 `handleProjectKnowledgeProposals`、`writeKnowledgeSyncError` 中只被旧路由使用的部分，以及相关输入结构；验证：TC-33
  3. `internal/httpapi/knowledge_directory.go`：删除 `directory` 的处理函数，保留 `global-relations` 的处理函数及其测试；验证：TC-33
  4. `cmd/nexus-agents/main.go`：删除 gbrain 与知识图服务、`Scheduler`、`scheduledCatalog` 的创建；验证：`go build ./...`
  5. 运行本任务全部用例和全量构建确认绿
- 实现要点：
  - 删旧路由前用 `grep` 确认前端 `web/src` 已无调用。
  - `Server` 结构里的 `knowledgeGraph` 字段与对应选项一并删除，别留空壳。
  - `knowledge_sync_test.go` 里只测旧路由的用例直接删；仍有价值的断言（如 `retrieve`）保留。

**验收**

- 完成标准：[TC-33](#tc-33)（旧接口返回 404）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-5-06] 移除提案审核、gbrain、旧同步调度及其对外接口；保留 OpenWiki 生成与提交触发的更新。
  - 现状：[代码 internal/httpapi/server.go:1002] `handleProjectKnowledgePath` 分派约 25 个旧路由；[代码 cmd/nexus-agents/main.go:45] 启动时创建 gbrain 与知识图服务；[代码 cmd/nexus-agents/main.go:72] 创建旧 `Scheduler`。
  - 差距：旧路由和接线仍在，且被旧包依赖。
- 建议：先删路由和接线，再在 T-17 删代码，每步都保持构建通过。备选是一次性删包，被放弃：错误会混在一起，难以定位。

<a id="t-17"></a>
#### T-17 删除旧包并精简画像

- 状态：基于假设 [D-10](#d-10)
- 前置任务：[T-02](#t-02)（旧配置项出现或消失都不影响读取）、[T-05](#t-05)（提交后 graphify 图自动刷新）、[T-16](#t-16)（移除旧接口和旧接线）
- 覆盖需求：[R-5-06](#r-5-06)（移除提案审核、gbrain、旧同步调度及其对外接口；保留 OpenWiki 生成）、[R-6-11](#r-6-11)（仍能读取）
- 为什么：路由和接线移除后，旧检索/知识图包成了没人用的代码，留着增加维护成本和误用风险；OpenWiki 生成仍被 T-10/T-12 使用，必须保留。
- 审阅重点：删除前确认没有调用方；画像只删旧设置，保留扫描限制和 CodeGraph 的启用开关。

**目标与改动**

- 对外接口：画像结构去掉 `discovery`、`instructions`、`openWiki`、`knowledgeGraph`、`schedule`、`ownership` 和 `codeGraph.provider`；项目 JSON 去掉 `knowledgeSummary`。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 构建服务 | 依赖里没有 `knowledgegraph`、`knowledgegraph/gbrain`、`knowledgebase`；`wikicompiler` 保留（地图生成使用）；`knowledgedirectory` 只剩项目间关系记录相关文件（见 D-10） | TC-34 |
  | 读取含旧设置的 `Setting.yaml` | 读取成功，旧设置被忽略（T-02） | TC-03 |
  | 请求项目列表 | 项目 JSON 不再含 `knowledgeSummary` | TC-34 |

- 改动位置：
  1. 先写失败用例：`internal/catalog/project_scan_test.go`（项目 JSON 无 `knowledgeSummary`）与 TC-34 的依赖检查脚本，运行确认红
  2. 删除目录 `internal/knowledgegraph`（含 `gbrain`）、`internal/knowledgebase`；**保留 `internal/wikicompiler`**，并把其依赖的 `knowledgebase.ParseFrontmatter`/`Frontmatter` 迁到 `wikicompiler`（或新的 `internal/navformat`），把导航页解析/校验所需函数从 `knowledgedirectory` 迁入 `wikicompiler`；`internal/knowledgedirectory` 只保留项目间关系记录；验证：`go build ./...`
  3. `internal/knowledgesync/`：删除 `proposal.go`、`directory.go`、`domain_migration.go`、`domain_detail.go`、`discovery.go`、`discovery_client.go`、`classifier.go`、`external_source.go`、`scheduler.go`、`state.go`，以及 `service.go` 里的同步、提案、运行记录部分；验证：`go build ./...`
  4. `internal/knowledgesync/profile.go`：删旧设置与 `validateCodeGraphProvider`、`ProfileFromDiscovery`；验证：TC-03
  5. `internal/catalog/`：删除 `KnowledgeSummary` 字段与 `ScanProjectKnowledgeSummary`、`infrastructure.go` 里的 gbrain 常量与条目及对应测试；验证：TC-34
  6. 运行本任务全部用例，再运行 `go build ./...`、`go vet ./...`、`go test ./... -count=1`
- 实现要点：
  - `Service` 的旧同步/提案字段随旧包一起删，但保留 OpenWiki provider（`wikicompiler.Provider`）和 T-10/T-12 的生成接线；`NewService` 的调用方同步改。
  - `knowledgedirectory` 里关系记录与目录构建的拆分边界 `[待实测]`，开工时先读代码确认再拆；`wikicompiler` 需要的导航页解析/校验（`ParsePage`、`ParseGeneratedPage`、`VerifyTarget` 等）迁到 `wikicompiler`，关系记录留在 `knowledgedirectory`。
  - 基线失败用例 `TestRetrievalEvalRegression`、`TestInfrastructureEndpoint` 所在包的测试会随删减变化，在验收记录里写明去向。
  - 环境变量 `NEXUS_KNOWLEDGE_GRAPH_ENABLED` 等旧开关一并删除并从文档里去掉；OpenWiki 的 provider 配置保留。

**验收**

- 完成标准：[TC-03](#tc-03)（含旧配置项的 Setting.yaml 仍能读取）、[TC-34](#tc-34)（构建依赖里没有旧包）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-5-06] 移除提案审核、gbrain、旧同步调度及其对外接口；保留 OpenWiki 生成与提交触发的更新。
  - 现状：[代码 internal/knowledgesync/profile.go:47] `Profile` 含旧设置；[代码 internal/catalog/catalog.go:76] 项目 JSON 带 `knowledgeSummary`；旧检索/知识图包总量约 1.4 万行（见基线统计，`wikicompiler` 保留）[待实测]。
  - 差距：旧包、旧设置和旧 JSON 字段仍在。
- 建议：按依赖顺序删旧检索/知识图包，每删一类就构建一次；`wikicompiler` 保留并适配新依赖。备选是只标记弃用不删，被放弃：需求要求移除提案审核、gbrain 和旧同步。

<a id="t-18"></a>
#### T-18 清理模板、脚本和文档

- 状态：基于假设 [D-07](#d-07)
- 前置任务：[T-17](#t-17)（删除旧包并精简画像）
- 覆盖需求：[R-5-06](#r-5-06)（移除提案审核、gbrain、旧同步调度及其对外接口；保留 OpenWiki 生成）
- 为什么：模板里的旧知识库技能会让新项目的 agent 去走已不存在的提案流程。
- 审阅重点：不删 Nexus 自身仓库的 `KnowledgeBase/`、`openwiki/` 和旧计划文档（D-07）；已初始化项目里的旧技能副本会被下次模板同步标为删除，要在缺口里说明。

**目标与改动**

- 对外接口：无。
- 目标行为：

  | 触发条件 | 系统动作和可观察结果 | 对应用例 |
  |---|---|---|
  | 初始化一个新项目 | 预览和结果里没有 `kb-maintenance`、`kb-system-curator` 技能和 `KnowledgeBase/framework/` | TC-35 |
  | 初始化一个新项目 | `KnowledgeBase/Setting.yaml` 与 `KnowledgeBase/project/` 保持受保护，初始化不写入也不删除；`Setting.yaml` 由 T-13 写入，`.gitkeep` 由 T-12 写入 | TC-35 |

- 改动位置：
  1. 先写失败用例：`internal/catalog/template_initializer_test.go`：TC-35，运行确认红
  2. 删除 `templates/.agents/skills/kb-maintenance/`、`templates/.agents/skills/kb-system-curator/`、`templates/KnowledgeBase/` 下的 `framework/`、`README.md`、`index.md`、`log.md`；验证：TC-35
  3. `internal/catalog/template_initializer.go`：更新写死的 `KnowledgeBase/` 路径列表和 `isProtectedTemplateInitializationPath`；验证：TC-35
  4. `internal/catalog/template_sync_legacy.json` 与 `scripts/`：删 `verify_p3_shadow_isolated.ps1`，改 `smoke_app.ps1`、`sync_btd_templates.ps1`、`verify_template_catalog.py` 里对旧知识库的引用；验证：`go test ./internal/catalog`
  5. `README.md`、`AGENTS.md`、`CLAUDE.md`、`docs/nexus-agents-design.html`：去掉对旧提案审核、gbrain、旧同步配置的描述，保留并补充 OpenWiki 生成 + 轻量地图 + 提交触发更新的说明；验证：人工通读
  6. 运行本任务全部用例确认绿
- 实现要点：
  - `template_sync_legacy.json` 是否登记模板文件路径 `[待实测]`，删前先读。
  - 只改与新体系冲突的描述，不重写文档其余部分。
  - 不删 `docs/superpowers/plans/` 下的旧计划，见 D-07。

**验收**

- 完成标准：[TC-35](#tc-35)（新初始化的项目不含旧知识库技能与框架文档）

**依据与取舍**

- 证据链：
  - 需求：[需求 R-5-06] 移除提案审核、gbrain、旧同步调度及其对外接口；保留 OpenWiki 生成与提交触发的更新。
  - 现状：[代码 internal/catalog/template_initializer.go:103] 初始化把 `KnowledgeBase/project` 列为受保护路径；`templates/.agents/skills/` 下有 `kb-maintenance`、`kb-system-curator` 两个旧技能。
  - 差距：模板和脚本里仍有旧体系内容。
- 建议：删模板里的旧技能和框架文档，不动受保护的 `Setting.yaml` 与 `project/`。备选是保留旧技能但标记弃用，被放弃：新项目会继续被引导走旧流程。

## 3. 验收测试用例

### S1 共享件：按提交触发的后台任务

<a id="tc-01"></a>
#### TC-01 连续提交时只保留最后一次提交的任务

- 覆盖验收：AC-05
- 验收原文：「新提交打断尚未完成的更新，最终地图对应最后一次提交」
- 层级：集成
- 前置条件：`Watcher` 用手动时钟和假 HEAD 读取；注册一个项目和一个会阻塞到 ctx 取消的假任务，记录每次启动的 HEAD、取消事件和返回顺序。
- 步骤与输入：注册读到基线 H0；把 HEAD 依次改为 H1，等任务 H1 启动；任务未结束时把 HEAD 改为 H2、再改为 H3；推进时钟；让后续任务正常返回；再推进 3 个周期且 HEAD 不变。另做两个场景：(a) 调用 `Stop` 后把 HEAD 连改两次，用同一持久化目录新建 `Watcher` 并注册；(b) 任务忽略 ctx 且 30 秒（手动时钟）不退出。
- 通过条件：启动记录恰为 [H1, H3]，H2 从未启动；H1 任务的 ctx 被取消，且在它返回之后 H3 任务才启动；注册时的基线 H0 没有触发任务；HEAD 不变的 3 个周期内启动次数为 0；场景 (a) 注册后只补跑一次，参数为最新 HEAD；场景 (b) 30 秒后新任务启动，旧任务之后的落盘调用被拒绝。
- 测试替身与注入点：时钟、HEAD 读取、任务函数。
- 留存：长期，`internal/projectjobs/watcher_test.go`
- 执行方式：`go test ./internal/projectjobs -run TestWatcherLatestCommitWins -count=1`
- 状态：基于假设 D-05

<a id="tc-02"></a>
#### TC-02 读取失败只影响自己，停止后无遗留任务

- 覆盖验收：[IA-01](#ia-01)
- 验收原文：无（实施内部验收）
- 层级：故障注入
- 前置条件：注册项目 A、B；A 的 HEAD 读取固定返回错误；B 正常。
- 步骤与输入：推进 3 个周期，B 的 HEAD 变化一次；随后调用 `Unregister(B)` 与 `Stop()`，B 的任务正在运行；另在 B 上调用 `WithExclusive`，期间 HEAD 变化一次。
- 通过条件：A 的错误被记录且每个周期重试一次，不触发任务；B 的任务照常启动；`Unregister` 后 B 任务的 ctx 被取消；`Stop` 返回后任务计数为 0，且 1 秒内没有 goroutine 仍在运行（用任务内的退出标记断言）；`WithExclusive` 期间没有任务启动，独占函数开始时旧任务已退出，函数返回后以最新 HEAD 补跑一次。
- 测试替身与注入点：时钟、HEAD 读取（对 A 返回错误）、任务函数。
- 留存：长期，`internal/projectjobs/watcher_test.go`
- 执行方式：`go test ./internal/projectjobs -run TestWatcherFailureAndStop -count=1`
- 状态：可执行

<a id="tc-37"></a>
#### TC-37 自动任务历史按类别保存并在重启后保留

- 覆盖验收：AC-10
- 验收原文：「可见迁移、重新生成、状态与诊断」
- 层级：集成
- 前置条件：`History` 用临时目录作 `StateDir`；四类（graph、map、regenerate、migrate）各由假任务产生记录。
- 步骤与输入：每类写入 25 条，成功与失败交替，失败带原因；重建 `History` 实例再读取；在改名前注入一次写入中断。
- 通过条件：每类只留最近 20 条且新的在前；重建后内容一致；写入中断后旧内容仍可完整读取，读不到半截文件；每条记录只含时间、提交、结果摘要、失败原因，没有提示正文和环境变量值字段。
- 测试替身与注入点：临时目录；写入改名处的故障注入。
- 留存：长期，`internal/projectjobs/history_test.go`
- 执行方式：`go test ./internal/projectjobs -run TestHistory -count=1`
- 状态：可执行

### S2 共享件：旧配置文件读取兼容

<a id="tc-03"></a>
#### TC-03 含旧配置项的 Setting.yaml 仍能读取

- 覆盖验收：AC-11
- 验收原文：「仍能读取」
- 层级：回归
- 前置条件：夹具 1 为现存项目的真实旧 `Setting.yaml`（含 openWiki、knowledgeGraph、schedule、ownership，去掉敏感值）；夹具 2 在其上加当前结构不认识的键 `proposals` 与 `openWiki.futureKey`；夹具 3 把 `scan.limits.maxFileSizeKB` 改成非数字字符串。
- 步骤与输入：对三个夹具分别调用 `ParseProfile`；T-17 完成后对夹具 1、2 再运行一次。
- 通过条件：夹具 1、2 返回无错误，`Scan.Limits.MaxFileSizeKB=512`、`MaxFilesPerRun=3000`、`MaxFilesPerUpdate=200` 与文件一致；夹具 2 的告警列出 `proposals` 与 `openWiki.futureKey`；夹具 3 返回错误且信息含 `maxFileSizeKB`。
- 测试替身与注入点：无。
- 留存：长期，`internal/knowledgesync/profile_test.go`
- 执行方式：`go test ./internal/knowledgesync -run TestParseProfileLegacyKeys -count=1`
- 状态：可执行

### M1 检索去旧体系依赖

<a id="tc-04"></a>
#### TC-04 检索响应的字段集合保持不变

- 覆盖验收：AC-01
- 验收原文：「原文检索、无命中、诊断、项目组扩展行为不变」
- 层级：回归
- 前置条件：基线字段集合取自 HEAD `7ec6b97` 的 `retrieve` 响应，保存为 `internal/httpapi/testdata/retrieve_shape.json`（只存字段名树，不存取值，由 T-03 开工第一步用搬迁前的代码生成）；夹具项目含原文索引和一个项目组。
- 步骤与输入：对夹具项目调用 `GET /api/projects/{id}/knowledge/retrieve?q=<夹具里的唯一句>&mode=context`，比较响应的字段名树。
- 通过条件：顶层、`diagnostics`、`diagnostics.searched[]`、`tokenBudget` 的字段名集合与基线完全相等，无新增、无缺失；`engine` 与 `knowledgeBase.engine` 的取值不参与比较。
- 测试替身与注入点：无。
- 留存：长期，`internal/httpapi/retrieve_shape_test.go`
- 执行方式：`go test ./internal/httpapi -run TestRetrieveResponseShape -count=1`
- 状态：可执行

<a id="tc-05"></a>
#### TC-05 前一期的检索回归用例仍通过

- 覆盖验收：AC-01
- 验收原文：「前一期 AC-01 至 AC-06 全部仍通过」
- 层级：回归
- 前置条件：前一期的用例已按 T-04 改写（去掉 GBrain 与 `engine=fts5` 分支的断言，其余断言不变）。
- 步骤与输入：依次运行原文索引、检索命中、无命中、四种“没有结果”的诊断、项目组默认范围与扩展、未配置项目组说明、同名符号分项目列候选的用例。
- 通过条件：全部通过；`engine` 为 `source-index`；无同步配置时 `knowledgeBase.reason` 为 `knowledge sync profile not found` 且 `degraded=true`；零命中时 `zeroHit=true` 且正文含“无命中”；原文索引被截断时诊断带 `truncated` 且 `complete=false`。
- 测试替身与注入点：无（沿用前一期夹具）。
- 留存：长期，`internal/sourceindex`、`internal/knowledgesync/find_test.go`、`internal/httpapi/knowledge_sync_test.go`
- 执行方式：`go test ./internal/sourceindex -count=1`；`go test ./internal/knowledgesync -run "TestFindKnowledgeIncludesRawHits|TestFindKnowledgeNoHit|TestFindDiagnostics" -count=1`；`go test ./internal/httpapi -run "TestFindScopeExpansion|TestFindNoGroupStatement|TestFindSameNameCandidates" -count=1`
- 状态：基于假设 D-04

<a id="tc-06"></a>
#### TC-06 项目里没有知识库目录时原文命中照常返回

- 覆盖验收：AC-01
- 验收原文：「原文检索、无命中、诊断、项目组扩展行为不变」
- 层级：集成
- 前置条件：临时项目只有 `KnowledgeBase/Setting.yaml` 和几个源码、Markdown 文件，没有 `KnowledgeBase/project/`，没有配置任何旧引擎。
- 步骤与输入：调用 `retrieve`，查询词取其中一份 Markdown 的唯一规则句。
- 通过条件：返回的“原文命中”含该文件和行号；`diagnostics.searched[0].knowledgeBase.reason` 为 `map not generated`；响应没有错误；运行期间没有创建任何 gbrain 或知识图相关文件。
- 测试替身与注入点：无。
- 留存：长期，`internal/knowledgesync/find_test.go`
- 执行方式：`go test ./internal/knowledgesync -run TestFindWithoutKnowledgeBase -count=1`
- 状态：基于假设 D-04

<a id="tc-07"></a>
#### TC-07 提交新增调用后 graphify 图能查到新调用方

- 覆盖验收：[IA-02](#ia-02)
- 验收原文：无（实施内部验收）
- 层级：集成
- 前置条件：环境变量 `NEXUS_TEST_REAL_TOOLS=1`，本机装有 graphify；临时 Go 项目有函数 `A`，已建好图谱并注册到 `Watcher`。
- 步骤与输入：提交一个新函数 `C` 调用 `A`；推进轮询；等刷新任务结束。
- 通过条件：`graphify affected A --relation calls --depth 1` 的输出含 `C`；`RefreshGraph` 返回的 `GraphStatus.RefreshedAt` 晚于提交时刻。
- 测试替身与注入点：真实 graphify；手动时钟。
- 留存：长期，`internal/knowledgesync/graphify_test.go`（环境变量打开才执行）
- 执行方式：`NEXUS_TEST_REAL_TOOLS=1 go test ./internal/knowledgesync -run TestGraphifyRefreshOnCommit -count=1`
- 状态：可执行

<a id="tc-08"></a>
#### TC-08 graphify 缺失或刷新失败时检索照常并说明原因

- 覆盖验收：AC-01
- 验收原文：「原文检索、无命中、诊断、项目组扩展行为不变」
- 层级：故障注入
- 前置条件：用假命令执行器：情形 1 找不到 `graphify`；情形 2 `graphify update` 返回非零；情形 3 刷新进行中收到 ctx 取消。
- 步骤与输入：对三个情形各调用一次 `RefreshGraph`，随后调用 `retrieve`。
- 通过条件：情形 1、2 的 `RefreshGraph` 返回错误且 `Reason` 含 graphify 的可读说明；三个情形下 `retrieve` 都返回原文命中且无错误；情形 3 的假子进程在 1 秒内收到取消；每种情形各写一条 `graph` 历史，失败的含原因，被打断的标明被新提交打断。
- 测试替身与注入点：命令执行器、ctx。
- 留存：长期，`internal/knowledgesync/graphify_test.go`
- 执行方式：`go test ./internal/knowledgesync -run TestGraphifyRefreshFailureNonFatal -count=1`
- 状态：可执行

<a id="tc-36"></a>
#### TC-36 标准检索客户端不再依赖 directory 且端到端可用

- 覆盖验收：AC-01
- 验收原文：「原文检索、无命中、诊断、项目组扩展行为不变」
- 层级：集成
- 前置条件：测试服务装配一个含项目组的夹具（两个项目），服务记录收到的路径；本机有 `node`。
- 步骤与输入：在夹具项目目录里运行模板里的 `find-knowledge.mjs --query "<夹具里的唯一句>" --endpoint <测试服务>`；再运行 `--query` 点名组内另一个项目；再运行 `--list-global`。
- 通过条件：退出码为 0；输出 JSON 含 `loadedKnowledgeMarkdown`（含命中文件与行号）、`diagnostics`、`projectRoots`（当前项目，点名时含组内项目）、`entries` 为空数组；服务端没有收到对 `knowledge/directory` 的请求；`--list-global` 返回 200 的 JSON。
- 测试替身与注入点：测试服务装配。
- 留存：长期，`internal/httpapi/find_client_test.go`（本机没有 `node` 时记“未验证”，不算通过）
- 执行方式：`go test ./internal/httpapi -run TestFindKnowledgeClientScript -count=1`
- 状态：基于假设 D-10

### M2 graphify 与 CodeGraph 并存及使用顺序

<a id="tc-09"></a>
#### TC-09 初始化项目时两个结构工具和使用规则都被写入

- 覆盖验收：AC-02
- 验收原文：「graphify 有结果时直接采用，不再调用 CodeGraph」
- 层级：集成
- 前置条件：临时项目目录三份：空项目；已有自定义 `opencode.json`（含其他 `mcp` 条目和 `instructions`）；`Setting.yaml` 里 `codeGraph.provider: graphify` 的项目。
- 步骤与输入：对三份分别调用 `PreviewTemplateInitialization` 与 `ApplyTemplateInitialization`；对第三份再调用 `POST /api/projects/{id}/codegraph/ensure`（命令用假执行器）。
- 通过条件：三份结果中 `opencode.json` 的 `mcp.codegraph.enabled` 与 `mcp.graphify.enabled` 均为 `true`，`graphify` 命令为 `graphify-mcp --graph graphify-out/graph.json`；`.codex/config.toml` 含 `Nexus CodeGraph MCP` 与 `Nexus Graphify MCP` 两个受管块；`.mcp.json` 含 `codegraph` 与 `graphify`；`.gitignore` 受管块含 `.codegraph/`、`graphify-out/`、`.mcp.json`；`.claude/rules/structure-query-routing.md` 存在，且包含“graphify 默认”“返回空或找不到节点才用 CodeGraph 核实”“非空但不全不触发核实”三层含义；自定义 `opencode.json` 里原有的其他条目和 `instructions` 原样保留；第三份的 `ensure` 返回 200，不是 409。
- 测试替身与注入点：命令执行器（`codegraph init/sync`）。
- 留存：长期，`internal/catalog/template_initializer_test.go`、`internal/httpapi/server_test.go`
- 执行方式：`go test ./internal/catalog -run TestTemplateInitializationBothMCP -count=1`；`go test ./internal/httpapi -run TestCodeGraphEnsureAllowsGraphifyProjects -count=1`
- 状态：基于假设 D-08

<a id="tc-10"></a>
#### TC-10 graphify 有结果时 agent 直接采用，不再调用 CodeGraph

- 覆盖验收：AC-02
- 验收原文：「graphify 有结果时直接采用，不再调用 CodeGraph」
- 层级：联调
- 前置条件：sample 项目已按 T-06 初始化；opencode、Codex、Claude Code 各一个新会话，MCP 列表中两个工具都显示已连接；图谱已建好。
- 步骤与输入：在每个会话里问“`LoadUid` 被谁调用”；三种 agent 各做一次，保存工具调用记录。
- 通过条件：回答包含 `BuildServerDialog`；工具调用记录里只有 graphify 的工具，没有 `codegraph_*` 调用。
- 测试替身与注入点：无。
- 留存：长期·人工，操作人为实施者，记录在验收记录里的 TC-10 行，附工具调用截图或日志路径
- 执行方式：人工；`opencode mcp list` 确认连接后按步骤提问并记录
- 状态：基于假设 D-08

<a id="tc-11"></a>
#### TC-11 graphify 没查到时 agent 改用 CodeGraph 核实

- 覆盖验收：AC-03
- 验收原文：「改用 CodeGraph 核实，结论标明来源；仍为空时再用文本搜索，且回答不写“没有调用方”」
- 层级：联调
- 前置条件：同 TC-10；目标选 sample 项目里 graphify 报 `No unique node match` 的符号 `IsCurrentGeneration`（本机实测）。
- 步骤与输入：在每个会话里问“`IsCurrentGeneration` 被谁调用”。
- 通过条件：工具调用记录里先出现 graphify 的查询，随后出现 `codegraph_callers`；回答列出的调用方来自 CodeGraph 且标明来源；回答没有写“没有调用方”。
- 测试替身与注入点：无。
- 留存：长期·人工，记录在验收记录里的 TC-11 行
- 执行方式：人工，步骤同 TC-10
- 状态：基于假设 D-08

### M3 轻量地图及后台维护

<a id="tc-12"></a>
#### TC-12 地图文件往返无损，旧格式读成过期

- 覆盖验收：AC-06
- 验收原文：「期间被检索到时带“可能过期”标注」
- 层级：单元
- 前置条件：四份夹具：新格式（含 `id`、`status`、`basis`、目标 `hash`）；旧导航格式（nqp-server 现有文档去敏感值后的一份）；没有 `navigation` 的旧叙述文档；一个新格式文件在读取后被外部改过内容。
- 步骤与输入：`Load` 读取全部；对新格式调用 `SaveDomain` 再 `Load`；对被改过的文件用旧的 `Revision` 调用 `SaveDomain`。
- 通过条件：新格式条目原样读出；旧导航格式的每个条目 `Status=stale`、`ID` 非空且两次读取一致；旧叙述文档不出现在结果里且不报错；保存后再读与保存前逐字段相等；版本不符时返回 `ErrConflict` 且文件字节不变。
- 测试替身与注入点：无。
- 留存：长期，`internal/knowledgemap/map_test.go`
- 执行方式：`go test ./internal/knowledgemap -run TestMapStore -count=1`
- 状态：可执行

<a id="tc-13"></a>
#### TC-13 目标文件改名后条目跟随到新位置

- 覆盖验收：AC-04
- 验收原文：「改名的条目指向新位置」
- 层级：集成
- 前置条件：临时 git 仓库；条目目标为 `pkg/a/old.go` 中的符号 `Foo`，`Basis` 为提交 C1；C2 把文件改名为 `pkg/a/new.go`。分两种：内容不变；内容改了一行。另加一种：旧格式条目（无 `Basis`、无 `Hash`），改名发生在最近 50 个提交内。
- 步骤与输入：以 `Head=C2` 调用 `Validate`，变更来自真实 `git diff -M`。
- 通过条件：内容不变时目标路径为 `pkg/a/new.go`，条目 `Status=fresh`，`Report.Repaired=1`；内容改动时路径同样更新，但 `Status=stale`；旧格式条目的目标路径更新为 `pkg/a/new.go`，状态为 `stale`。
- 测试替身与注入点：无（用真实临时 git 仓库）。
- 留存：长期，`internal/knowledgemap/validate_test.go`
- 执行方式：`go test ./internal/knowledgemap -run TestValidateRename -count=1`
- 状态：可执行

<a id="tc-14"></a>
#### TC-14 被删除的文件或符号使目标、条目、领域依次移除

- 覆盖验收：AC-04
- 验收原文：「找不到的条目移除」
- 层级：集成
- 前置条件：临时 git 仓库；四个条目：(a) 目标文件被删除且无改名；(b) 文件仍在但符号已从文件中删除；(c) 条目有两个目标，其中一个被删除；(d) 一个领域的全部条目的目标都被删除；(e) 文件被改名但符号在新文件里不存在；(f) 获取 git 变更失败（`Basis` 已不存在）且目标文件缺失。
- 步骤与输入：`Validate` 后经 `SaveDomain` 写盘，再 `Load`。
- 通过条件：(a) 与 (b) 的条目只剩其余有效目标，无有效目标的条目被移除；(c) 条目保留且只剩一个目标；(d) 的领域文件被删除，`KnowledgeBase/project/index.md` 的领域列表不再含它；(e) 的目标被移除；(f) 的 `Validate` 不返回错误，缺失目标被移除且 `Report.RenameUnknown` 增加；`Report` 的各计数与上述一致。
- 测试替身与注入点：无。
- 留存：长期，`internal/knowledgemap/validate_test.go`
- 执行方式：`go test ./internal/knowledgemap -run TestValidateRemoval -count=1`
- 状态：可执行

<a id="tc-15"></a>
#### TC-15 目标文件内容变化但引用有效时条目标为过期

- 覆盖验收：AC-06
- 验收原文：「条目标为过期并排队重写」
- 层级：单元
- 前置条件：条目目标 `hash` 为文件旧内容的 sha256；文件内容被改一行，符号仍在；另有一个原为 `stale` 的条目，其目标文件内容与记录的哈希相同。
- 步骤与输入：调用 `Validate`。
- 通过条件：条目 `Status=stale`，目标全部保留，`Report.Stale=1`；文件内容未变的 `fresh` 条目保持 `fresh`；原为 `stale` 的条目仍为 `stale`。
- 测试替身与注入点：无。
- 留存：长期，`internal/knowledgemap/validate_test.go`
- 执行方式：`go test ./internal/knowledgemap -run TestValidateStale -count=1`
- 状态：可执行

<a id="tc-16"></a>
#### TC-16 地图命中带过期标注，失效目标不返回

- 覆盖验收：AC-06
- 验收原文：「期间被检索到时带“可能过期”标注」
- 层级：集成
- 前置条件：夹具项目的地图有三个条目：新鲜；`stale`；目标文件当前已不存在（在检索前被删除，地图尚未维护）。
- 步骤与输入：用匹配各条目问题的查询调用 `retrieve`；再把 `stale` 条目重写为 `fresh` 后重查。
- 通过条件：返回的“地图命中”里新鲜条目无标注；`stale` 条目标题后有“（可能过期）”；第三个条目不返回已不存在的路径，并带“（部分入口已失效）”；重写后同条目不再带“可能过期”；`diagnostics.searched[0].hits.knowledge` 等于返回的条目数；无地图时 `knowledgeBase.reason` 为 `map not generated`。
- 测试替身与注入点：无。
- 留存：长期，`internal/knowledgesync/find_test.go`
- 执行方式：`go test ./internal/knowledgesync -run TestFindMapHits -count=1`
- 状态：可执行

<a id="tc-17"></a>
#### TC-17 OpenWiki 输出过闸门才写入，含不存在的路径或符号时保留原条目

- 覆盖验收：AC-06
- 验收原文：「重写结果引用了不存在的路径或符号时不写入，保留原条目」
- 层级：集成
- 前置条件：假 OpenWiki Navigator 返回三种导航输出：全部合法；某目标路径不存在；某目标符号在文件里找不到；另有一个目标路径是 `../outside.go`；再有一个目标指向 `Packages/` 下确实存在的文件（不在候选范围）；另有一个 Markdown 目标把标题当作符号。
- 步骤与输入：对一个 `stale` 条目调用 `RewriteEntries`，经 `Gate` 后保存。
- 通过条件：合法输出写入后条目 `Status=fresh`、`Basis` 为当前 HEAD、目标 `Hash` 等于文件 sha256；不存在的路径/符号和范围外目标被丢弃并记告警；把标题当符号的 Markdown 目标按空符号保留；整条无合法目标时该条目被丢弃，原条目字节不变。
- 测试替身与注入点：假 OpenWiki Navigator，可注入 HEAD。
- 留存：长期，`internal/knowledgemap/generate_test.go`
- 执行方式：`go test ./internal/knowledgemap -run TestGate -count=1`
- 状态：基于假设 D-06

<a id="tc-18"></a>
#### TC-18 重复生成不新增同义领域

- 覆盖验收：AC-07
- 验收原文：「同一主题只有一个地图领域，不新增同义领域」
- 层级：集成
- 前置条件：已有领域 `client-authentication`（目标文件为 A、B、C）；假 OpenWiki 第二次生成时返回一个新领域 `client-session-auth`，目标文件为 A、B、D。
- 步骤与输入：运行 `GenerateDomains`，经 `Gate` 保存；再对完全不同文件的领域重复一次。
- 通过条件：新领域的目标文件有不低于 50% 已被已有领域引用时被拒绝，其条目并入已有领域，磁盘上领域数不变（本例 A、B、C 对 A、B、D：交集 2 ÷ 新领域 3 个文件，约 67%，并入）；文件不重合的新领域可以新建；同一输入连续生成两次，领域 ID 集合不变；并入后超过上限的条目被丢弃且任务结果里有告警。
- 测试替身与注入点：假 OpenWiki Navigator。
- 留存：长期，`internal/knowledgemap/generate_test.go`
- 执行方式：`go test ./internal/knowledgemap -run TestGenerateNoSynonymDomain -count=1`
- 状态：基于假设 D-06

<a id="tc-19"></a>
#### TC-19 领域条目数不超过上限

- 覆盖验收：AC-07
- 验收原文：「每个领域的条目数不超过上限（待定）」
- 层级：单元
- 前置条件：上限取默认 8（D-02）；假 OpenWiki 为一个领域返回 12 个条目。
- 步骤与输入：调用 `GenerateDomains` 与 `Gate`。
- 通过条件：保存后该领域恰有 8 个条目，保留的是 OpenWiki 输出里靠前的 8 个；任务结果里有告警，指出超出的 4 个被丢弃；规划提示要求 OpenWiki 按重要性从高到低排序。
- 测试替身与注入点：假 OpenWiki Navigator。
- 留存：长期，`internal/knowledgemap/generate_test.go`
- 执行方式：`go test ./internal/knowledgemap -run TestGateEntryCap -count=1`
- 状态：基于假设 D-02

<a id="tc-20"></a>
#### TC-20 OpenWiki 不可用时返回明确错误且不改地图

- 覆盖验收：AC-06
- 验收原文：「保留原条目」
- 层级：故障注入
- 前置条件：OpenWiki 不可用或 provider 未配置；项目已有一份地图。
- 步骤与输入：调用 `NewOpenWikiNavigator`（或注入返回 `ErrNavigatorNotConfigured` 的假 `Navigator`）与重写流程。
- 通过条件：返回 `ErrNavigatorNotConfigured`，错误信息列出缺少的 OpenWiki/ provider 配置；地图文件字节不变；检索照常返回地图命中。
- 测试替身与注入点：OpenWiki 可用性/provider 配置。
- 留存：长期，`internal/knowledgemap/generate_test.go`
- 执行方式：`go test ./internal/knowledgemap -run TestNavigatorNotConfigured -count=1`
- 状态：基于假设 D-06

<a id="tc-21"></a>
#### TC-21 连续提交后最终地图对应最后一次提交

- 覆盖验收：AC-05
- 验收原文：「最终地图对应最后一次提交」
- 层级：集成
- 前置条件：临时 git 仓库，地图有两个 `stale` 条目；假 OpenWiki 在 C1 的任务里阻塞到 ctx 取消；`Watcher` 用手动时钟；另有一个领域文件在任务运行期间被用户手改。
- 步骤与输入：连续产生提交 C1、C2；让 C2 的任务正常完成；再产生提交 C3，让手改过的领域在保存时版本不符。
- 通过条件：C1 的任务被取消，其间没有任何领域文件被写成半截；C2 任务完成后所有被重写的条目 `Basis` 为 C2，没有条目 `Basis` 为 C1；C3 任务里版本不符的领域被跳过且内容保持用户的版本；下一次提交再次尝试该领域。
- 测试替身与注入点：手动时钟、假 OpenWiki Navigator、真实临时 git 仓库。
- 留存：长期，`internal/knowledgemap/maintain_test.go`
- 执行方式：`go test ./internal/knowledgemap -run TestMaintainLatestCommit -count=1`
- 状态：基于假设 D-06

<a id="tc-22"></a>
#### TC-22 提交删除或改动文件后地图自动修复，检索不再返回失效入口

- 覆盖验收：AC-04
- 验收原文：「之后检索不再返回失效入口」
- 层级：集成
- 前置条件：临时项目有地图，条目 E1 引用文件 F1，条目 E2 引用文件 F2；`Watcher` 与假 OpenWiki Navigator 已就绪。
- 步骤与输入：提交删除 F1、改动 F2；任务结束后调用 `retrieve`，查询词匹配 E1、E2；再把 OpenWiki 置为不可用，重复一次提交；另用一个含 25 个 `stale` 条目的领域运行一次任务。
- 通过条件：E1 已从地图文件移除，`retrieve` 的结果里没有 F1；E2 先标 `stale`、重写通过闸门后变 `fresh`；OpenWiki 不可用时只做校验与标 `stale`，状态里写明原因，不报错；25 个 `stale` 条目的任务只重写前 20 个，其余 5 个保持 `stale`，本次失败的条目不在同一任务内重试；每次任务结束写一条 `map` 历史，各计数与实际一致，被打断的任务也有记录。
- 测试替身与注入点：手动时钟、假 OpenWiki Navigator、真实临时 git 仓库。
- 留存：长期，`internal/knowledgemap/maintain_test.go`
- 执行方式：`go test ./internal/knowledgemap -run TestMaintainAfterCommit -count=1`
- 状态：基于假设 D-06

### M4 老项目一键迁移与重新生成

<a id="tc-23"></a>
#### TC-23 重新生成成功后新地图取代旧文档

- 覆盖验收：AC-09
- 验收原文：「成功后取代旧文档」
- 层级：集成
- 前置条件：临时 git 仓库，已提交的 `KnowledgeBase/project/` 含旧叙述文档和旧导航文档；假 OpenWiki 返回合法导航输出；目录无未提交改动。
- 步骤与输入：先调用 `GET .../knowledge/map/replace-preview`，再调用 `POST .../knowledge/map/regenerate`；等任务结束。
- 通过条件：替换预览返回的文件清单与最终被取代的文件一致，且含 `managedBy` 标识；接口返回 202 与任务 ID；任务状态为 `done`；`KnowledgeBase/project/` 下旧文件全部消失，新地图文件存在且全部过闸门；`.gitkeep` 仍在；`KnowledgeBase/Setting.yaml` 未变；暂存目录已清理；写一条成功的 `regenerate` 历史，标明已取代旧文档。
- 测试替身与注入点：假 OpenWiki Navigator、临时 git 仓库。
- 留存：长期，`internal/knowledgesync/regenerate_test.go`
- 执行方式：`go test ./internal/knowledgesync -run TestRegenerateReplacesOldDocs -count=1`
- 状态：基于假设 D-01

<a id="tc-24"></a>
#### TC-24 重新生成失败时旧文档原样保留

- 覆盖验收：AC-09
- 验收原文：「失败时保留旧文档（假设）」
- 层级：故障注入
- 前置条件：同 TC-23；分别注入：OpenWiki 返回失败；OpenWiki 输出全部被闸门拒绝；OpenWiki 只返回远少于现有数量的领域；任务生成中途被取消；替换阶段文件改名失败。
- 步骤与输入：对每种情形各运行一次重新生成。
- 通过条件：五种情形下 `KnowledgeBase/project/` 的文件清单和内容字节都与执行前相同；暂存目录被清理；任务状态为 `failed` 并带原因；替换阶段失败后目录名已还原；每种情形各写一条 `regenerate` 历史，含失败原因。领域数少于现有的一半且现有不少于 3 个时按“输出骤减”失败处理，提示旧地图已保留。
- 测试替身与注入点：假 OpenWiki Navigator、可注入文件系统失败点。
- 留存：长期，`internal/knowledgesync/regenerate_test.go`
- 执行方式：`go test ./internal/knowledgesync -run TestRegenerateFailureKeepsOldDocs -count=1`
- 状态：基于假设 D-01

<a id="tc-25"></a>
#### TC-25 目录有未提交改动或已有任务在运行时拒绝执行

- 覆盖验收：AC-09
- 验收原文：「成功后取代旧文档，失败时保留旧文档（假设）」
- 层级：集成
- 前置条件：临时 git 仓库；情形 1：`KnowledgeBase/project/` 里一个旧叙述文档有未提交改动；情形 2：已有一个重新生成任务在运行；情形 3：只有 `managedBy: nexus-map` 的地图文件有未提交改动；情形 4：任务运行中、替换前用户又改了旧叙述文档。
- 步骤与输入：对两种情形各调用一次重新生成。
- 通过条件：情形 1、2 返回 409 且正文说明原因（未提交改动，或任务进行中），目录内容不变，没有创建暂存目录；情形 3 不阻止执行，替换后这些地图文件被取代；情形 4 放弃替换，旧文档保持用户改过的内容，状态写原因。
- 测试替身与注入点：临时 git 仓库、会阻塞的假 OpenWiki Navigator。
- 留存：长期，`internal/knowledgesync/regenerate_test.go`
- 执行方式：`go test ./internal/knowledgesync -run TestRegenerateRefusals -count=1`
- 状态：基于假设 D-01

<a id="tc-26"></a>
#### TC-26 迁移前检查逐项指出缺少的依赖

- 覆盖验收：AC-08
- 验收原文：「迁移前检查并明确提示缺少的依赖（graphify、其 MCP 依赖、CodeGraph）」
- 层级：故障注入
- 前置条件：命令执行器可模拟：正常；`graphify` 不存在；Python 版本低于 3.11.5；`graphify-mcp` 输出 `mcp not installed`；`codegraph` 不存在；项目不是 Git 仓库；OpenWiki 不可用或 provider 未配置。
- 步骤与输入：对每种情形调用 `Preflight`；用本机真实环境再调用一次。
- 通过条件：每种缺失情形下 `ok=false`，对应项 `ok=false` 且 `blocking=true`，`detail` 与 `hint` 非空并点名缺少的东西；只有 OpenWiki 未配置时 `ok` 仍为 `true`，该项 `blocking=false`；`POST migrate` 在 `ok=false` 时不执行任何写入。真实环境的结论和 `graphify-mcp` 判据的有效性记入验收记录。
- 测试替身与注入点：命令执行器、环境变量。
- 留存：长期，`internal/migration/migrate_test.go`
- 执行方式：`go test ./internal/migration -run TestPreflight -count=1`
- 状态：可执行

<a id="tc-27"></a>
#### TC-27 Go 项目一键迁移成功后检索、诊断、两种结构查询可用

- 覆盖验收：AC-08
- 验收原文：「完成后检索、诊断、两种结构查询可用」
- 层级：集成
- 前置条件：临时 Go 项目（Git 仓库，三个 `.go` 文件和一个 `README.md`），命令执行器模拟 graphify 与 CodeGraph 成功并生成图谱文件。
- 步骤与输入：`Preflight` 通过后调用 `Migrate`；再调用 `retrieve`、`knowledge/status`。
- 通过条件：项目含 `KnowledgeBase/Setting.yaml`、`opencode.json`、`.codex/config.toml`、`.mcp.json`、规则文件、`.gitignore` 受管块、`graphify-out/graph.json` 与 `.codegraph/`；`retrieve` 返回原文命中和诊断；`Setting.yaml` 含 `migration.version: 1`；状态接口 `migrated=true`；已向 `Watcher` 注册；返回里含地图任务 ID；再次调用 `Migrate` 不产生重复内容（文件字节不变）；写一条 `migrate` 历史，含各步骤结果。
- 测试替身与注入点：命令执行器、假 OpenWiki Navigator。
- 留存：长期，`internal/migration/migrate_test.go`
- 执行方式：`go test ./internal/migration -run TestMigrateGoProject -count=1`
- 状态：基于假设 D-03

<a id="tc-28"></a>
#### TC-28 C#（Unity）项目一键迁移成功且 graphify 能查到调用方

- 覆盖验收：AC-08
- 验收原文：「完成后检索、诊断、两种结构查询可用」
- 层级：集成
- 前置条件：环境变量 `NEXUS_TEST_REAL_TOOLS=1`；本机装有 graphify（含 MCP 依赖）与 CodeGraph；使用 sample 项目的临时副本（只复制 `Assets` 与 `tools`，去掉 `Library`）。
- 步骤与输入：调用 `Preflight`、`Migrate`；随后用 `graphify affected LoadUid` 与 `codegraph callers LoadUid` 查询。
- 通过条件：迁移返回成功；两个工具都返回调用方 `BuildServerDialog`；`retrieve` 对一份 Markdown 的唯一句返回命中。
- 测试替身与注入点：真实 graphify 与 CodeGraph。
- 留存：长期，`internal/migration/real_test.go`（环境变量打开才执行）
- 执行方式：`NEXUS_TEST_REAL_TOOLS=1 go test ./internal/migration -run TestMigrateUnityProject -count=1`
- 状态：可执行

<a id="tc-29"></a>
#### TC-29 迁移中任一步失败回退到迁移前状态

- 覆盖验收：AC-08
- 验收原文：「任一步失败不留半成品，原有状态仍可使用」
- 层级：故障注入
- 前置条件：两份临时 Go 项目：新项目（已有自定义 `opencode.json`、`.gitignore`，没有 `Setting.yaml`）；老项目（已有 `Setting.yaml`、旧受管块、一份已建好的 `.codegraph/`，`.mcp.json` 里有用户自己的服务）。分别在“应用模板初始化”“确保 CodeGraph”“首次建图”三步注入失败；另模拟进程在写入配置后、建图前退出。
- 步骤与输入：对每份项目的每个注入点调用一次 `Migrate`；之后立即用 `retrieve` 查询；进程退出的情形，重启后调用启动恢复。
- 通过条件：三次失败后项目文件树与迁移前逐字节相同（本次新建的 `Setting.yaml`、`.codex/config.toml`、`.mcp.json`、规则文件、`graphify-out/`、`.codegraph/` 都被删除，用户原有的 `opencode.json`、`.gitignore` 还原）；返回的结果指明失败的步骤和原因；失败后 `retrieve` 仍可用（项目没有 `Setting.yaml` 时给出降级说明）；没有向 `Watcher` 注册；老项目失败后 `Setting.yaml`、`.mcp.json`、`opencode.json`、`.codex/config.toml` 与迁移前逐字节相同，已有的 `.codegraph/` 没有被删除；进程退出的情形在下次启动时按日志还原，结果同上；失败时 `migrate` 历史记录失败的步骤与原因，回退后仍可读取。
- 测试替身与注入点：命令执行器的失败注入。
- 留存：长期，`internal/migration/migrate_test.go`
- 执行方式：`go test ./internal/migration -run TestMigrateRollback -count=1`
- 状态：基于假设 D-03

<a id="tc-30"></a>
#### TC-30 地图任务失败不回退迁移结果

- 覆盖验收：AC-08
- 验收原文：「完成后检索、诊断、两种结构查询可用」
- 层级：故障注入
- 前置条件：同 TC-27，但 OpenWiki 不可用或 provider 未配置（或假 Navigator 返回失败）。
- 步骤与输入：调用 `Migrate`；等地图任务结束；调用 `knowledge/status` 与 `retrieve`。
- 通过条件：`Migrate` 同步返回成功；迁移写入的全部文件和图谱仍在；地图任务状态为 `failed` 且带原因（OpenWiki 不可用时含缺少的 provider 配置）；`retrieve` 返回原文命中，诊断里 `knowledgeBase.reason` 为 `map not generated`；再点“重新生成”（恢复 OpenWiki 后）可成功。
- 测试替身与注入点：命令执行器、假 OpenWiki Navigator。
- 留存：长期，`internal/migration/migrate_test.go`
- 执行方式：`go test ./internal/migration -run TestMigrateMapFailureKeepsResult -count=1`
- 状态：基于假设 D-03

### M5 前端知识库页简化

<a id="tc-31"></a>
#### TC-31 状态接口给出图谱、原文索引、地图和缺失原因

- 覆盖验收：AC-10
- 验收原文：「可见迁移、重新生成、状态与诊断」
- 层级：集成
- 前置条件：四个夹具项目：已迁移且地图有 1 个过期条目；未迁移；已迁移但 graphify 未安装（假执行器）；前一期留下的老项目（有 `Setting.yaml` 和 `graphify-out/graph.json`，没有迁移标记）。
- 步骤与输入：对三个项目调用 `GET /api/projects/{id}/knowledge/status`；对一个项目让其中一个子状态读取失败。
- 通过条件：第一个项目 `migrated=true`、`map.entries` 与 `map.stale=1` 与夹具一致、`graph.installed=true`；第二个与第四个 `migrated=false`；第三个 `graph.installed=false` 且 `graph.reason` 含安装说明；OpenWiki 未配置时 `map.generatorConfigured=false` 且带原因；子状态读取失败时接口仍返回 200，该字段带 `reason`；响应里没有任何密钥或环境变量的值；`history` 每类至多 20 条且新的在前，重建服务实例后仍能读到。
- 测试替身与注入点：命令执行器、可注入的子状态失败。
- 留存：长期，`internal/httpapi/knowledge_status_test.go`
- 执行方式：`go test ./internal/httpapi -run TestKnowledgeStatus -count=1`
- 状态：可执行

<a id="tc-32"></a>
#### TC-32 知识库页没有旧入口，有迁移、重新生成、状态和诊断

- 覆盖验收：AC-10
- 验收原文：「看不到同步配置、提案审核、OpenWiki、gbrain 入口」
- 层级：联调
- 前置条件：`cd web && npm run build` 后启动 Nexus；两个项目：一个未迁移，一个已迁移。
- 步骤与输入：逐个打开两个项目的知识库页；在已迁移项目里点“重新生成地图”，核对确认框后确认并观察；在试查框输入一句问题；导入一个新项目并观察导入流程；检查项目列表、详情和侧栏。
- 通过条件：页面里没有旧的同步配置、范围规则、OpenWiki、gbrain、定时、提案审核、同步运行记录、目录浏览、图谱状态入口；有“最近自动任务”区，四类记录可见，造一次失败记录并核对失败原因显示；未迁移项目有迁移按钮和前置检查结果，缺依赖时按钮不可用并写明原因；已迁移项目有重新生成按钮，点击先弹确认框，列出将被取代的文件数和前几个文件名并标出手写文档，取消则不执行；确认后任务运行中按钮禁用并显示状态；试查框显示诊断（引擎、是否降级、是否零命中、查过与未查的项目）；导入新项目不再触发旧的知识初始化；项目列表、详情、侧栏里没有知识摘要。
- 测试替身与注入点：无。
- 留存：长期·人工，操作人为实施者，截图和结论记录在验收记录里的 TC-32 行
- 执行方式：人工；先 `npm run test:unit` 和 `npm run build` 通过，再按步骤操作
- 状态：可执行

### M6 旧体系移除

<a id="tc-33"></a>
#### TC-33 旧接口返回 404，保留的接口行为不变

- 覆盖验收：AC-11
- 验收原文：「旧体系的接口和后台调度已不存在」
- 层级：回归
- 前置条件：服务用测试装配启动；夹具项目已迁移。
- 步骤与输入：表驱动请求：`knowledge`（ScanBundle）、`sync-profile`、`sync-status`、`discovery-preview`、`initialize-preview`、`check-updates`、`runs`、`proposals`、`directory`、`validate`、`route`、`render`、`maintenance`、`export`、`graph/status`、`graph/sync`、`graph/rebuild`；另请求保留的：`global-relations`（GET）、`retrieve`、`knowledge/status`、`codegraph/ensure`、`rescan`、`template-sync/preview`。
- 通过条件：前一组全部返回 404；后一组全部返回 2xx 且响应内容与删除前一致；装配代码里不再创建旧调度器和知识图服务（以 `go build ./...` 通过且 T-17 之后 `go list` 无旧包为准）。
- 测试替身与注入点：测试装配。
- 留存：长期，`internal/httpapi/server_test.go`
- 执行方式：`go test ./internal/httpapi -run TestRemovedLegacyRoutes -count=1`
- 状态：可执行

<a id="tc-34"></a>
#### TC-34 构建依赖里没有旧包，项目 JSON 没有知识摘要

- 覆盖验收：[IA-03](#ia-03)
- 验收原文：无（实施内部验收）
- 层级：回归
- 前置条件：T-17 完成。
- 步骤与输入：运行 `go list -deps ./cmd/nexus-agents`；请求 `GET /api/projects`；运行 `go build ./...`、`go vet ./...`。
- 通过条件：依赖列表里没有 `knowledgegraph`、`gbrain`、`knowledgebase`，**`wikicompiler` 保留**（地图生成使用）；`knowledgedirectory` 只剩关系记录相关文件；项目 JSON 里没有 `knowledgeSummary` 字段；构建和静态检查通过。
- 测试替身与注入点：无。
- 留存：长期，`internal/httpapi/server_test.go`（JSON 部分）与 CI 里的依赖检查命令
- 执行方式：`go list -deps ./cmd/nexus-agents | grep -E "wikicompiler|knowledgegraph|gbrain|knowledgebase"`（应只出现 `wikicompiler`）；`go test ./internal/httpapi -run TestProjectsJSONNoKnowledgeSummary -count=1`
- 状态：可执行

<a id="tc-35"></a>
#### TC-35 新初始化的项目不含旧知识库技能与框架文档

- 覆盖验收：[IA-04](#ia-04)
- 验收原文：无（实施内部验收）
- 层级：回归
- 前置条件：空的临时项目目录，类型分别为 Go 与 Unity。
- 步骤与输入：调用 `PreviewTemplateInitialization` 与 `ApplyTemplateInitialization`。
- 通过条件：写入列表和落盘结果里没有 `kb-maintenance`、`kb-system-curator`、`KnowledgeBase/framework/`；`KnowledgeBase/Setting.yaml` 与 `KnowledgeBase/project/` 仍在受保护路径列表里，初始化既不写入也不删除它们；`nexus-knowledge-retrieval` 技能仍在。
- 测试替身与注入点：无。
- 留存：长期，`internal/catalog/template_initializer_test.go`
- 执行方式：`go test ./internal/catalog -run TestTemplateInitializationNoLegacyKB -count=1`
- 状态：可执行

## 4. 实施验收与出口标准

### 4.1 完成定义

- 功能：AC-01 至 AC-11 对应的用例全部通过（TC-01 至 TC-35 中除 IA 用例外的各条）；需求功能条目 R-5-01 至 R-5-06、R-3-01 由任务覆盖。
- 实施内部：IA-01 至 IA-04 对应的 TC-02、TC-07、TC-34、TC-35 通过。
- 决议：D-01 至 D-08 在各自推翻条件出现前保持默认假设，按 4.2 在所列假设下通过。
- 变更：CR-01、CR-02 由需求方裁决并回写需求文档。

### 4.2 发布门槛

- 可执行：状态为“可执行”的用例必须通过。
- 基于假设：在所列假设下通过：D-01 对应 TC-23、TC-24、TC-25；D-02 对应 TC-19；D-03 对应 TC-27、TC-29、TC-30；D-04 对应 TC-05、TC-06；D-05 对应 TC-01；D-06 对应 TC-17、TC-18、TC-20、TC-21、TC-22；D-08 对应 TC-09、TC-10、TC-11；D-09 对应 TC-22；D-10 对应 TC-33、TC-34、TC-36。假设被推翻时重新执行相关用例。
- 待实测：TC-07、TC-28 需要 `NEXUS_TEST_REAL_TOOLS=1` 和本机已装 graphify 与 CodeGraph；TC-10、TC-11、TC-32 为人工；TC-26 里 `graphify-mcp` 缺依赖的判据要在真实环境复核。
- 受阻：无。
- AC-08 按 CR-01 对齐后的口径验收：配置、规则、CodeGraph、建图任一步失败回到迁移前；地图是迁移后的异步步骤，失败不回退迁移结果。CR-01 未回写需求前，这一口径靠本文约定。
- 基线失败：章 0 列出的三个已有失败不计入本需求；其所在的包被删减时，用例的去向写入验收记录。

### 4.3 已知缺口

- R-7-01：graphify 返回非空但不全时不会触发 CodeGraph 核实；规则文件只注明这一缺口，没有强制，TC-10、TC-11 只验证两个典型情形下 agent 是否按规则走。
- “agent 是否照规则做”只做了人工抽查，没有统计。
- 常量、字段引用和 Unity 场景、prefab 对脚本的引用两个工具都查不到，不在验收内（R-4-03）。
- 已初始化的项目里旧技能副本会在下次模板同步被标为删除，行为 `[待实测]`，需单独核对。
- 地图描述的语义漂移只能靠“目标文件变化即重写”降低，确定性校验只保证引用没坏（R-7-03）。
- 地图生成依赖 OpenWiki 与其 provider；不可用时地图任务失败并提示，检索与迁移不受影响（D-06）。OpenWiki 的导航输出先转换成新地图格式再进闸门，转换会丢弃无效目标/条目并记告警。
- 重新生成与维护任务的状态在进程内保存，重启后显示 `unknown`。
- sample 类 Unity 项目里 `Packages/` 会让 graphify 图出现同名符号，需要 `.graphifyignore`；本期不处理。
- 地图条目上限 8 为默认值（D-02）；同义领域只按目标文件重合度拦截，目标文件不重合的同义领域不会被拦住。
- 地图文件由 Nexus 自动写入且不自动提交，工作区里会出现未提交的地图改动。
- 哈希读工作区文件而 `Basis` 取 HEAD，工作区有未提交改动的目标文件，其哈希与 `Basis` 提交的内容可能不一致。
- 数据目录里 `NEXUS_KNOWLEDGE_EXPORT_DIR` 下已有的旧导出文件不处理。
- 扫描范围没有界面入口，只有 `maxFileSizeKB`、`maxFilesPerRun` 两个限制生效，要调整只能手改 `Setting.yaml`；排除依赖目录这类需求留给后续的方案 A，出现第二个因依赖目录噪声而召回变差的项目时再开。
- 自动任务历史只保存在本机 Nexus 的数据目录里，换机器或清数据目录后丢失，每类只留最近 20 条。

### 4.4 验收步骤与记录

- 验收记录文件：`docs/implementation/2026-12-01-graphify-codegraph-simplification-acceptance.md`，由实施方在执行过程中创建并逐行填写，不回写需求文档。每行字段：AC 或 IA、用例、执行命令、红证据（实现前的失败输出摘要，或“无红证据”及原因）、结果（通过 / 未通过）、证据摘要、日期。附录 A 的“证据位置”指向该文件，“状态”按记录填写。
- 收口顺序：
  1. 全部批次的任务完成，各自用例通过。
  2. 各 AC 在验收记录里全部为通过；人工用例（TC-10、TC-11、TC-32）附截图或日志路径。
  3. IA-01 至 IA-04 为通过；CR-01、CR-02 由需求方裁决并回写需求文档。
  4. 按 4.2 发布门槛逐条核对，全部满足后才算本需求实施完成。
- 用例失败时先分类：实现不符合任务卡，修代码；任务卡写错但外部行为不变，只改本文受影响的任务（实现路径变更）；用户可见行为、范围或 AC 要变，提交附录 B 变更请求，受影响的任务和用例标“待复核”。

## 附录 A 追溯矩阵

| 需求编号 | 需求条目 | 任务 | 用例 | 证据位置 | 状态 |
|---|---|---|---|---|---|
| AC-01 | R-6-01 | T-03、T-04、T-05 | TC-04、TC-05、TC-06、TC-08、TC-36 | 待验收环节填写 | 未验证 |
| AC-02 | R-6-02 | T-06 | TC-09、TC-10 | 待验收环节填写 | 未验证 |
| AC-03 | R-6-03 | T-06 | TC-11 | 待验收环节填写 | 未验证 |
| AC-04 | R-6-04 | T-08、T-09、T-11 | TC-13、TC-14、TC-15、TC-16、TC-21、TC-22 | 待验收环节填写 | 未验证 |
| AC-05 | R-6-05 | T-01、T-11 | TC-01、TC-02、TC-21、TC-22、TC-37 | 待验收环节填写 | 未验证 |
| AC-06 | R-6-06 | T-07、T-08、T-09、T-10、T-11 | TC-12、TC-13、TC-14、TC-15、TC-16、TC-17、TC-18、TC-19、TC-20、TC-21、TC-22 | 待验收环节填写 | 未验证 |
| AC-07 | R-6-07 | T-10 | TC-17、TC-18、TC-19、TC-20 | 待验收环节填写 | 未验证 |
| AC-08 | R-6-08 | T-13 | TC-26、TC-27、TC-28、TC-29、TC-30 | 待验收环节填写 | 未验证 |
| AC-09 | R-6-09 | T-12 | TC-23、TC-24、TC-25 | 待验收环节填写 | 未验证 |
| AC-10 | R-6-10 | T-01、T-14、T-15 | TC-01、TC-02、TC-31、TC-32、TC-37 | 待验收环节填写 | 未验证 |
| AC-11 | R-6-11 | T-02、T-16、T-17 | TC-03、TC-33、TC-34 | 待验收环节填写 | 未验证 |
| R-2-01 | - | T-04、T-05 | TC-05、TC-06、TC-07、TC-08、TC-36 | - | - |
| R-2-02 | - | T-07 | TC-12 | - | - |
| R-2-03 | - | T-15 | TC-32 | - | - |
| R-3-01 | - | T-06、T-13 | TC-09、TC-10、TC-11、TC-26、TC-27、TC-28、TC-29、TC-30 | - | - |
| R-3-02 | - | T-04 | TC-05、TC-06、TC-36 | - | - |
| R-3-03 | - | T-06 | TC-09、TC-10、TC-11 | - | - |
| R-3-04 | - | T-10 | TC-17、TC-18、TC-19、TC-20 | - | - |
| R-3-05 | - | T-15 | TC-32 | - | - |
| R-3-06 | - | T-04 | TC-05、TC-06、TC-36 | - | - |
| R-4-01 | - | T-13 | TC-26、TC-27、TC-28、TC-29、TC-30 | - | - |
| R-4-02 | - | T-06 | TC-09、TC-10、TC-11 | - | - |
| R-4-03 | - | T-06 | TC-09、TC-10、TC-11 | - | - |
| R-4-04 | - | T-02 | TC-03 | - | - |
| R-4-05 | - | T-01、T-05 | TC-01、TC-02、TC-07、TC-08、TC-37 | - | - |
| R-5-01 | - | T-03、T-04、T-09 | TC-04、TC-05、TC-06、TC-16、TC-36 | - | - |
| R-5-02 | - | T-06 | TC-09、TC-10、TC-11 | - | - |
| R-5-03 | - | T-07、T-08、T-10、T-11 | TC-12、TC-13、TC-14、TC-15、TC-17、TC-18、TC-19、TC-20、TC-21、TC-22 | - | - |
| R-5-04 | - | T-12、T-13 | TC-23、TC-24、TC-25、TC-26、TC-27、TC-28、TC-29、TC-30 | - | - |
| R-5-05 | - | T-14、T-15 | TC-31、TC-32 | - | - |
| R-5-06 | - | T-16、T-17、T-18 | TC-03、TC-33、TC-34、TC-35 | - | - |
| R-7-01 | - | T-06 | TC-09、TC-10、TC-11 | - | - |
| R-7-02 | - | T-09 | TC-16 | - | - |
| R-7-03 | - | T-10 | TC-17、TC-18、TC-19、TC-20 | - | - |
| R-7-04 | - | T-12 | TC-23、TC-24、TC-25 | - | - |
| R-8-01 | - | T-12 | TC-23、TC-24、TC-25 | - | - |
| R-8-02 | - | T-10 | TC-17、TC-18、TC-19、TC-20 | - | - |
| R-8-03 | - | T-13 | TC-26、TC-27、TC-28、TC-29、TC-30 | - | - |

## 附录 B 需求变更请求和外部依赖

| 编号 | 关联决议 | 问题 | 为何超出实施范围 | 建议 |
|---|---|---|---|---|
| CR-01 | 无 | 一键迁移里地图生成是迁移之后的异步步骤，失败不回退已完成的配置与建图，只在状态里显示失败原因；AC-08 的“任一步失败不留半成品”按字面包含地图，两者不一致 | 改动 AC-08 的用户可见行为，需要需求方回写并重新确认 | AC-08 补充：“地图生成是迁移后的异步步骤，其失败不回退已完成的配置与建图，状态里显示失败原因，可通过‘重新生成’补；配置、规则、CodeGraph、建图任一步失败则回到迁移前” |
| CR-04 | 无 | AC-10 只写“状态与诊断”，实施里新增“自动任务历史”（图谱刷新、地图维护、重新生成、迁移各最近 20 条，重启后保留），需求没有写 | 新增用户可见的页面内容和本机存储，需要需求方确认 | AC-10 补充：知识库页可见自动任务（图谱刷新、地图维护、重新生成、迁移）的最近记录，含时间、提交、结果、失败原因 |
| CR-03 | 无 | AC-01 要求诊断与行为不变，而实施里 `engine` 与 `knowledgeBase.engine` 的取值改变（D-04），`directory` 路由被移除、`global-relations` 保留（D-10），需求没有写这些 | 属于对外接口行为的变化，需要需求方确认 | 需求补充：检索响应的引擎名取值变化可接受；`directory` 随旧体系移除，项目间关系记录（`global-relations`）保留 |
| CR-02 | 无 | 前一期需求的 C5（同一项目只启用一种结构能力）与 AC-10（同时启用被拒绝）被本需求取消 | 属于前一期文档的状态，需要需求方在前一期文档标注“已被 2026-12-01 需求取代” | 在前一期需求文档的 C5、AC-10 旁标注已被取代；前一期验收记录里的 TC-03、TC-04、TC-17 在本期按新行为改写或删除 |

## 附录 C 需求索引与实施内部验收

| 编号 | 类别 | 原文摘句 | 来源位置 | 需求侧编号 |
|---|---|---|---|---|
| R-2-01 | 目标 | 代码与文档原文、调用关系可直接查到；查不到时说明查了什么、为何没结果。 | §2<a id="r-2-01"></a> | G1 |
| R-2-02 | 目标 | 地图保持轻量，随 git 提交自动更新，过期的条目不冒充权威答案。 | §2<a id="r-2-02"></a> | G2 |
| R-2-03 | 目标 | 老项目在前端一键切换到新体系，旧的冗余入口和后台流程不再存在。 | §2<a id="r-2-03"></a> | G3 |
| R-3-01 | 功能 | Go 与 C#（Unity）项目、Claude Code / Codex / opencode 三种 agent | §3<a id="r-3-01"></a> | 无 |
| R-3-02 | 边界 | 项目组跨项目检索、检索结果的诊断字段 | §3<a id="r-3-02"></a> | 无 |
| R-3-03 | 边界 | CodeGraph 自身能力 | §3<a id="r-3-03"></a> | 无 |
| R-3-04 | 边界 | 文档正文的语义抽取 | §3<a id="r-3-04"></a> | 无 |
| R-3-05 | 边界 | 项目导入、项目组、模板库、基础设施页 | §3<a id="r-3-05"></a> | 无 |
| R-3-06 | 边界 | 前一期的原文索引与检索诊断 | §3<a id="r-3-06"></a> | 无 |
| R-3-07 | 非目标 | 不替换 CodeGraph：两者并存，使用顺序见 M2。 | §3<a id="r-3-07"></a> | 无 |
| R-3-08 | 非目标 | 不做文档语义图：地图只存入口映射，概念关系需要时再议。 | §3<a id="r-3-08"></a> | 无 |
| R-3-09 | 非目标 | 不查 Unity 场景和 prefab 对脚本的引用：两个工具都不支持（C3）。 | §3<a id="r-3-09"></a> | 无 |
| R-4-01 | 约束 | graphify 需要 Python 3.11.5 至 3.14，并安装其 MCP 依赖 | §4<a id="r-4-01"></a> | C1 |
| R-4-02 | 约束 | graphify 对同名符号返回歧义、对部分符号查不到节点；返回空不等于不存在 | §4<a id="r-4-02"></a> | C2 |
| R-4-03 | 约束 | graphify 与 CodeGraph 都查不到常量与字段的引用，也查不到 Unity 场景和 prefab 对脚本的引用。 | §4<a id="r-4-03"></a> | C3 |
| R-4-04 | 约束 | 老项目现有的 `Setting.yaml` 含旧体系的配置项，迁移后仍须能读取。 | §4<a id="r-4-04"></a> | C4 |
| R-4-05 | 约束 | 更新由 git 提交触发，项目须是 Git 仓库。 | §4<a id="r-4-05"></a> | C5 |
| R-5-01 | 功能 | 检索只依赖原文索引、graphify 和地图，诊断与项目组扩展行为不变。 | §5<a id="r-5-01"></a> | M1 |
| R-5-02 | 功能 | 同一项目同时配置两者；调用方、影响面、接口实现先用 graphify，没查到才用 CodeGraph 核实。 | §5<a id="r-5-02"></a> | M2 |
| R-5-03 | 功能 | 只存“问题 → 文件 + 符号 + 用途”，随提交校验、修复、重写。 | §5<a id="r-5-03"></a> | M3 |
| R-5-04 | 功能 | 写入配置、建图、写入 agent 配置与使用规则、按新方式生成地图。 | §5<a id="r-5-04"></a> | M4 |
| R-5-05 | 功能 | 去掉旧入口，只留迁移、重新生成、状态与诊断。 | §5<a id="r-5-05"></a> | M5 |
| R-5-06 | 功能 | 移除提案审核、gbrain、旧同步配置入口及其对外接口；生成结果经自审后自动应用；保留 OpenWiki 生成与提交触发的更新。 | §5<a id="r-5-06"></a> | M6 |
| R-6-01 | 验收 | 前一期 AC-01 至 AC-06 全部仍通过，原文检索、无命中、诊断、项目组扩展行为不变。 | §6<a id="r-6-01"></a> | AC-01 |
| R-6-02 | 验收 | graphify 有结果时直接采用，不再调用 CodeGraph。 | §6<a id="r-6-02"></a> | AC-02 |
| R-6-03 | 验收 | 改用 CodeGraph 核实，结论标明来源；仍为空时再用文本搜索，且回答不写“没有调用方”。 | §6<a id="r-6-03"></a> | AC-03 |
| R-6-04 | 验收 | 后台校验后，改名的条目指向新位置，找不到的条目移除；之后检索不再返回失效入口。 | §6<a id="r-6-04"></a> | AC-04 |
| R-6-05 | 验收 | 新提交打断尚未完成的更新，最终地图对应最后一次提交。 | §6<a id="r-6-05"></a> | AC-05 |
| R-6-06 | 验收 | 条目标为过期并排队重写，期间被检索到时带“可能过期”标注；重写结果引用了不存在的路径或符号时不写入，保留原条目。 | §6<a id="r-6-06"></a> | AC-06 |
| R-6-07 | 验收 | 同一主题只有一个地图领域，不新增同义领域；每个领域的条目数不超过上限（待定）。 | §6<a id="r-6-07"></a> | AC-07 |
| R-6-08 | 验收 | 迁移前检查并明确提示缺少的依赖（graphify、其 MCP 依赖、CodeGraph）；完成后检索、诊断、两种结构查询可用；任一步失败不留半成品，原有状态仍可使用。 | §6<a id="r-6-08"></a> | AC-08 |
| R-6-09 | 验收 | 按新方式重建地图；成功后取代旧文档，失败时保留旧文档（假设）。 | §6<a id="r-6-09"></a> | AC-09 |
| R-6-10 | 验收 | 看不到同步配置、提案审核、OpenWiki、gbrain 入口；可见迁移、重新生成、状态与诊断。 | §6<a id="r-6-10"></a> | AC-10 |
| R-6-11 | 验收 | 仍能读取；旧体系的接口和后台调度已不存在。 | §6<a id="r-6-11"></a> | AC-11 |
| R-7-01 | 风险 | graphify 返回非空但不全（本机实测 `GetCurrentMilliseconds` 少 1 个文件），“空才核实”的规则兜不住，agent 可能漏掉影响。 | §7<a id="r-7-01"></a> | R1 |
| R-7-02 | 风险 | 地图过期窗口内被当作权威答案。 | §7<a id="r-7-02"></a> | R2 |
| R-7-03 | 风险 | 地图描述的语义随代码漂移，确定性校验只保证引用没坏。 | §7<a id="r-7-03"></a> | R3 |
| R-7-04 | 风险 | 迁移或重新生成误删旧文档。 | §7<a id="r-7-04"></a> | R4 |
| R-8-01 | 待定 | 重新生成成功后取代旧文档、失败时保留（AC-09，假设） | §待确认<a id="r-8-01"></a> | 无 |
| R-8-02 | 待定 | 每个地图领域的条目数上限（AC-07） | §待确认<a id="r-8-02"></a> | 无 |
| R-8-03 | 待定 | 一键迁移是否支持批量多项目；本文按单项目处理（假设） | §待确认<a id="r-8-03"></a> | 无 |

#### 实施内部验收（IA）

| 编号 | 类别 | 验收内容 |
|---|---|---|
| IA-01 | 实施验收 | 后台调度被停止或项目被注销后，没有遗留的任务和 goroutine<a id="ia-01"></a> |
| IA-02 | 实施验收 | 提交新增一个调用后，graphify 图能查到新调用方<a id="ia-02"></a> |
| IA-03 | 实施验收 | 服务的构建依赖里没有 knowledgegraph、gbrain、knowledgebase；wikicompiler 保留（地图生成使用）；knowledgedirectory 只剩关系记录相关文件，项目 JSON 里没有 knowledgeSummary<a id="ia-03"></a> |
| IA-04 | 实施验收 | 新初始化的项目不含旧知识库技能与框架文档，且保留 Setting.yaml 与 project/.gitkeep<a id="ia-04"></a> |

## 附录 D 待确认事项与决议

| 编号 | 关联需求 | 处置 | 决议或假设 | 推翻或解除条件 | 影响 | 负责人 |
|---|---|---|---|---|---|---|
| D-01 | R-8-01 | 默认假设 | 重新生成成功后取代 `KnowledgeBase/project/` 整个目录，失败时保留；开始前和替换前各检查一次，要求其中不是 `managedBy: nexus-map` 的文件在 git 中无未提交改动，否则返回 409；Nexus 自己写入的地图文件有未提交改动不阻止；不另做备份，以 Git 历史作回退 | 需求方要求保留旧文档副本，或要求在有未提交改动时仍可执行 | T-12、TC-23、TC-24、TC-25 | 需求方<a id="d-01"></a> |
| D-02 | R-8-02 | 默认假设 | 每个地图领域最多 8 条；依据是 nqp-server 现有 21 篇导航型文档每篇 4 至 6 条 | 联调数据显示 8 条放不下典型领域，或需求方指定其他数值 | T-10、TC-19 | 需求方<a id="d-02"></a> |
| D-03 | R-8-03 | 默认假设 | 一键迁移按单个项目执行，不提供批量入口 | 需求方要求批量迁移 | T-13、TC-27、TC-29、TC-30 | 需求方<a id="d-03"></a> |
| D-04 | R-6-01 | 默认假设 | 检索响应的 `engine` 改为 `source-index`，`diagnostics.knowledgeBase.engine` 改为 `map`，其余字段不变；响应字段集合不变（TC-04 守住） | 有外部消费者按 `fts5`、`gbrain` 取值分支 | T-04、TC-05、TC-06 | Nexus 开发<a id="d-04"></a> |
| D-05 | R-4-05 | 默认假设 | 每 30 秒轮询一次 HEAD，不在项目里装 git 钩子 | 联调发现轮询延迟不可接受，或需求方同意装钩子 | T-01、TC-01 | Nexus 开发<a id="d-05"></a> |
| D-06 | R-5-03 | 默认假设 | 地图生成和重写使用 OpenWiki 导航模式，沿用现有 OpenWiki provider 配置；OpenWiki 不可用时地图任务失败并提示缺什么，检索与迁移不受影响 | 需求方要求改用其他生成通道，或要求 OpenWiki 不可用时阻止迁移 | T-10、T-11、T-12、TC-17、TC-18、TC-20、TC-21、TC-22 | Nexus 开发<a id="d-06"></a> |
| D-07 | R-5-06 | 默认假设 | 不删除 Nexus 自身仓库的 `KnowledgeBase/`、`openwiki/` 和 `docs/superpowers/plans/` 下的旧计划文档，只删代码、模板技能和脚本 | 需求方要求同时清理这些内容 | T-18 | 需求方<a id="d-07"></a> |
| D-08 | R-3-01 | 默认假设 | Claude Code 的项目级 MCP 配置写入 `.mcp.json`；该文件被 Claude Code 读取为推断 | 联调时 Claude Code 不读取该文件，或需求方指定其他方式 | T-06、TC-09、TC-10、TC-11 | Nexus 开发<a id="d-08"></a> |
| D-09 | R-5-03 | 默认假设 | 每次地图维护任务最多重写 20 个条目，其余保持 `stale` 留到下一次提交继续，本次失败的条目在同一任务内不重试 | 联调数据显示 20 条过少或过多，或需求方指定其他数值 | T-11、TC-22 | Nexus 开发<a id="d-09"></a> |
| D-10 | R-3-02 | 默认假设 | `directory` 路由（由知识库文档构建的目录条目）随旧体系移除；`global-relations`（项目间关系记录）保留，`knowledgedirectory` 包只留关系记录部分；检索客户端脚本去掉对 `directory` 的依赖 | 需求方确认项目间关系记录也属旧体系需移除，或要求保留 `directory` | T-04、T-16、T-17、TC-33、TC-34、TC-36 | 需求方<a id="d-10"></a> |
