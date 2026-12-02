---
managedBy: nexus-map
id: template-management
description: AI 配置模板的初始化、迁移与同步。
navigation:
  - id: template-sync
    title: 模板同步
    status: fresh
    basis: fixture
    queries:
      - 模板同步规则
      - 项目规则改动要不要同步到模板
      - 项目文件怎么回写模板
      - 同步冲突怎么处理
    searchText:
      - 项目改动的 AI 配置回写到同名模板，冲突时先报告
    targets:
      - kind: document
        path: templates/AGENTS.md
        purpose: 模板同步约定
        hash: fixture
      - kind: source
        path: internal/migration/integration.go
        purpose: 集成安装与模板写入
        hash: fixture
  - id: template-init
    title: 模板初始化
    status: fresh
    basis: fixture
    queries:
      - 初始化会写哪些文件
      - 迁移快照与回滚
      - 初始化失败怎么恢复
    searchText:
      - 迁移前记录快照，安装失败时按快照还原
    targets:
      - kind: source
        path: internal/migration/migrate.go
        symbol: Migrator.Migrate
        purpose: 迁移入口
        hash: fixture
      - kind: source
        path: internal/migration/rollback.go
        purpose: 失败回滚
        hash: fixture
---