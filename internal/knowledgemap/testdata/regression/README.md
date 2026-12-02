# 知识地图回归问题集

`questions.json` 固定了 20 个中文用户问法和它们应命中的领域，覆盖仓库当前的 6 个领域（`knowledgebase`、`model-routing`、`review-orchestration`、`runtime-platform`、`template-management`、`workflow-evaluation`）。目的是给「地图检索质量」一个可重复的基线：改检索打分、改中文分词、重新生成地图之后，跑同一组问题就能看出有没有回退。

## 断言口径

- 只看**领域**，不看条目 ID、文件路径。生成器改写标题、拆分条目属于正常变化，不该判红。
- 默认要求第一个命中就落在期望领域；`maxRank` 可以把确实有多个合理领域的问题放宽到前三（目前只有「为什么搜不到某个文件」「审查流程卡住了怎么恢复」两条）。
- 每个问题都应是本仓库真实能力的自然问法，不要为了迁就现有地图措辞而改写问题。
- 期望领域写的就是领域 slug。第 1 项修复（规划阶段复用既有 slug、解析后按源路径重合度纠正）保证重新生成不会换 slug，所以这份基线在多次生成之间仍然有效。

## 两种运行方式

1. 固定夹具（默认，随 `go test` 跑）：

   ```text
   go test ./internal/knowledgemap -run TestMapRegressionQuestions -v
   ```

   夹具在 `project/KnowledgeBase/project/domains/`，是一份手写的 nexus-map 格式地图（`managedBy: nexus-map` 且带 `navigation`），代表「生成质量的下限」：只要地图写到这个水平，这 20 个问题就应该命中。夹具里的 `targets` 全部指向本仓库真实存在的文件和符号，不是虚构路径；领域 slug 也沿用当前 `KnowledgeBase/project/domains/` 下已有的六个目录。

   夹具的 `queries` 是生成器会写出的用户问法，但**不等于**测试问题本身——测试检查的是同义问法能否被检索到，而不是字符串完全匹配。

   注意：仓库当前提交的 `KnowledgeBase/project/domains/*/index.md` 仍是 `managedBy: openwiki` 的旧格式（没有 `navigation`），`knowledgemap.Load` 不会读取它们，所以不能用仓库根目录当 `root` 跑这份问题集。夹具描述的是「转换/重新生成成 nexus-map 之后应该达到的水平」。

2. 生成后的真实地图（发布检查）：

   PowerShell：

   ```text
   $env:NEXUS_MAP_REGRESSION_ROOT="D:\workspace\src\<project>"
   go test ./internal/knowledgemap -run TestMapRegressionQuestionsOnGeneratedMap -v
   ```

   bash：

   ```text
   NEXUS_MAP_REGRESSION_ROOT=/path/to/<project> go test ./internal/knowledgemap -run TestMapRegressionQuestionsOnGeneratedMap -v
   ```

   地图必须是 nexus-map 格式。没有地图、仍是 openwiki 格式或缺少某个领域时测试会直接失败并指出缺哪个领域，而不是静默跳过。

## 当前基线

- 夹具模式：20 个问题全部排在期望领域的第 1 名（其中两条允许前三，实际也是第 1）。
- 仓库根目录（提交中的地图）：失败并提示 `has no Domains; it must be nexus-map format ...`。这是当前真实状态——提交的 OpenWiki 页面不是 Nexus 地图格式，运行时地图检索会退化成原文检索。重新生成地图后应改用第 2 种方式复测。

## 新增问题

1. 先写出用户会说的话，再判断它属于哪个领域；
2. 本地跑一次，确认在当前夹具上命中（命不中说明夹具地图的问法覆盖不足，应补 `queries`，而不是改问题）；
3. 如果一条问题在多个领域之间确实都合理，再设 `maxRank: 3` 并写 `note` 说明原因；
4. 新增能力时同步补夹具里的目标文件和符号，避免地图变成虚构示例。

## 反向验证

改错一个 `domain`（比如把「仓库扫描是怎么做的」标成 `runtime-platform`）会直接失败。用只含部分领域的临时目录跑真实地图模式，也会得到明确报错：

```text
"模型请求走哪个供应商" expects Domain "model-routing", which the map at ... does not contain
```