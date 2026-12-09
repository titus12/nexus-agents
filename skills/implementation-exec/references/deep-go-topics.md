# Go 深水区专题参考（按需读取）

平时不加载；仅当 `profile-go.md` 的深水区路由表命中对应场景时，按章节读取所需小节。

## 目录

- [§1 并发与取消模式](#1-并发与取消模式)
- [§2 安全防御清单](#2-安全防御清单)
- [§3 性能排查与基准](#3-性能排查与基准)
- [§4 安全重构与 gopls 闭环](#4-安全重构与-gopls-闭环)
- [§5 现代 Go 演进速查（Go 1.21–1.27）](#5-现代-go-演进速查go-121127)

---

## §1 并发与取消模式

### 选型速查

| 场景 | 首选工具 | 关键注意点 |
| --- | --- | --- |
| 传递数据所有权 / 解耦生产消费 | Channel（默认无缓冲） | 发送方负责关闭；参数标注方向 `chan<-` / `<-chan`；传值副本优于共享指针 |
| 保护短临界区共享结构体字段 | `sync.Mutex` / `sync.RWMutex` | 锁内禁 I/O 与外部回调；禁止 RLock 升级 Lock |
| 简单计数 / 状态标志 | `atomic.Int64` / `atomic.Bool` | 避免裸 CAS 复杂度，用 Go 1.19+ 类型化原子值 |
| 读极多、写极少的并发 Map | `sync.Map` | 写多场景改用 `RWMutex` + 普通 `map` |
| 并发去重（防缓存击穿） | `x/sync/singleflight` | 注意下游超时需设独立取消策略，避免一个慢请求拖死全部等待者 |
| 并发执行 + 收集首错 + 限流 | `errgroup.WithContext` + `SetLimit(n)` | 替代手写 worker pool；失败立即触发兄弟 goroutine 取消 |
| 单次懒初始化（可返回值/错） | `sync.OnceFunc` / `OnceValue` / `OnceValues` | Go 1.21+ 标准库，零样板代码 |

### 防泄漏硬检查
1. 启动每个 goroutine 前回答四问：**如何通知退出？如何等待退出？谁拥有并关闭 channel？能否直接同步执行？**
2. `select` 中每次阻塞发送/接收都要包含 `<-ctx.Done()`（除非确定无界退出不可达）。
3. 长循环超时复用 `timer := time.NewTimer(d)` + `Stop()`/`Reset()`，避免 `time.After` 在高频迭代中制造海量短期 timer。
4. 并发包测试加 `goleak.VerifyTestMain(m)` 或 `defer goleak.VerifyNone(t)`；Go 1.27+ 线上可用 `/debug/pprof/goroutineleak` 排查泄漏。

---

## §2 安全防御清单

1. **鉴权与越权**：新增 HTTP/RPC 入口必须挂入既有鉴权中间件；资源归属（租户/用户/玩家 ID）从服务端会话态提取，不信任客户端传参。
2. **注入与路径穿越**：
   - SQL 一律参数化占位符，禁止 `fmt.Sprintf` 拼 SQL；
   - 命令执行用 `exec.Command(bin, arg1, arg2)` 分参传递，禁止把用户输入拼进 `sh -c`；
   - 文件路径校验：`filepath.Clean` 后仍需校验位于基准目录内；Go 1.24+ 优先使用 `os.Root` 限制目录根，彻底防御路径穿越与符号链接逃逸。
3. **密码学与随机数**：令牌/密钥/nonce 必须用 `crypto/rand`，严禁 `math/rand`；校验密钥/签名用 `crypto/subtle.ConstantTimeCompare` 防时序侧信道；禁止 `tls.Config{InsecureSkipVerify: true}`。
4. **防 DoS 与内存放大**：外部请求体必须用 `io.LimitReader` / `http.MaxBytesReader` 设上限；外部决定的 slice/map 容量先设业务上限再 `make`，避免单请求 OOM。
5. **凭据与供应链**：密钥/Token/PII 不进日志、错误信息与响应体；依赖变更后运行 `govulncheck ./...` 核查可达漏洞。

---

## §3 性能排查与基准

**铁律：先度量，再假设，一次只改一处，再复测对比。**

### 诊断闭环命令
```bash
# 1. 编写子基准（Go 1.24+ 优先 b.Loop()），采集多轮基线
go test -bench=BenchmarkTarget -benchmem -count=10 ./pkg/... > old.txt
# 修改后采集新数据，用 benchstat 判断统计显著性
go test -bench=BenchmarkTarget -benchmem -count=10 ./pkg/... > new.txt
benchstat old.txt new.txt

# 2. 查看变量逃逸到堆的原因
go build -gcflags="-m" ./pkg/...

# 3. CPU 与内存分配剖析
go test -bench=BenchmarkTarget -cpuprofile=cpu.prof -memprofile=mem.prof ./pkg/...
go tool pprof -top -alloc_objects mem.prof
go tool pprof -top -alloc_space mem.prof
```

### 高回报优化顺序
1. 消除热路径无谓分配：预分配已知容量的 slice/map、`strings.Builder` 替代循环 `+`、`strconv` 替代热路径 `fmt.Sprintf`、`sync.Pool` 复用大临时缓冲（`Put` 前必 `Reset` 且清空敏感引用）。
2. 消除重复 I/O 与序列化：批量读写、合并循环内远程调用、只序列化一次并复用。
3. 慎做微优化：若 `benchstat` 显示无统计显著提升（`~`），保留可读性更好的版本。

---

## §4 安全重构与 `gopls` 闭环

**核心原则：结构改动（重命名/搬包/抽函数）与行为改动必须分步验证，绝不在同一轮把重构和业务逻辑改动搅浑。**

1. **先建安全网**：改动触及低覆盖区域前，先补行为特征测试（Characterization Test）锁定既有行为；按影响面覆盖率决定步长。
2. **优先行为等价工具，少做纯文本手改**：
   - `gopls`（MCP/LSP）做 `Rename`（自动拒绝会破坏接口满足或产生遮蔽的改名）、查引用与调用链、改完即看 `go_diagnostics`；
   - 批量机械改写按复杂度升级：`gofmt -r` → `eg` → `gopatch`。
3. **跨包迁移渐进修复**：搬移公开类型时先在原包留类型别名 `type A = newpkg.A`，分步迁移调用方后再清理。
4. **解循环依赖**：优先在**消费方定义最小接口**（利用 Go 隐式接口满足），比拆共享叶包更轻量。
5. **重命名后必做反射/标签复查**：`gopls` 看不见 `json`/`db` struct tag、模板字段名和字符串配置键，重命名结构体字段后必须 grep 复核。

---

## §5 现代 Go 演进速查（Go 1.21–1.27）

采用任何新特性前**先核对目标仓库 `go.mod` 的 `go` 指令版本**，不引入高于模块声明版本的 API（Go 1.27+ `go test` 默认跑 `stdversion` vet 检查，超版本直接报错）：

| 最低版本 | 推荐替代旧写法 | 收益 |
| --- | --- | --- |
| Go 1.21 | `slices` / `maps` / `cmp`、`min`/`max`、`log/slog`、`sync.OnceValue` | 少样板、强类型、结构化日志 |
| Go 1.22 | `for i := range n`、`cmp.Or`、`math/rand/v2`、循环变量按迭代独立语义 | 消除经典闭包变量捕获 Bug |
| Go 1.23 | `iter.Seq`（仅在能明显简化流式遍历时采用） | 避免中间大 slice 物化 |
| Go 1.24 | `os.Root`（安全根目录）、`t.Context()`、`b.Loop()`、`runtime.AddCleanup`、`go.mod` `tool` 指令 | 防路径穿越、更准的测试上下文与基准循环 |
| Go 1.25 | `testing/synctest.Test`、`wg.Go(fn)`、`reflect.TypeAssert[T]` | 消灭并发时间测试抖动、少 `Add/Done` 失配 |
| Go 1.26 | `errors.AsType[T](err)`、`t.ArtifactDir()`、`go fix` 分析器框架 | 类型安全解包错误链、规范测试产物目录 |
| Go 1.27 | `/debug/pprof/goroutineleak`、`synctest.Sleep`、`httptest.NewTestServer`、`strings.CutLast` | 原生泄漏画像与虚拟网络并发测试 |
