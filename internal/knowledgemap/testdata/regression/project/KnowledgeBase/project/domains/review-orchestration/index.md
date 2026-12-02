---
managedBy: nexus-map
id: review-orchestration
description: 方案审查、代码审查与审查状态机。
navigation:
  - id: zhongshu
    title: 中书省方案审查
    status: fresh
    basis: fixture
    queries:
      - 方案审查流程
      - 方案冻结与收敛
      - 驳回后怎么修订
    searchText:
      - 冻结方案后按问题集合判断是否收敛，驳回进入修订
    targets:
      - kind: source
        path: internal/multireview/plan.go
        symbol: FreezePlan
        purpose: 冻结待审方案
        hash: fixture
      - kind: document
        path: docs/superpowers/specs/2026-10-06-orchestrator-stabilization-design.md
        purpose: 审查流程设计说明
        hash: fixture
  - id: menxia
    title: 门下省代码审查
    status: fresh
    basis: fixture
    queries:
      - 代码审查怎么分组
      - 审查并发数
      - 阻断问题怎么汇总
    searchText:
      - 按条目分组审查代码，汇总阻断和建议
    targets:
      - kind: source
        path: internal/multireview/validation.go
        purpose: 审查结果校验
        hash: fixture
      - kind: source
        path: internal/multireview/model.go
        purpose: 审查状态与角色定义
        hash: fixture
  - id: review-fsm
    title: 审查状态机
    status: fresh
    basis: fixture
    queries:
      - 状态机怎么流转
      - 人工闸门什么时候触发
      - 流程中断怎么恢复
    searchText:
      - 校验状态迁移是否合法，并持久化每次流转记录
    targets:
      - kind: source
        path: internal/multireview/state_machine.go
        symbol: Transition
        purpose: 状态流转入口
        hash: fixture
      - kind: source
        path: internal/multireview/store.go
        purpose: 流转记录持久化
        hash: fixture
---