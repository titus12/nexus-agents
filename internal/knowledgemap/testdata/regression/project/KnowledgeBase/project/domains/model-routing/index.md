---
managedBy: nexus-map
id: model-routing
description: 模型请求路由、协议转换与调用遥测。
navigation:
  - id: provider-selection
    title: 模型提供商选择
    status: fresh
    basis: fixture
    queries:
      - 供应商怎么选
      - 路由配置在哪里
      - 模型对应哪个上游
    searchText:
      - 按模型名和路由配置选择上游提供商与密钥
    targets:
      - kind: source
        path: internal/codexrouter/router.go
        purpose: 路由与提供商配置
        hash: fixture
  - id: protocol-conversion
    title: 协议转换
    status: fresh
    basis: fixture
    queries:
      - 请求格式怎么互转
      - 工具调用怎么换一家格式
      - 流式响应怎么转发
    searchText:
      - 在 Responses、Chat 和 Anthropic 之间转换请求与响应
    targets:
      - kind: source
        path: internal/codexrouter/anthropic.go
        symbol: proxyAnthropicMessages
        purpose: Anthropic 协议入口
        hash: fixture
      - kind: source
        path: internal/codexrouter/convert.go
        symbol: responsesToChatRequest
        purpose: 请求体转换
        hash: fixture
  - id: session-telemetry
    title: 会话遥测
    status: fresh
    basis: fixture
    queries:
      - 调用耗时记录在哪
      - 会话用了多少 token
      - 请求日志怎么查
    searchText:
      - 记录每次上游调用的耗时、状态码和 token 用量
    targets:
      - kind: source
        path: internal/codexrouter/anthropic.go
        purpose: 记录上游调用遥测
        hash: fixture
---