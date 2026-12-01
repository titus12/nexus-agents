# Graphify 检索实施验收记录

- 实施文档：`docs/implementation/2026-11-30-graphify-retrieval-implementation.md`
- 代码基线：`7d1ede7`（0.3/develop），实施日期 2026-11-30
- 环境：Windows；Go 1.26.4；Graphify 0.9.99（`D:\workspace\poc\graphify\venv\Scripts` 加入 PATH）
- 说明：T-09（D-04）与 T-11（D-05）仍受阻，未实施；TC-16、TC-18 计为未通过。

## 用例执行记录

| AC/IA | 用例 | 执行命令 | 红证据 | 结果 | 证据摘要 | 日期 |
|---|---|---|---|---|---|---|
| AC-01 | TC-01 含唯一规则句的 Markdown 被建索引，按关键词查到原文和行号 | `go test ./internal/sourceindex -run TestIndexSearchFindsRuleSentence -count=1` | 实现前：`stat index: The system cannot find the file specified`（索引未创建、无命中） | 通过 | 索引文件持久化；命中 `docs/rules.md` 覆盖规则所在行并含完整规则句；重叠块合并为 1 条；查询前后索引文件大小与 mtime 不变；两字符查询 `TermsUsed=0` | 2026-11-30 |
| IA-02 | TC-02 只索引 Go、C#、Markdown，排除目录里的内容查不到 | `go test ./internal/sourceindex -run TestScanExclusions -count=1` | 无红证据：用例与 `scan.go` 同批完成 | 通过 | 排除 `KnowledgeBase/`、`Library/`、`openwiki/`、`graphify-out/`、`.txt`、`.js` 与超大文件；`MaxFiles=2` 时只索引前两个文件，状态 `truncated=true`、`files=2` | 2026-11-30 |
| AC-10 | TC-03 同时启用 CodeGraph 与 Graphify 被拒绝 | `go test ./internal/knowledgesync -run TestProfileProviderExclusive -count=1` | 无红证据：用例与 `profile.go` 同批完成 | 通过 | `codegraph,graphify` 被拒且包含“只能选一种”；`bogus` 被拒且包含 `provider`；`graphify` 通过；被拒画像未写盘；旧画像无 `provider` 时按 CodeGraph 处理且保存不新增字段 | 2026-11-30 |
| IA-01 | TC-04 不写 provider 时行为不变，选 graphify 时同步不取 CodeGraph 证据 | `go test ./internal/knowledgesync -run TestSyncCodeGraphByProvider -count=1` | 无红证据：用例与 `service.go` 同批完成 | 通过 | 无 `provider` 项目调用 `Summary`/`Impact` 且提案含 CodeGraph 证据；`graphify` 项目两者调用 0 次、提案无 CodeGraph 证据、同步成功；`/codegraph/ensure` 对 graphify 项目返回“使用 Graphify”且命令执行 0 次（`TestProjectCodeGraphEnsureRejectsGraphifyProvider`） | 2026-11-30 |
| AC-02 | TC-05 一次改动 35 个文件后，更新不调用模型且新内容可查 | `go test ./internal/sourceindex -run TestRefreshThirtyFiveNoModel -count=1` | 无红证据：用例与 `Refresh` 同批完成 | 通过 | 800 文件夹具；改动 35 个文件后直接 `EnsureFresh`；计数 HTTP 传输收到 0 次请求；耗时约 2.3 秒（上限 60 秒）；3 个唯一词均命中新内容 | 2026-11-30 |
| AC-03 | TC-06 删除函数、改名文件后，旧符号和旧路径不再出现 | `go test ./internal/sourceindex -run TestRefreshDeleteRename -count=1` | 无红证据：用例与 `Refresh` 同批完成 | 通过 | 删除 `RemovedSymbol`、改名 `old_file.go`→`new_file.go` 后旧符号与旧路径均查不到；`KeptSymbol` 命中新路径；取消上下文的刷新失败后旧索引仍可查且状态 `failed` 带原因；可注入时钟下 60 秒内不再重试 | 2026-11-30 |
| AC-01 | TC-07 检索接口返回含原文和行号的命中 | `go test ./internal/knowledgesync -run TestFindKnowledgeIncludesRawHits -count=1` | 无红证据：用例与 `find.go` 同批完成 | 通过 | GBrain 成功、GBrain 降级、`engine=fts5` 三条路径的 `loadedKnowledgeMarkdown` 均含“原文命中”、`docs/rules.md:<行号>` 与 `E9137`；`tokenBudget.usedTokens` 在 6000 以内且包含原文用量 | 2026-11-30 |
| AC-04 | TC-08 答案不在仓库时返回无命中，不以无关内容充数 | `go test ./internal/knowledgesync -run TestFindKnowledgeNoHit -count=1` | 无红证据：用例与 `find.go` 同批完成 | 通过 | 随机词返回“无命中”且不含“原文命中”段；两字符查询写“查询词少于 3 个字符”且不写“无命中”；索引构建中写“原文索引尚未就绪，暂无原文结果” | 2026-11-30 |
| AC-05 | TC-09 四种“没有结果”的情形在诊断里可区分 | `go test ./internal/knowledgesync -run TestFindDiagnostics -count=1` | 无红证据：用例与诊断字段同批完成 | 通过 | 无同步配置：`knowledgeBase.reason` 含 `knowledge sync profile not found`、`degraded=true`；GBrain 无文档：`engine=fts5`、`degraded=true`、原因非空；零命中：`zeroHit=true`、`complete=true`、`degraded=false`；索引构建中：`rawIndex.state=building`、`complete=false`、`zeroHit=false` | 2026-11-30 |
| AC-06 | TC-10 默认只查当前项目，无命中或点名时才扩展 | `go test ./internal/httpapi -run TestFindScopeExpansion -count=1` | 无红证据：用例与 `findProjectKnowledge` 同批完成 | 通过 | 默认仅 `proj-a`、`reason=current`、`scope=project`；无命中后扩展且 `proj-b`/`proj-c` 为 `group-expanded`；问题含“Project Beta”时只扩展 `proj-b`、`reason=named` | 2026-11-30 |
| AC-06 | TC-11 未配置项目组时明确说明无法扩展 | `go test ./internal/httpapi -run TestFindNoGroupStatement -count=1` | 无红证据：用例与 `findProjectKnowledge` 同批完成 | 通过 | 无项目组时 `notSearched` 含“未配置项目组，无法扩展”；`zeroHit=true` | 2026-11-30 |
| AC-07 | TC-12 同名符号分属两个项目时分别列出候选 | `go test ./internal/httpapi -run TestFindSameNameCandidates -count=1` | 无红证据：用例与 `findProjectKnowledge` 同批完成 | 通过 | 响应含 `## 项目 `proj-a`` 与 `## 项目 `proj-b`` 两个独立块，各自带 `docs/guide.md:<行号>` 与 `Kickout`，未合并或择一；原因为 `current`/`named` | 2026-11-30 |
| IA-03 | TC-13 Graphify 不可用或刷新失败时同步不失败并说明原因 | `go test ./internal/knowledgesync -run TestGraphifyUnavailableNonFatal -count=1` | 实现前：`run warnings must explain the Graphify failure: []string{}` | 通过 | 刷新超时后同步仍成功，`run.warnings` 含 Graphify 失败说明，旧 `graph.json` 保留；找不到命令时 `Status` 返回“Python 3.11.5”原因；同项目并发触发只启动 1 次 `graphify update` | 2026-11-30 |
| AC-08 | TC-14 刷新后新增函数可被 Graphify 查到 | `go test ./internal/knowledgesync -run TestGraphifyRefreshReflectsNewCaller -count=1` | 无红证据：用例依赖真实 Graphify 图文件，实现后首次运行即通过 | 通过（真实 Graphify 0.9.99） | 新增 `FreshCaller` 调用 `CallKickout` 后刷新，`graphify affected CallKickout` 输出含 `FreshCaller` 与 `service/refresh.go` | 2026-11-30 |
| AC-08 | TC-15 Go 夹具上采集调用方召回率和精确率 | `go test ./internal/knowledgesync -run TestGraphifyGoCallers -count=1 -v` | 无红证据：采集类用例，不做数字断言 | 采集完成，未判定（D-03） | Kickout 0%/100%（返回空，已知同名方法漏报）；CallKickout 100%/100%；Dispatch 100%/100%；Notify 0%/100%（返回空，接口分派无静态边；标准答案已按 F-08 修正为 Dispatch）；汇总 avgRecall=0.50、avgPrecision=1.00、emptyTargets=Kickout,Notify | 2026-11-30 |
| AC-08 | TC-18 agent 指引含“结构查询返回空须复核”规则 | 未执行 | - | 未通过（受阻于 D-05） | T-11 未开工 | 2026-11-30 |
| AC-08 | TC-19 agent 能通过 MCP 看到并调用 Graphify 的结构查询工具 | 人工：列出 MCP 工具并对已知函数调用 `affected` | - | 未验证 | 未在装有 Graphify + opencode/Codex 的联调机上执行；TC-17 已验证模板写入 `graphify-mcp` | 2026-11-30 |
| AC-10 | TC-17 模板初始化只写入所选工具的 MCP 配置 | `go test ./internal/catalog -run TestTemplateInitializationProvider -count=1` | 无红证据：用例与 `template_initializer.go` 同批完成 | 通过 | 未设置与 `codegraph`：`.codex/config.toml` 与 `opencode.json` 与改动前逐字一致且无 `graphify-out/`；`graphify`：Codex 含 `graphify-mcp`、无 `codegraph`，`opencode.json` 中 graphify 启用/codegraph 禁用，忽略块含 `graphify-out/`；切回 `codegraph` 后无残留 Graphify 块；不完整受管块报冲突且不覆盖 | 2026-11-30 |
| AC-09 | TC-16 C# 夹具上采集调用方召回率和精确率 | 未执行 | - | 未通过（受阻于 D-04） | 缺独立来源的 C# 标准答案，T-09 未开工 | 2026-11-30 |

## 追溯矩阵状态

| 需求 | 状态 | 说明 |
|---|---|---|
| AC-01 至 AC-07 | 通过 | 对应用例全部通过 |
| AC-08 | 采集完成，未判定 | TC-14 通过；TC-15 只采集；TC-18 受阻 D-05；TC-19 未验证（4.2） |
| AC-09 | 未通过 | 受阻于 D-04（TC-16） |
| AC-10 | 通过 | TC-03、TC-17 通过 |
| IA-01 | 通过 | TC-04 通过 |
| IA-02 | 通过 | TC-02 通过 |
| IA-03 | 通过 | TC-13 通过 |

## 全量回归

- 命令：`go test ./... -count=1`
- 结果：新增代码包与用例全部通过；仅出现基线 `7d1ede7` 已存在的失败。已在独立 worktree 上复现并确认不属本次改动：
  - `internal/httpapi`：`TestWebUIAssetServesFromVueDist`（Vue dist 资产缺失）、`TestInfrastructureEndpoint`（本机 OpenWiki 版本元数据不符）
  - `internal/knowledgebase`：`TestRetrievalEvalRegression`（评测语料检索质量为 0，基线同样失败）
  - `internal/knowledgesync`：`TestDeterministicPolicyIncludesRootFilesAndDirectoryDescendants`（本机 git 枚举结果不符，基线同样失败）

## 未实施与已知缺口

- T-09 / TC-16：受阻于 D-04，未实施。
- T-11 / TC-18：受阻于 D-05（CR-01 未裁决），未实施；`templates/AGENTS.md` 未加入该规则。
- TC-19：联调项，本轮未执行。
- `modernc.org/sqlite` 的 FTS5 trigram 分词已由 TC-01/TC-02/TC-05/TC-06 实测可用。
- Graphify 未安装时，检索诊断暂不带出 Graphify 状态（诊断结构只覆盖原文索引与知识库，见实施文档 T-05）。`GraphifyCLI.Status` 已提供可读原因。
- retrieve 路由默认只查当前项目；`knowledge/directory` 路由仍按项目组，默认范围暂时不一致（实施文档 4.3）。