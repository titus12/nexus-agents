---
managedBy: nexus-map
id: workflow-evaluation
description: 工作流运行、任务结果提交与评估。
navigation:
  - id: workflow-run
    title: 工作流运行
    status: fresh
    basis: fixture
    queries:
      - 运行失败怎么恢复
      - 运行状态在哪里查
      - 任务结果怎么提交
    searchText:
      - 记录每次运行的开始与结束，失败后可重新提交
    targets:
      - kind: source
        path: internal/workflowrunner/runner.go
        symbol: Runner.StartRun
        purpose: 运行入口
        hash: fixture
      - kind: source
        path: internal/taskrunsubmit/submit.go
        symbol: Submitter.SubmitWorkflowResult
        purpose: 任务结果提交
        hash: fixture
  - id: evaluation
    title: 评估与学习用例
    status: fresh
    basis: fixture
    queries:
      - 评估分数怎么计算
      - 评估结果为什么会变化
      - 评估输入来自哪里
      - 学习用例怎么沉淀
    searchText:
      - 根据任务运行结果计算评估，并把高价值结果沉淀为学习用例
    targets:
      - kind: source
        path: internal/catalog/evaluation.go
        symbol: EvaluationStore.EvaluatePending
        purpose: 计算待评估的运行
        hash: fixture
      - kind: source
        path: internal/catalog/evaluation.go
        symbol: EvaluationStore.LearningCases
        purpose: 查询沉淀的学习用例
        hash: fixture
---