---
managedBy: nexus-map
id: runtime-platform
description: Nexus 服务启动、内嵌控制台与项目控制面。
navigation:
  - id: service-startup
    title: Nexus 服务启动
    status: fresh
    basis: fixture
    queries:
      - 服务启动失败怎么排查
      - 端口被占用怎么办
      - 启动参数与数据目录配置
    searchText:
      - 解析端口和数据目录后启动 HTTP 服务与后台任务
    targets:
      - kind: source
        path: cmd/nexus-agents/main.go
        symbol: main
        purpose: 服务入口
        hash: fixture
      - kind: document
        path: AGENTS.md
        purpose: 本地验证与端口约定
        hash: fixture
  - id: embedded-console
    title: 内嵌控制台
    status: fresh
    basis: fixture
    queries:
      - 控制台入口在哪
      - 前端构建产物放在哪里
      - 页面怎么调用后端接口
    searchText:
      - 后端内嵌前端构建产物，页面通过 JSON 接口读写状态
    targets:
      - kind: source
        path: web/src/App.vue
        purpose: 控制台页面
        hash: fixture
      - kind: source
        path: internal/httpapi/server.go
        purpose: HTTP 接口与静态资源
        hash: fixture
  - id: project-control
    title: 项目控制面
    status: fresh
    basis: fixture
    queries:
      - 项目注册与本地路径
      - 作业轮询间隔
      - 手动触发项目维护
    searchText:
      - 记录项目清单与本地路径，按固定间隔轮询提交并触发作业
    targets:
      - kind: source
        path: internal/projectjobs/watcher.go
        symbol: NewWatcher
        purpose: 提交轮询与作业调度
        hash: fixture
      - kind: source
        path: cmd/nexus-agents/knowledge_jobs.go
        purpose: 知识维护作业装配
        hash: fixture
---