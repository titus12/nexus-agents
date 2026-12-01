# graphify + CodeGraph 简化验收记录

> 对应实施文档：`docs/implementation/2026-12-01-graphify-codegraph-simplification-implementation.md`
> 记录由实施方在本轮执行中填写；未回写需求文档。
>
> 2026-12-01 修订：需求 §3/M3/M6 明确保留 OpenWiki 生成。T-10/T-12/T-17 已按“OpenWiki 导航模式生成 → 转换为轻量地图 → 确定性闸门”重做；直连模型生成器已移除，`wikicompiler` 保留。TC-17..TC-25、TC-34 已用新的假 OpenWiki 用例重新执行通过。

## 验证环境

- Go 1.26.4（Windows），Node v24.14.1。
- 全量构建：`go build ./...` 通过。
- 静态检查：`go vet ./...` 通过。
- 全量测试：`go test ./... -count=1` 仅 `internal/infraagent` 的 `TestManagerAllowsOnlyOneRunningJob` 在全量并发下偶发失败，单独 `-count=3` 通过；其余包全部通过。
- Python 用例集：`python cmd/run_tests.py` 894 条，14 条失败/错误集中在 `test_active_runtime_skill_binding`、`test_multica_dispatch_assignment`、`test_prompt_bundle_dispatch`、`test_requirements_recommendation_submission`、`test_requirements_retry_alignment`、`test_workflow_self_review`。这些文件与 `cmd/orchestrator` 均未在本次改动中修改，`_skill_lock` 自 `5caa996 refactor: workflows , skills` 起固定返回 `status=retired`，与知识库/地图改动无关。
- 前端：`cd web && npm run test:unit`（17/17 通过）、`npm run build` 通过。
- 模板校验：`python scripts/verify_template_catalog.py` 通过。
- 真实工具（`NEXUS_TEST_REAL_TOOLS=1`）未执行；TC-10、TC-11、TC-28、TC-32 已用本机 sample 项目人工联调，见下表。

## 结果

| AC/IA | 用例 | 执行命令 | 红证据 | 结果 | 证据摘要 | 日期 |
|---|---|---|---|---|---|---|
| AC-01 | TC-04 | `go test ./internal/httpapi -run TestRetrieveResponseShape -count=1` | 类型搬迁前生成 getdata 基线；搬迁后字段集合保持一致 | 通过 | 响应顶层/diagnostics/searched[]/tokenBudget 字段与基线一致 | 2026-12-01 |
| AC-01 | TC-05 | `go test ./internal/sourceindex -count=1`；`go test ./internal/knowledgesync -run "TestFind" -count=1`；`go test ./internal/httpapi -run "TestFindScopeExpansion|TestFindNoGroupStatement|TestFindSameNameCandidates" -count=1` | T-04 改造前旧用例断言 gbrain/fts5；改造后失败并改写 | 通过 | `engine=source-index`、无同步配置时降级说明、零命中与截断提示保持 | 2026-12-01 |
| AC-01 | TC-06 | `go test ./internal/knowledgesync -run TestFindWithoutKnowledgeBase -count=1` | 实现前无地图时无 reason 断言 | 通过 | 无 `KnowledgeBase/project` 时原文命中照常，`knowledgeBase.reason=map not generated` | 2026-12-01 |
| AC-01 | TC-08 | `go test ./internal/knowledgesync -run TestGraphifyRefreshFailureNonFatal -count=1` | 刷新失败历史与降级路径为新行为 | 通过 | 刷新失败不阻断检索；每种情形写 `graph` 历史 | 2026-12-01 |
| AC-01 | TC-36 | `go test ./internal/httpapi -run TestFindKnowledgeClientScript -count=1` | 客户端原先请求 `knowledge/directory` | 通过 | 只请求 `retrieve`，`entries=[]`，projectRoots 来自 `projectIds` | 2026-12-01 |
| AC-02 | TC-09 | `go test ./internal/catalog -run TestTemplateInitializationBothMCP -count=1`；`go test ./internal/httpapi -run TestCodeGraphEnsureAllowsGraphifyProjects -count=1` | 旧 provider 用例断言二选一，改造后失败并改写 | 通过 | opencode/.codex/.mcp.json/.gitignore/规则文件同时写入两个工具 | 2026-12-01 |
| AC-02 | TC-10 | 人工联调：sample 项目下 `claude -p "LoadUid 被谁调用？…"`、`opencode run --auto "…"` | 无红证据（人工） | 通过（Claude Code） | Claude Code 只调用 `mcp__graphify__affected`，回答含 `BuildServerDialog`，没有调用 CodeGraph；OpenCode 先用 `graphify_query_graph`/`graphify_affected`，但仍额外调用了一次 `codegraph_codegraph_callers`（记录 `%TEMP%\opencode\tc10-opencode.json`）；Codex 因本机配置的 `gpt-6.2-sol` 对该账号不可用，未执行 | 2026-12-01 |
| AC-03 | TC-11 | 人工联调：sample 项目下 `claude -p "IsCurrentGeneration 被谁调用？…"`、`opencode run --auto "…"` | 无红证据（人工） | 通过 | graphify 对 `IsCurrentGeneration` 返回 `No unique node match`，随后 `codegraph_callers` 返回 20 个调用方；两个会话都在回答里标明结论来自 CodeGraph，没有写“没有调用方”，OpenCode 回答还注明 CodeGraph 不覆盖 Unity 场景/prefab 引用 | 2026-12-01 |
| AC-04 | TC-13 | `go test ./internal/knowledgemap -run TestValidateRename -count=1` | 校验器实现前不存在 | 通过 | 改名跟随、内容变化标 stale、旧格式改名可跟随 | 2026-12-01 |
| AC-04 | TC-14 | `go test ./internal/knowledgemap -run TestValidateRemoval -count=1` | 同上 | 通过 | 删除文件/符号逐级移除目标与条目；领域为空时删除 | 2026-12-01 |
| AC-04 | TC-15 | `go test ./internal/knowledgemap -run TestValidateStale -count=1` | 同上 | 通过 | 内容变化条目 stale，未变化与已 stale 条目保持 | 2026-12-01 |
| AC-04 | TC-16 | `go test ./internal/knowledgesync -run TestFindMapHits -count=1` | 检索中无地图段 | 通过 | 过期标注、失效目标不返回、命中计数正确 | 2026-12-01 |
| AC-04 | TC-21 | `go test ./internal/knowledgemap -run TestMaintainLatestCommit -count=1` | Watcher/维护链路实现前不存在 | 通过 | 最终地图对应最后一次提交 | 2026-12-01 |
| AC-04 | TC-22 | `go test ./internal/knowledgemap -run TestMaintainAfterCommit -count=1` | 同上 | 通过 | 删除/改动后自动修复；OpenWiki 不可用时只校验；单次最多重写 20 条 | 2026-12-01 |
| AC-05 | TC-01 | `go test ./internal/projectjobs -run TestWatcher -count=1` | 包与用例实现前不存在（编译失败） | 通过 | 只保留最后一次提交；旧任务先退出；重启补跑 | 2026-12-01 |
| AC-05 | TC-02 | 同上 | 同上 | 通过 | 读失败隔离、Unregister/Stop 无遗留、WithExclusive 补跑 | 2026-12-01 |
| AC-05 | TC-37 | `go test ./internal/projectjobs -run TestHistory -count=1` | 同上 | 通过 | 每类 20 条、重启保留、原子写不损坏 | 2026-12-01 |
| AC-06 | TC-12 | `go test ./internal/knowledgemap -run TestMapStore -count=1` | 包与用例实现前不存在 | 通过 | 新旧格式读取、往返一致、版本冲突 | 2026-12-01 |
| AC-06 | TC-17 | `go test ./internal/knowledgemap -run TestGate -count=1` | 闸门实现前不存在 | 通过 | 非法路径/符号/范围输出被拒绝，合法输出 fresh + basis + hash | 2026-12-01 |
| AC-06 | TC-18 | `go test ./internal/knowledgemap -run TestGenerateNoSynonymDomain -count=1` | 同上 | 通过 | 目标文件重合 ≥50% 合并，不新增同义领域 | 2026-12-01 |
| AC-06 | TC-19 | `go test ./internal/knowledgemap -run TestGateEntryCap -count=1` | 同上 | 通过 | 12 条输出保留前 8 条并告警 | 2026-12-01 |
| AC-06 | TC-20 | `go test ./internal/knowledgemap -run TestNavigatorNotConfigured -count=1`；`go test ./internal/knowledgesync -run TestOpenWikiNavigatorMapsNavigationToMap -count=1` | 同上 | 通过 | `ErrNavigatorNotConfigured` 明确报错，地图不变；导航输出可转换为轻量地图 | 2026-12-01 |
| AC-07 | TC-17/18/19/20 | 同 AC-06 | 同 AC-06 | 通过 | 同上 | 2026-12-01 |
| AC-08 | TC-26 | `go test ./internal/migration -run TestPreflight -count=1` | 包与用例实现前不存在 | 通过 | 逐项检查；OpenWiki 缺失不阻塞；失败不写入 | 2026-12-01 |
| AC-08 | TC-27 | `go test ./internal/migration -run TestMigrateGoProject -count=1` | 同上 | 通过 | 配置/建图/注册/地图任务；重复迁移字节不变 | 2026-12-01 |
| AC-08 | TC-28 | 人工：sample 项目已通过页面“迁移”，项目根执行 `graphify affected LoadUid`、`codegraph callers LoadUid`，并调用 `retrieve` | `internal/migration/real_test.go` 尚未落地 | 通过（人工） | `migrate` 历史 2026-12-01T15:53:37 全 ok（settings/templates/codegraph/graph/marker/register）；`graphify affected LoadUid` 与 `codegraph callers LoadUid` 都返回 `BuildServerDialog`；`retrieve` 查询 `LoadUid` 返回原文命中 20 条、地图命中 1 条 | 2026-12-01 |
| AC-08 | TC-29 | `go test ./internal/migration -run TestMigrateRollback -count=1` | 同上 | 通过 | 模板/CodeGraph/建图失败与崩溃恢复均还原文件树 | 2026-12-01 |
| AC-08 | TC-30 | `go test ./internal/migration -run TestMigrateMapFailureKeepsResult -count=1` | 同上 | 通过 | 地图失败不回退迁移；检索降级说明正确 | 2026-12-01 |
| AC-09 | TC-23 | `go test ./internal/knowledgesync -run TestRegenerateReplacesOldDocs -count=1` | 换图流程实现前不存在 | 通过 | 成功后整体取代旧文档，Setting.yaml 不变 | 2026-12-01 |
| AC-09 | TC-24 | `go test ./internal/knowledgesync -run TestRegenerateFailureKeepsOldDocs -count=1`；`go test ./internal/knowledgesync -run TestRegenerateKeepsMapWhenOutputShrinks -count=1` | 同上 | 通过 | OpenWiki/闸门/取消/替换失败均保留旧文档；领域数骤减（3 个以上现有 → 不足一半）按失败处理并保留旧地图 | 2026-12-01 |
| AC-09 | TC-25 | `go test ./internal/knowledgesync -run TestRegenerateRefusals -count=1` | 同上 | 通过 | 脏旧文档/运行中拒绝；仅 nexus-map 脏文件允许；生成中改动放弃替换 | 2026-12-01 |
| AC-09 | TC-38 | `go test ./internal/knowledgemap -run TestGenerateReportsProgress -count=1`；`go test ./internal/knowledgesync -run TestRegenerateExposesProgress -count=1` | 进度上报实现前不存在 | 通过 | 扫描/生成/转换/写入阶段与 done/total 暴露到状态接口，完成后显示 done | 2026-12-01 |
| AC-10 | TC-31 | `go test ./internal/httpapi -run TestKnowledgeStatus -count=1` | 状态接口实现前不存在 | 通过 | 图谱/CodeGraph/原文索引/地图/历史与缺失原因；重启后历史可读 | 2026-12-01 |
| AC-10 | TC-32 | 人工页面联调（`npm run build` 后 8766 实例，sample 项目） | 无红证据（人工） | 通过 | 页面无同步配置/范围规则/OpenWiki/gbrain/定时/提案审核/目录浏览入口；未迁移项目有迁移按钮与前置检查，已迁移项目有“重新生成地图”并在确认框列出“共 9 个文件 / Nexus 管理 9”；确认后观察到 `plan`→`generate`（1/7…7/7）→`done`，任务结束时地图面板显示完成横幅；`convert`/`write` 阶段耗时很短，轮询未必采到，阶段与 done/total 的上报由 TC-38 用例覆盖，进度条按阶段权重单调到 100%；完成后地图面板显示“地图已生成并替换旧文档”带时间戳；试查 `LoadUid` 显示引擎 `source-index`、降级否、零命中否、原文/地图命中 20/1，命中内容分“地图命中/原文命中”两段；最近自动任务按图谱/地图维护/重新生成/迁移折叠，失败记录带原因；项目列表、详情与侧栏无知识摘要 | 2026-12-01 |
| AC-10 | TC-37 | 同 AC-05 | 同 AC-05 | 通过 | 自动任务历史 | 2026-12-01 |
| AC-11 | TC-03 | `go test ./internal/knowledgesync -run TestParseProfileLegacyKeys -count=1` | 原严格解码接收旧键即报错 | 通过 | 旧键读取成功并列为忽略项；非法已知键仍报错 | 2026-12-01 |
| AC-11 | TC-33 | `go test ./internal/httpapi -run TestRemovedLegacyRoutes -count=1` | 旧路由原先存在 | 通过 | 旧路由 404；retrieve/status/global-relations/rescan 保留 | 2026-12-01 |
| AC-11 | TC-34 | `go list -deps ./cmd/nexus-agents`；`go test ./internal/httpapi -run TestProjectsJSONNoKnowledgeSummary -count=1` | 旧包被 cmd 依赖；项目 JSON 含 knowledgeSummary | 通过 | 依赖列表无 knowledgegraph/gbrain/knowledgebase，wikicompiler 保留；JSON 无 knowledgeSummary | 2026-12-01 |
| IA-01 | TC-02 | 同 AC-05 | 同 AC-05 | 通过 | Stop 后无遗留任务 | 2026-12-01 |
| IA-02 | TC-07 | `NEXUS_TEST_REAL_TOOLS=1 go test ./internal/knowledgesync -run TestGraphifyRefreshOnCommit -count=1` | 未执行 | 未验证 | 需真实 graphify | 2026-12-01 |
| IA-03 | TC-34 | 同 AC-11 | 同 AC-11 | 通过 | 同上 | 2026-12-01 |
| IA-04 | TC-35 | `go test ./internal/catalog -run TestTemplateInitializationNoLegacyKB -count=1` | 模板仍含旧技能与框架文档 | 通过 | 新项目不含 kb 技能/framework；保留受保护 Setting.yaml 与 project/ | 2026-12-01 |

## 基线失败去向

- `TestRetrievalEvalRegression`（knowledgebase）：包已随 T-17 删除，用例删除。
- `TestInfrastructureEndpoint`（httpapi）：原断言 4 项含 gbrain、OpenWiki 0.2.0；T-17 移除 gbrain 后更新为 3 项与 0.3.3，现已通过。
- `TestDeterministicPolicyIncludesRootFilesAndDirectoryDescendants`（knowledgesync）：旧发现策略包已删除，用例删除。

## 未完成/未验证

- TC-07：需 `NEXUS_TEST_REAL_TOOLS=1` 与本机真实 tools（TC-28 已按人工方式在本机 sample 复核）。
- TC-10 的 OpenCode 会话在 graphify 有结果时仍额外调用了一次 `codegraph_callers`，未满足“只有 graphify”的严格判据；Claude Code 会话满足。Codex 会话因本机 `gpt-6.2-sol` 对该账号不可用未执行。模板规则已写明“非空不再重复查”，这属于提示遵循问题，不是工具链路故障。
- `internal/migration/real_test.go` 未落地：TC-28 目前只有人工证据，后补自动化时需要真实 graphify/CodeGraph 的临时 Unity 副本。
- 真实 OpenWiki CLI 生成不在自动化用例中执行（自动化用假 OpenWiki 验证转换与闸门）；本轮已在 sample 项目用真实 OpenWiki 跑通一次完整重新生成（7 领域 / 40 条目）。
- TC-26 中 `graphify-mcp` 缺依赖判据需在真实环境复核。