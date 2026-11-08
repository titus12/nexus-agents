# Nexus 知识检索规范

访问项目 `KnowledgeBase` 或开始依赖项目业务知识的实现、调试、审查、设计前，必须先使用 Nexus 知识检索；不得先在本地浏览 `KnowledgeBase`。

## 必须调用

在仓库根目录运行检索客户端，将任务标题或检索问题作为 `--query`：

```text
node .agents/skills/nexus-knowledge-retrieval/find-knowledge.mjs --query "<任务或问题>"
```

- 客户端按本地仓库路径解析 Nexus Project，并由 Nexus 推断所属 Project Group；不得传入或询问 `projectId`、`groupId`、`scope`。
- 客户端使用 `context` 模式和 `6000` 个最大 Token，输出 `loadedKnowledgeMarkdown`。
- 当前仓库未导入 Nexus 时，停止并请用户先导入，不得改为本地浏览 `KnowledgeBase`。

## 前置门禁

- 不得因智能体已了解项目而跳过检索。
- 不得在检索前手动浏览 `KnowledgeBase` 并猜测相关文件。
- 不得以 grep、CodeGraph 或源码搜索替代检索；检索完成后，才可将它们用于核实代码事实。
- 实施类任务在检索成功或已报告回退前，不得规划或实现。

## 检索结果

- 将返回的 `loadedKnowledgeMarkdown` 作为权威知识上下文，并在最终回复中说明依据了哪些已加载知识。
- 返回 `degraded=true` 时，向用户报告降级原因。

## 回退

检索不可用时，向用户报告具体错误，再以本地知识库路由作为回退，并说明该回退已发生。
