# .NET 检查集

仅在 §1.1 识别为 .NET（非 Unity 工程内的 C#）时加载。先读仓库已有规则与 skill（如 `.claude/rules/dotnet-*`、`dotnet-development`、`dotnet-dependency-safety`、`dotnet-testing`），以项目规则为准；下面是补充线索。只使用与改动有关的条目。

## 公共 API 与库兼容

- 公共类型/成员签名、可空注解、空值与空集合行为、异常类型及诊断契约；调用方是否仍可编译、运行。
- **二进制与 NRT 源码兼容**：是否向已发布公开方法新增可选参数（改变 IL 签名导致旧调用方 `MissingMethodException`，应改为新增重载）；是否收紧公开入参（`T? → T`）或放宽公开出参（`T → T?`）导致 NRT 消费方编译报错。
- 程序集/包版本含义；序列化、配置、DI 注册的兼容性；API 边界是否直接暴露内部可变集合（`List<T>`）而非只读视图。
- 破坏性变更是否有迁移影响、消费方验证与发布风险说明；公共 API 是否有项目要求的中文 XML 文档，注释是否与行为一致。

## 运行时、性能与宿主

- `CancellationToken` 是否沿调用链传递，是否被无理由替换为 `CancellationToken.None`。
- `IHostedService` / `BackgroundService` 的启动、停止与关闭行为；停止后后台任务是否退出。
- `IDisposable` / `IAsyncDisposable` 在所有权边界是否释放，异常路径是否释放。
- 超时、重试、幂等、异常行为是否保持，除非需求明确改变。
- fire-and-forget 任务的异常是否被观察；`async void`、`Task.Run` 包装同步阻塞是否合理；`ValueTask` 是否被重复 `await`、在未完成前取 `.Result` 或被误用于必然异步 I/O。
- `HttpClient` 生命周期与复用、`using`、响应体释放。
- 类型与热路径分配：不可变值类型是否缺 `readonly` 触发防御性拷贝；带不变式的值对象若用 `struct` 是否被 `default(T)` 绕过；热路径是否存在捕获外层变量的闭包/方法组委托分配或 LINQ 重复 `.ToList()`；EF Core 只读查询是否漏 `AsNoTracking`、存在循环内 N+1 或无界全表查询。
- Trimming / Native AOT（启用时）：是否存在 `IL2xxx`/`IL3xxx` 警告或误用 `#pragma` 抑制（AOT 下不持久化，须注解反射或叶子处 `[UnconditionalSuppressMessage]`）。

## 异常与错误处理

- `throw ex;` 丢失栈（应 `throw;`）；包装异常时是否保留 `innerException`。
- 公共 API 抛出的异常类型是否符合既有契约；空 `catch`、`catch (Exception)` 后吞掉；`async void` 与未观察的 `Task` 异常。
- `Dispose`/`DisposeAsync` 中抛出；`finally` 中抛出覆盖原异常；`OperationCanceledException` 被当作普通失败记录或重试。
- 用异常做常规流程控制；热路径上的异常成本。

## 高风险 API 与同步（需项目批准）

- 新增、移除或修改：`lock`、`Monitor`、`Mutex`、`SemaphoreSlim`、`ReaderWriterLockSlim`、`WaitHandle`、显式 `Thread`、阻塞等待；以及锁对象、临界区范围、获取顺序、嵌套或锁内执行代码的变化。
- 生产代码中的 `.Wait()`、`.Result`、`WaitOne()` 无限期阻塞、`Thread.Abort()`。
- `StopApplication`、`Environment.Exit/FailFast`、`Process.Start/Kill`；破坏性文件/数据库/缓存/外部服务操作；原生/unsafe 互操作、动态程序集加载、安全或网络暴露变化。
- 项目规则要求事先获得用户批准时，找不到批准记录的改动是**规则违反**；不要把一次批准推广到其他调用点。

## 安全

- 反序列化：`BinaryFormatter` 及不受限的 `TypeNameHandling`、不可信输入的多态反序列化；`Process.Start`、动态代码/程序集加载的输入来源。
- ASP.NET/宿主服务：新增端点是否带 `[Authorize]` 或等价策略、资源归属校验、模型绑定的过量提交（overposting）；CORS、`ServerCertificateCustomValidationCallback` 恒返回 `true` 之类的 TLS 绕过。
- SQL/命令/路径拼接是否参数化或规范化；密钥与连接串是否进入源码、日志或异常信息。

## 依赖与构建

- `global.json`、`TargetFramework(s)`、`Directory.Build.*`、`Directory.Packages.props`、锁文件、分析器配置是否被无必要改动。
- 新增或升级 NuGet 包：目标框架兼容、已有依赖能否替代、漏洞/许可策略、版本是否超出任务范围。
- 构建与测试命令是否与仓库 CI 假设一致。

## 日志与配置

- 密钥不得进源码与日志；沿用既有配置与结构化日志约定；非契约日志措辞变化不单独成问题，影响告警/监控/解析的日志视为契约。

## 验证证据与反偷懒核查

- `dotnet restore` / `build` / `test` 是否实际执行、目标是否覆盖改动路径、退出码与失败数；测试筛选是否掩盖相关失败；项目配置了 Roslyn 分析器、`dotnet format` 或 `slopwatch` 时是否实际运行。
- **反偷懒核查（Slop 检查）**：改动是否新增 `[Fact(Skip=...)]`/`[Ignore]`/`#if false`、`#pragma warning disable`、`<NoWarn>`、`TreatWarningsAsErrors=false`、空 `catch`、测试中 `Task.Delay`/`Thread.Sleep` 或在启用 CPM 时于 `.csproj` 内联包版本。
