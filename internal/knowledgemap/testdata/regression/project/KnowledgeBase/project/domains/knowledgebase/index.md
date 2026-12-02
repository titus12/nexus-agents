---
managedBy: nexus-map
id: knowledgebase
description: 项目知识扫描、领域路由、地图维护、提案审核与上下文加载。
navigation:
  - id: repository-scanning
    title: 仓库扫描与索引
    status: fresh
    basis: fixture
    queries:
      - 源码索引是怎么建立的
      - 扫描范围包含哪些文件
      - 索引多久刷新一次
      - 索引没建好会怎么样
    searchText:
      - 扫描受版本控制的源码并写入 SQLite 全文索引；索引未就绪时检索会退化
    targets:
      - kind: source
        path: internal/sourceindex/index.go
        symbol: Index.Refresh
        purpose: 建立和刷新源码索引
        hash: fixture
      - kind: source
        path: internal/sourceindex/index.go
        symbol: Index.Search
        purpose: 全文检索入口
        hash: fixture
  - id: domain-routing
    title: 领域路由与检索
    status: fresh
    basis: fixture
    queries:
      - 问题怎么匹配到知识领域
      - 地图命中是怎么排名的
      - 检索没有结果怎么办
      - 搜不到文件是什么原因
      - 跨项目入口去哪里找
    searchText:
      - 按标题、问法和目标文件给地图条目打分，命中后按分数排序返回
    targets:
      - kind: source
        path: internal/knowledgemap/search.go
        symbol: Search
        purpose: 地图检索打分
        hash: fixture
      - kind: source
        path: internal/knowledgesync/find.go
        symbol: FindKnowledge
        purpose: 组合地图命中与原文命中
        hash: fixture
  - id: map-maintenance
    title: 知识地图维护
    status: fresh
    basis: fixture
    queries:
      - 提交后地图会不会更新
      - 知识条目什么时候过期
      - 条目过期怎么判断
      - 能不能只重写过期条目
    searchText:
      - 按目标文件哈希和提交差异判断条目是否过期，只重写过期的条目
    targets:
      - kind: source
        path: internal/knowledgemap/maintain.go
        symbol: MaintainMapJob
        purpose: 提交后的地图维护任务
        hash: fixture
      - kind: source
        path: internal/knowledgemap/validate.go
        symbol: Validator.Validate
        purpose: 判断条目是否过期
        hash: fixture
  - id: proposal-flow
    title: 知识提案与审核
    status: fresh
    basis: fixture
    queries:
      - 提案审核流程
      - 生成结果怎么入库
      - 提案被拒绝会怎么样
    searchText:
      - 生成结果先成为提案，人工审核通过后才写入项目知识库
    targets:
      - kind: source
        path: internal/knowledgesync/regenerate.go
        purpose: 全量重生成知识的入口
        hash: fixture
      - kind: source
        path: internal/knowledgesync/profile.go
        purpose: 更新模式与提案配置
        hash: fixture
  - id: context-pack
    title: 上下文包加载
    status: fresh
    basis: fixture
    queries:
      - 上下文怎么拼装
      - token 预算怎么裁剪
      - AI 怎么加载项目知识
    searchText:
      - 把命中的文档按 token 预算拼成 Markdown 上下文
    targets:
      - kind: source
        path: internal/retrieval/context_pack.go
        symbol: BuildContextPack
        purpose: 按预算拼装上下文
        hash: fixture
      - kind: source
        path: internal/httpapi/server.go
        purpose: 知识检索接口
        hash: fixture
---