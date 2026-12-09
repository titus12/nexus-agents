# .NET 平台检查清单

仅在需求涉及非 Unity 的 .NET 服务、类库或工具时读取。写任务卡的“对外接口 / 实现要点”和用例的“测试替身与注入点”时，逐条判断是否适用；不适用的不要写进文档。具体行为须以仓库 `global.json` 和 `TargetFramework(s)` 核实，不能核实的标 `[待实测]`。

## 公共 API 与兼容性

- 修改已发布的公开类型或方法时，任务卡写清二进制与源码兼容策略：**禁止给已有公开方法新增可选参数**（改用新增重载转发），收紧入参或放宽出参可空注解须评估下游 NRT 源码兼容。
- 写清跨边界集合返回类型（只读视图 `IReadOnlyList<T>` 而非内部可变 `List<T>`）及空值/空集合约定；带业务不变式的值对象慎用 `struct`（警惕 `default(T)` 绕过构造函数）。

## 异步、宿主生命周期与资源

- 所有异步入口写明 `CancellationToken` 透传、超时与取消后状态；`IHostedService` / `BackgroundService` 写清启动失败与优雅停机退出路径。
- 明确 `IDisposable` / `IAsyncDisposable` 的所有权与异常路径释放；热路径同步命中频繁时才评估 `ValueTask`，真 I/O 一律用 `Task`。
- 凡需引入或修改 `lock` / `SemaphoreSlim` / 显式线程 / 原生互操作 / 进程控制等高风险 API 时，按项目 `dotnet-02-runtime-safety.md` 登记为待审批要点。

## AOT / Trimming 与数据访问

- 若项目声明 `IsTrimmable` / `IsAotCompatible` / `PublishAot`，任务卡写明反射边界、源生成方案及 `IL2xxx`/`IL3xxx` 零警告发布验证命令。
- 涉及 EF Core / 数据库查询时，任务卡写清只读路径 `AsNoTracking`、列表硬上限（分页/Take）、防 N+1 策略及事务边界。

## 安全与配置

- 新增 ASP.NET Core 端点写明鉴权/授权策略、资源归属校验与 DTO 边界（防 overposting）；反序列化限制白名单类型；Raw SQL 参数化；密钥与连接串不进源码与日志。
- 若需新增或升级 NuGet 包，写明与 `Directory.Packages.props`（CPM）、目标框架及漏洞/许可策略的兼容核对。

## 测试与验收基础设施

- 时间相关逻辑（超时、过期、退避）要求注入 .NET 8+ `TimeProvider`（或项目既有时钟抽象），用例使用假时钟确定性推进，不依赖 `Task.Delay`/`Thread.Sleep`。
- 复杂状态机或核心规则可按需在用例中规划属性测试（如 `CsCheck`）或高复杂度风险评估（`CRAP`）；项目启用 `Slopwatch` 或 Roslyn 分析器时，将其纳入章 0 验证环境。
