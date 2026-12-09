# .NET 编码执行 Profile

仅在 §1.2 识别为 `.NET`（**非 Unity 工程内的 C#**）时加载。**先显式读取当前仓库的 `.claude/rules/`**（如 `coding.md`、`test-driven-change.md`、`dotnet-01-project-model.md`、`dotnet-02-runtime-safety.md`、`dotnet-03-library-compatibility.md`、`dotnet-coding.md`），以项目规则为最高权威；本文件补充编码当下的高危暗坑防线、工具闭环与深水区路由。

## 1. 编码前核对

- 检查最近的 `global.json`、`*.sln`/`*.slnx`、`*.csproj`、`Directory.Build.props`、`Directory.Packages.props`、`packages.lock.json`、`.editorconfig` 与 `.config/dotnet-tools.json`。
- 遵守既有 `TargetFramework(s)`、CPM（中央包管理）与分析器策略；**不得**为迎合本 skill 而修改 `global.json`、目标框架、包版本或放宽 `<NoWarn>` / `<TreatWarningsAsErrors>`。
- 若涉及高风险 API（`lock`/`Monitor`/`SemaphoreSlim`/显式 `Thread`/阻塞等待/进程控制/`unsafe`/安全边界变化），先按 `dotnet-02-runtime-safety.md` 停下来请求用户明确批准。

## 1.5 新功能 API 与数据结构设计选型（§2.1 核对表）

- **外部 API 设计**：
  - 坚持 **Extend-only** 演进：新增能力靠新重载或新选项属性，绝不改已有公开签名或追加可选参数；
  - 参数接收最窄抽象（`IReadOnlyList<T>`、`ReadOnlySpan<T>`、`IEnumerable<T>`），返回值暴露只读集合或明确领域类型，绝不直接泄漏内部可变 `List<T>`/`Dictionary<K,V>`；
  - 明确同步、`Task<T>`、`IAsyncEnumerable<T>` 流式与领域专用 Result 契约，避免多个同类型裸 `string`/`int` 参数并排导致调用方传反。
- **数据结构与状态建模**：
  - **用类型系统让非法状态不可表示**：用显式状态枚举或封闭 `sealed record` 变体替代零散 `bool` 标志位；
  - **值类型与引用类型选型**：不可变 DTO/事件/快照优先 `sealed record`；≤16 字节且无复杂不变式的小值用 `readonly record struct`；含强构造不变式（需防 `default(T)` 绕过）或较大对象用 `sealed record class`；
  - 分离**不可变配置/快照**与**可变运行态**；静态只读查表（.NET 8+）用 `FrozenDictionary`/`FrozenSet`，生产消费解耦优先 `Channel<T>`，缓存/队列必设容量上限。

## 2. 编码期高频暗坑防线（逐项自查）

### 类型安全、NRT 与公共 API 兼容
- **二进制兼容陷阱（高频重坑）**：**禁止向已发布的公开方法新增可选参数**——这会改变 IL 方法签名，导致旧编译调用方运行时抛 `MissingMethodException`；必须新增方法重载并转发。
- **NRT 源码兼容与空安全**：公开 API 收紧入参（`T? → T`）或放宽出参（`T → T?`）对开启 NRT 的下游消费方是源码破坏性变更；禁止用 `!`（null-forgiving）或 `#pragma warning disable CS86xx` 掩盖设计问题，优先通过早返回守卫、模式匹配或 `System.Diagnostics.CodeAnalysis` 特性表达不变量。
- **Struct 陷阱**：自定义值类型若不可变必加 `readonly`（防隐藏防御性拷贝）；大 struct（通常 >16 字节，如含 `decimal` + `string`）传值复制反而伤性能；带业务不变式校验的值对象需警惕 `default(T)` 会绕过构造函数产生非法空值——强不变式场景优先考虑 `sealed record class` 或做好默认值防御。
- **默认 `sealed`**：非刻意设计为扩展基类的类型默认 `sealed`，既明确设计意图又利于 JIT 去虚化；不写多余的抽象基类。

### 异步、并发与资源所有权
- **`CancellationToken` 贯通**：所有异步 I/O 入口透传 `CancellationToken`，不无故替换为 `CancellationToken.None`；库代码按项目约定使用 `ConfigureAwait(false)`。
- **严禁同步阻塞异步**：生产代码禁止 `.Result`、`.Wait()`、`GetAwaiter().GetResult()`（防线程池饥饿与死锁）以及 `async void`（事件处理器外）。
- **`ValueTask` 红线**：只用于高频且常同步命中的热路径（如内存缓存）；真 I/O 直接用 `Task`。`ValueTask` 绝不可被多次 `await`，也不可在未完成前取 `.Result`。
- **异常与释放**：重抛必用 `throw;`（`throw ex;` 会截断堆栈）；`OperationCanceledException` 与常规故障分开处理；禁止空 `catch`；`IDisposable`/`IAsyncDisposable` 在所有权边界释放且异常路径不泄漏，`Dispose` 中不抛异常掩盖主异常。

### 性能、数据访问与 AOT 边界
- **热路径委托与闭包分配**：避免在高频循环/中间件热路径构造捕获外部变量的 lambda 或每次传递实例方法组（优先 `static` lambda、缓存委托或基准实测）。
- **延迟枚举与集合**：避免 LINQ 链中过早/多次 `.ToList()` 物化；API 边界返回只读视图（`IReadOnlyList<T>`）而非内部可变 `List<T>`；静态只读查表在 .NET 8+ 可用 `FrozenDictionary`/`FrozenSet`。
- **数据库与 EF Core**：只读查询用 `AsNoTracking()`；警惕循环内查询（N+1）与无界全表加载（必加 `Take`/分页上限）；Raw SQL 强制参数化，禁止字符串拼接。
- **AOT / Trimming 抑制**：库或应用开启 `IsTrimmable`/`IsAotCompatible`/`PublishAot` 时，禁止用 `#pragma` 压 `IL2xxx`/`IL3xxx`（不持久化到 IL），只在证明安全的最窄叶子处用 `[UnconditionalSuppressMessage(..., Justification = "...")]`。

### 测试与反偷懒底线
- **时间可控**：涉及超时、过期、定时的逻辑强制注入 .NET 8+ `TimeProvider`（测试用 `FakeTimeProvider`），禁止在测试中写 `Task.Delay` / `Thread.Sleep` 凑时序。
- **CPM 与构建纪律**：启用中央包管理时，禁止在 `.csproj` 中偷偷内联 `Version="..."` 或 `VersionOverride` 绕过管理。
- **零 Slop 容忍**：不通过 `[Fact(Skip=...)]`、`#if false`、`<NoWarn>`、`#pragma warning disable` 或空 `catch` 让测试/编译通过。

## 3. 验证与门禁执行顺序

先查项目文档/CI 约定命令，再按“最窄有效目标 → 扩面回归 → 反偷懒门禁”执行：

```bash
# 1. 恢复与编译（尊重项目既有分析器与告警策略）
dotnet restore <solution-or-project>
dotnet build <solution-or-project> --no-restore

# 2. 定向测试（先红后绿；过滤器不得掩盖相关失败）
dotnet test <test-project> --no-build --filter "<TargetFilter>"

# 3. 扩面回归
dotnet test <solution-or-affected-tests> --no-build

# 4. 可选工具门禁（按本机/仓库可用性执行，未安装标 not_installed）
slopwatch analyze -d . --fail-on warning
dotnet format <solution-or-project> --verify-no-changes
dotnet list package --vulnerable --include-transitive

# 5. 确定性反偷懒 Diff 门禁（必跑）
python <skill目录>/scripts/check_exec_gate.py --root <仓库根>
```

## 4. 深水区按需路由（平时不读，命中场景再读）

| 遇到以下场景 | 按需读取 [deep-dotnet-topics.md](deep-dotnet-topics.md) 对应小节 |
| --- | --- |
| 存量项目迁移 NRT、复杂可空属性注解、C# 14 `field` 关键字 | §1 NRT 注解与 API 兼容 |
| `PublishTrimmed`/`PublishAot`、`IL2xxx/IL3xxx`、`UnsafeAccessor`、源生成器 | §2 AOT/Trimming 与 Unsafe 边界 |
| 高吞吐热路径分配、BenchmarkDotNet、EF Core / 数据库 N+1 与读写优化 | §3 性能、委托分配与数据访问 |
| 复杂状态机属性测试（`CsCheck`）、`CRAP` 复杂度热点、`Slopwatch` 集成 | §4 高信号测试与反作弊门禁 |
| ASP.NET Core 鉴权/授权、反序列化、注入、TLS 与依赖安全 | §5 .NET 安全防御清单 |
