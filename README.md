# Nexus Agents

Nexus Agents 是一个 AI 开发配置管理台。设计原型在 `design/` 目录，生产实现基于 Go 后端 + Vue 3 + Vite + TypeScript 前端。

## 技术栈
- **Go 后端**：API 服务、项目配置管理、同步引擎、模型代理
- **Vue 3 + Vite + TypeScript 前端**：管理控制台，遵循 `design/demo.html` 设计稿

## 当前功能范围
- `templates/` 目录下基于文件的 Rules、Skills 与 KnowledgeBase 框架模板（不内置角色 agent）
- `skills/` 目录下的全局 Skills，可安装到 `~/.claude/skills` 与 `~/.codex/skills`
- 内存模型 API 目录，在 loader/sync 引擎建设期间对外暴露当前模板库
- 项目配置集：含来源追溯、本地版本、基础哈希、手动同步、解绑操作
- Codex/Claude 模型路由表与路由解析
- 项目 KnowledgeBase 检索、维护与同步
- **Codex 路由器（混合模式）**：Codex Desktop 本地代理——GPT 订阅模型走 ChatGPT Codex 后端，DeepSeek 模型走 API 并做 Chat Completions 协议转换

## 模板目录结构
`templates/` 是项目根目录叠加层：模板内的相对路径会原样复制到目标项目。

```text
templates/
  AGENTS.md                 # 项目 AI 入口
  opencode.json             # Opencode 规则挂载与 CodeGraph MCP
  .claude/
    rules/                  # 共享规则与按语言区分的规则
    skills/                 # review-feedback
  .agents/skills/           # kb-maintenance、kb-system-curator、nexus-knowledge-retrieval
  KnowledgeBase/framework/  # 可移植的知识库框架
```

语言相关规则使用 `go-`、`dotnet-`、`unity-` 文件名前缀，例如 `templates/.claude/rules/go-coding.md`，初始化时按项目类型选取。模板库不提供角色 agent，`.claude/agents/`、`.codex/agents/` 保持为空，需要时由项目自己定义。

## Global Skills

`skills/` 是全局 Skill 的源目录，与 `templates/`（项目模板）分开管理。控制台 **System → Global Skills** 会列出每个 Skill 在 `~/.claude/skills/<id>/` 和 `~/.codex/skills/<id>/` 的安装状态，并可安装、覆盖或卸载。安装记录保存在 `~/.nexus/user-skills.json`。

```text
skills/
  requirements-doc/          # 需求文档
  implementation-doc/        # 实施文档
  implementation-review/     # 实施审查
  multica-project-bind/      # MultiCA 话题主项目绑定
```

Global Skills 会扫描 `skills/` 下所有包含 `SKILL.md` 的目录，`multica-project-bind` 与另外三个 Skill 一样由 Nexus 记录安装状态并安装到 `~/.claude/skills` 与 `~/.codex/skills`。全局 Skill 不会随项目模板同步到目标项目。

## 构建前端资源
Go 服务嵌入了 `web/dist`，前端代码修改后需重新构建：

```powershell
cd web
npm install
npm run build
cd ..
```

## 启动服务

推荐使用本地启动脚本，它会自动设置 API Key 并清理端口：

```powershell
.\restart_local.ps1
```

`restart_local.ps1` 已加入 `.gitignore`，因为其中包含 `DEEPSEEK_API_KEY`。参照以下模板填写你的 key：

```powershell
# restart_local.ps1（不会提交到 git）
$env:DEEPSEEK_API_KEY = "你的-key"
# ... 脚本其余部分
```

也可以手动启动：

```powershell
$env:DEEPSEEK_API_KEY = "你的-key"
$env:NEXUS_ADDR = ":8766"
go run .\cmd\nexus-agents
```

Go 服务同时提供 Vue 控制台、API 和 Codex 代理：

```text
GET  http://127.0.0.1:8766/                              → Vue 控制台
GET  http://127.0.0.1:8766/api/health                    → 健康检查
GET  http://127.0.0.1:8766/proxy/codex/model-catalog.json → Codex 模型选择器
POST http://127.0.0.1:8766/proxy/codex/v1/responses       → Codex 请求入口
```

服务启动时还会自动将模型目录写入 `~/.codex/nexus-model-catalog.json`，供 Codex Desktop 读取本地文件路径。

---

## Codex 路由器：混合模式实现

`internal/codexrouter` 让 Codex Desktop 通过同一个本地 provider 同时使用 GPT 订阅模型和 DeepSeek API 模型。设计参考了 [codex-bridge](https://github.com/wangzhezbz/codex-bridge) 并移植到 Go。

### 整体流程

```
Codex Desktop
    │
    └─ POST /proxy/codex/v1/responses  （所有模型请求都到这里）
           │
           ▼
    codexrouter.Service  根据 model 字段分流
           │
           ├─ model = gpt-6-luna / gpt-5.4 / gpt-5.4-mini
           │      └─ proxyResponses()   ← 直接透传
           │           ├─ 替换 model 字段
           │           ├─ 透传 Codex 专属 Headers（Session-Id、X-Codex-* 等）
           │           ├─ 原样转发客户端的 OpenAI bearer token
           │           └─ 流式响应体直接回传给 Codex
           │
           └─ model = deepseek-v4-pro / deepseek-v4-flash / glm-5.2 / glm-5.1 / claude-sonnet-5
                  └─ proxyChatCompletions()   ← 协议转换
                       ├─ responsesToChatRequest()   请求方向转换
                       │    ├─ instructions → system message
                       │    ├─ input 条目 + previous_response_id 历史 → messages[]
                       │    └─ Responses tools → Chat Completions functions
                       ├─ POST /chat/completions → （使用 DEEPSEEK_API_KEY）
                       └─ chatResponseToResponse() + responseToSSE()   响应方向转换
                            ├─ chat message → Responses output item
                            ├─ tool_calls → function_call / custom_tool_call 条目
                            └─ 完整 SSE 事件序列（见下文）
```

### 模型路由表

| Slug | 显示名称 | 后端地址 | 认证方式 | 图片支持 |
|------|---------|---------|---------|---------|
| `gpt-6-luna` | GPT-6 Luna | `chatgpt.com/backend-api/codex` | 订阅 token 透传 | ✅ |
| `gpt-5.4` | GPT-5.4 | `chatgpt.com/backend-api/codex` | 订阅 token 透传 | ✅ |
| `gpt-5.4-mini` | GPT-5.4 Mini | `chatgpt.com/backend-api/codex` | 订阅 token 透传 | ✅ |
| `deepseek-v4-pro` | DeepSeek V4 Pro | `proxy/deepseek/v1` | `DEEPSEEK_API_KEY` | — |
| `deepseek-v4-flash` | DeepSeek V4 Flash | `proxy/deepseek/v1` | `DEEPSEEK_API_KEY` | — |
| `glm-5.2` | GLM-5.2 | `proxy/glm/v1` | `DEEPSEEK_API_KEY` | — |
| `glm-5.1` | GLM-5.1 | `proxy/glm/v1` | `DEEPSEEK_API_KEY` | — |
| `claude-sonnet-5` | Claude Sonnet 5 | `proxy/claude/v1` | `DEEPSEEK_API_KEY` | — |

> GPT 路由（`api = "responses"`）走 ChatGPT 官方 Codex 后端，支持图片输入。DeepSeek / GLM / Claude 路由（`api = "chat_completions"`）走  代理，`DEEPSEEK_API_KEY` 是  统一 key，目前仅支持文本。

### 关键实现文件

```text
internal/codexrouter/
  router.go    # Service 主体、路由分发、proxyResponses、proxyChatCompletions、
               # 模型目录生成（ModelCatalog / serveModelCatalog + ETag 缓存）
  convert.go   # responsesToChatRequest（请求转换）、chatResponseToResponse（响应转换）、
               # responseToSSE（完整 SSE 事件序列）、responseHistory（多轮对话历史）
  tools.go     # Responses ↔ Chat Completions 工具定义和调用转换
               # 支持 function_call、custom_tool_call、apply_patch、tool_search
```

### Codex Desktop 配置（`~/.codex/config.toml`）

```toml
# IMPORTANT: Do not modify nexus-codex config. Managed by restart_local.ps1.
model_provider = "nexus-codex"
model = "gpt-6-luna"
model_catalog_json = "C:/Users/Administrator/.codex/nexus-model-catalog.json"

[model_providers.nexus-codex]
name = "Nexus Codex"
base_url = "http://127.0.0.1:8766/proxy/codex/v1"
wire_api = "responses"
requires_openai_auth = true

[windows]
sandbox = "unelevated"
```

**各配置项说明：**

- `requires_openai_auth = true`：让 Codex 把 ChatGPT 订阅 bearer token 带在请求头里。GPT 路由会原样转发这个 token 到 `chatgpt.com`；DeepSeek / GLM / Claude 路由忽略它，改用服务端的 `DEEPSEEK_API_KEY`（ 统一 key）。

- `model_catalog_json`：必须填**本地文件路径**，不能填 HTTP URL（Codex Desktop 不读远程 URL）。服务每次启动时自动写入该文件并设为**只读**，防止 Codex 在工作时覆盖。若需更新，重启服务即可。

- `sandbox = "unelevated"`：Windows 下以 Administrator 账户运行时，`elevated` 模式因无法创建独立沙盒用户而失败，改为 `unelevated` 可绕过该限制。

- 关键配置行（`model_provider`、`model_catalog_json`、`[model_providers.nexus-codex]`）由 `restart_local.ps1` 在每次启动时自动校验和修复，防止 Codex 在工作时意外覆盖。

### SSE 完整事件序列（关键）

Codex Desktop 期望收到完整的 Responses API SSE 事件流。**只发 `response.completed` 会导致 UI 一直转圈无响应**，这是 DeepSeek 路由"发消息没通"的根本原因。

`convert.go` 中的 `responseToSSE` 函数保证发出完整的 10 个事件：

```
event: response.created          ← 告知 Codex 响应已创建
event: response.in_progress      ← 标记进行中状态
event: response.output_item.added    ← 新增输出条目
event: response.content_part.added  ← 新增内容部分
event: response.output_text.delta   ← 实际文本内容
event: response.output_text.done    ← 文本输出完成
event: response.content_part.done   ← 内容部分完成
event: response.output_item.done    ← 输出条目完成
event: response.completed           ← 响应全部完成
data: [DONE]                         ← SSE 流结束标志
```

---

## 前端开发模式
迭代 Vue 代码时可以单独运行 Vite：

```powershell
cd web
npm run dev
```

Vite 开发服务器会将 `/api` 代理到 `http://127.0.0.1:8766`。

正常本地测试时，`npm run build` 后只启动 Go 服务即可。

## 验证
```powershell
.\scripts\verify_all.ps1
```

检查设计文档、应用脚手架、Go 测试，以及 `web/node_modules` 存在时的前端构建。

## 常用接口
```text
GET  /api/health
GET  /api/bootstrap
POST /api/projects/import
POST /api/templates/initialize/preview
POST /api/templates/initialize/apply
GET  /api/model-routes/resolve?client=codex&model=deepseek-v4-pro
GET  /proxy/codex/health
GET  /proxy/codex/model-catalog.json
GET  /proxy/codex/v1/models
```
## Knowledge Sync（OpenWiki）

新版检索通过 `/api/projects/{id}/knowledge/directory?q=...` 返回排序后的源码、文档和测试入口。项目页面的 Routing 和项目模板中的 `nexus-knowledge-retrieval` skill 使用这个接口。旧项目可以用「检查并补全」生成新版目录 Proposal，应用后生效。目录检索只读结构化 `navigation` 条目，并可直接按标题查找 `Docs/requirement` 和 `Docs/implementation` 下的文档。

跨项目关系由已验证的任务发现逐步维护，保存在一个参与项目的 `KnowledgeBase/global/relations.json`。检索从任一端都能找到相关条目。服务按关系去重并限制每个发起方功能最多 3 条、工作区最多 100 条。维护命令和字段见 [检索 skill](templates/.agents/skills/nexus-knowledge-retrieval/SKILL.md)。

项目知识同步使用以下职责边界：

- `CodeGraph`：当前代码事实、调用关系和影响分析接口；
- `OpenWiki 0.3.3`：在 Nexus 创建的隔离 Git 快照中生成 Markdown；
- `Nexus`：扫描策略、规范化、校验、Proposal 审核、应用和检索；
- `KnowledgeBase/Setting.yaml`：项目团队提交到 Git 的扫描与维护策略；
- `KnowledgeBase/project/**`：审核通过后提交到项目 Git 的稳定知识。

安装固定版本的 OpenWiki：

```powershell
npm install --global openwiki@0.3.3
openwiki --help
```

可选的 AI 扫描策略服务使用 OpenAI-compatible Chat Completions JSON 接口：

```powershell
$env:NEXUS_KNOWLEDGE_DISCOVERY_URL="https://example.internal/v1/chat/completions"
$env:NEXUS_KNOWLEDGE_DISCOVERY_MODEL="your-model"
$env:NEXUS_KNOWLEDGE_DISCOVERY_API_KEY="..."
```

未配置时，Nexus 使用确定性的 Git 清单策略，不阻塞初始化。

可选的飞书转 Markdown 服务通过运行时环境配置，不会写入项目配置：

```powershell
$env:NEXUS_EXTERNAL_MARKDOWN_URL="https://example.internal/convert-to-markdown"
$env:NEXUS_EXTERNAL_MARKDOWN_TOKEN="..."
```

转换服务接收 `{"url":"https://..."}`，返回包含 `title`、`markdown`、可选
`revision`/`updatedAt` 的 JSON。飞书快照只用于本次初始化或补全，代码和
CodeGraph 事实始终优先。

## Multica 状态

中书省/门下省的自动 agent 派发、提示词包同步和需求工作流入口已退役。已有任务保留只读检查能力；当前状态见 [Multica 归档说明](docs/multi/README.md)。KnowledgeBase 检索、维护和同步能力继续保留。
