# Nexus 知识目录

代码定位（符号、调用方、影响面）按 `AGENTS.md` 的 graphify 段落执行，不需要先查知识目录。需要跨项目入口（相关项目、契约、测试入口）时，再在项目根目录运行一次：

```text
node .agents/skills/nexus-knowledge-retrieval/find-knowledge.mjs --query "<任务或问题>"
```

Nexus 返回按问题排序的源码、文档和测试入口，以及相关项目的根目录。地图命中只作为跨项目参考，不替代结构查询和源码阅读；服务不可用时说明原因。以实际读到的源码、契约和原始文档为依据。

任务收尾时，如果确认了一个下次仍有用的跨项目入口，按 [检索 skill](../../.agents/skills/nexus-knowledge-retrieval/SKILL.md) 检查已有记录和写入授权，再维护这一条关系。
