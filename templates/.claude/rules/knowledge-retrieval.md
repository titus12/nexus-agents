# Nexus 知识目录

在项目仓库根目录用当前问题查询知识目录，再开始依赖项目知识的代码探索、实现、调试或审查。

```text
node .agents/skills/nexus-knowledge-retrieval/find-knowledge.mjs --query "<任务或问题>"
```

Nexus 解析当前项目和相关项目，返回按问题排序的源码、文档和测试入口。先读最相关的入口，根据找到的证据决定再查哪些文件。没有命中时，用源码搜索继续；服务不可用时说明原因。以实际读到的源码、契约和原始文档为依据。

任务收尾时，如果确认了一个下次仍有用的跨项目入口，按 [检索 skill](../../.agents/skills/nexus-knowledge-retrieval/SKILL.md) 检查已有记录和写入授权，再维护这一条关系。
