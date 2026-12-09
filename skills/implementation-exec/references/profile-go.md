# Go 编码执行 Profile

仅在 §1.2 识别为 Go 时加载。**先显式读取当前仓库的 `.claude/rules/`**（如 `coding.md`、`test-driven-change.md`、`go-coding.md`、`go-02-safety.md`），以项目规则为最高权威；本文件补充编码当下的高危暗坑防线、工具闭环与深水区路由。

## 1. 编码前核对

- 读取 `go.mod` / `go.work` 确认目标 Go 版本（`go` 指令）及项目约定的 build tags（如 `Makefile` / CI / `README.md`）。
- 确认是否已有 `.golangci.yml`、生成工具（`protoc`、`wire`、`optiongen` 等）及测试基础设施（`miniredis`、`testcontainers`、既有 fake/stub）。
- 若环境已接 `gopls` MCP/LSP，修改前先用语义引用查询判断影响面；未接时结合 `graphify` 或精确检索，避免遗漏跨包调用点。

## 1.5 新功能接口与数据结构设计选型（§2.1 核对表）

- **接口设计（Go 惯用法）**：
  - **消费方定义小接口**（通常 1–3 个方法），遵循“参数尽量接收接口，返回具体结构体”，不在实现方提前堆砌大接口；
  - 必选依赖显式作为构造函数参数，3 个以上可选配置用 `Config` struct 或 Functional Options（`WithXxx`），并尽量让核心结构体**零值可用**；
  - 区分只读查询与带副作用的写入/分配入口，不让读取方法悄悄改状态。
- **数据结构与状态建模**：
  - **禁止多 `bool` 拼状态**（如 `isInit`+`isRunning`+`isClosed`），改用显式状态枚举类型（若零值不能混同合法激活态，`iota 0` 设为 `StatusUnknown`/`Idle` 哨兵）；
  - 分离**不可变配置/只读快照**与**锁保护的可变运行态**，不在同一结构体里把只读字段与高频竞态字段混成一团；
  - 按访问模式与规模选容器：按 key 查用 `map`，有界队列/滑窗用环形缓冲或显式上限 slice，TopK/定时调度用 `container/heap`，明确容量上限与 slice/map 归属权（导出即防御拷贝或只读视图）。

## 2. 编码期高频暗坑防线（逐项自查）

### 正确性与防御编码
- **Typed-nil 接口陷阱**：函数返回 `error` 或接口时，绝不直接 `return typedNilPtr`；成功/空分支必须显式 `return nil`。
- **Slice 别名污染**：对调用方传入的 slice 做 `append` 前，若可能复用底层数组，用满切片表达式 `s[:len(s):len(s)]` 或 `slices.Clone(s)` 隔离；导出方法返回内部 slice/map 时返回防御性拷贝，防止调用方篡改内部状态。
- **小切片截留大数组**：从大 `[]byte` 截取小 token 长期持有时必须 `copy` / `slices.Clone`，避免整个大底层数组无法 GC。
- **数值与边界**：`int64 → int32/uint32` 等窄化转换先做上下界校验，防止静默截断；整数除法先判零；浮点数不用 `==` 直接比较。
- **循环内 `defer`**：`defer` 在函数退出而非循环迭代结束时执行；循环内打开文件/连接/行集时提取子函数确保每次迭代及时释放。
- **空集合与零值**：写 nil map 会直接 panic，零值可用的类型在写入前懒初始化或通过构造函数初始化；所有类型断言使用 `v, ok := x.(T)`（Go 1.25+ 反射优先 `reflect.TypeAssert[T]`）。

### 错误处理与日志
- **单次处理原则**：错误要么包装返回，要么在边界记录日志，不同时 log-and-return 制造重复告警。
- **错误链边界**：包内传递用 `fmt.Errorf("op context: %w", err)` 保留根因；系统对外边界按需用 `%v` 控制内部实现暴露；匹配错误强制用 `errors.Is` / `errors.As`（Go 1.26+ 优先 `errors.AsType[T]`），不用字符串匹配。
- **取消信号语义**：`context.Canceled` / `context.DeadlineExceeded` 与业务失败区分处理，不把取消当普通错误重试或刷 Error 日志。

### 并发与资源生命周期
- **每个 goroutine 必有退出路径**：启动前明确如何通知退出（`ctx.Done()` / done channel）和如何等待结束（`sync.WaitGroup` / `errgroup`）；`wg.Add` 必须在 `go` 之前调用（Go 1.25+ 简单场景可用 `wg.Go`）。
- **Channel 所有权**：只有发送方关闭 channel；函数签名注明方向（`chan<-` / `<-chan`）；`select` 阻塞等待时纳入 `ctx.Done()`。
- **锁与定时器**：持锁期间不做网络/磁盘/不可控回调；`RWMutex` 严禁 RLock 升级 Lock；热循环禁止反复调用 `time.After`（改用 `time.NewTimer` + `Reset`）。
- **资源关闭**：`http.Response.Body`、`sql.Rows`、`sql.Stmt`、文件与连接必关闭；遍历 `sql.Rows` 后必须检查 `rows.Err()`。

### 测试写法与防坑
- **子测试断言隔离**：使用 `stretchr/testify` 时，**禁止在父测试创建 `is := assert.New(t)` 并在 `t.Run` 闭包里复用**——每个 `t.Run` 内必须用子测试自己的 `t` 创建断言实例，否则失败归因错乱且子测试仍报 PASS。
- **确定性并发测试**：涉及 `time.Sleep`/超时/重试的并发逻辑优先采用可注入时钟或 Go 1.25+ `testing/synctest`；含 goroutine 生命周期的包优先配合 `goleak` 防止泄漏。
- **表驱动与命名**：同规则多输入用带 `name` 的表驱动子测试；测试文件按源文件命名（`foo.go` → `foo_test.go`）；不得为测试导出生产 API。

## 3. 验证与门禁执行顺序

按“最窄定向 → 影响面扩面 → 静态与反偷懒门禁”执行（命令附带项目约定的 build tags）：

```bash
# 1. 编译与 vet（含项目约定的 -tags）
go build ./...
go vet ./...

# 2. 定向测试（先红后绿，禁缓存）
go test ./<改动包> -run <TestName> -count=1

# 3. 包级与受影响范围回归（涉及并发/共享状态必加 -race）
go test -race ./<改动包> -count=1
go test ./<受影响包...> -count=1

# 4. 可选静态工具（按本机/仓库可用性执行，未安装标 not_installed）
golangci-lint run ./...
govulncheck ./...

# 5. 确定性反偷懒 Diff 门禁（必跑）
python <skill目录>/scripts/check_exec_gate.py --root <仓库根>
```

> 若环境已接 `gopls`，每次编辑完成后应立即查看 `gopls` 诊断，确保无未解析符号或接口不满足错误。

## 4. 深水区按需路由（平时不读，命中场景再读）

| 遇到以下场景 | 按需读取 [deep-go-topics.md](deep-go-topics.md) 对应小节 |
| --- | --- |
| 复杂 worker pool、pipeline、限流、goroutine 泄漏排查 | §1 并发与取消模式 |
| 外部输入校验、SQL/命令/路径穿越、加密与密钥治理 | §2 安全防御清单 |
| 热点优化、内存逃逸、pprof / trace / `benchstat` 对比 | §3 性能排查与基准 |
| 大规模跨包重命名、解循环依赖、类型别名渐进迁移 | §4 安全重构与 `gopls` 闭环 |
| 升级 Go 1.24–1.27 新特性（`synctest`、`b.Loop`、`os.Root`、`wg.Go` 等） | §5 现代 Go 演进速查 |
