# .NET 深水区专题参考（按需读取）

平时不加载；仅当 `profile-dotnet.md` 的深水区路由表命中对应场景时，按章节读取所需小节。

## 目录

- [§1 NRT 注解与 API 兼容](#1-nrt-注解与-api-兼容)
- [§2 AOT/Trimming 与 Unsafe 边界](#2-aottrimming-与-unsafe-边界)
- [§3 性能、委托分配与数据访问](#3-性能委托分配与数据访问)
- [§4 高信号测试与反作弊门禁](#4-高信号测试与反作弊门禁)
- [§5 .NET 安全防御清单](#5-net-安全防御清单)

---

## §1 NRT 注解与 API 兼容

### 常用 `System.Diagnostics.CodeAnalysis` 特性速查

| 契约语义 | 特性 | 典型场景 |
| --- | --- | --- |
| Try 模式成功时输出非空 | `[NotNullWhen(true)] out T? value` | `TryParse` / `TryGetValue` |
| 返回值为某布尔值时某成员已初始化 | `[MemberNotNullWhen(true, nameof(Prop))]` | 校验状态标志后再访问成员 |
| 辅助初始化方法保证成员非空 | `[MemberNotNull(nameof(_field))]` | 构造函数调用 `Init()` 辅助方法 |
| 输入非空则输出非空 | `[return: NotNullIfNotNull(nameof(input))]` | 透传转换函数 |
| 必然抛异常永不返回 | `[DoesNotReturn]` / `[DoesNotReturnIf(false)]` | 自定义 `ThrowHelper` / 断言守卫 |
| 属性可设 null 但读出永不为 null | `[AllowNull]` | setter 将 `null` 归一化为默认值 |

- **先改控制流再考虑 `!`**：用早返回守卫（`ArgumentNullException.ThrowIfNull`）或模式匹配（`if (order?.Customer is not { } c) return;`）建立非空作用域，不要在业务代码里到处撒 `!`。
- **C# 14 `field` 关键字（.NET 10+）**：懒初始化属性 `string Prop => field ??= Compute();` 具备编译器 null 弹性分析，不会触发误报 `CS8618`。
- **公共库兼容性铁律**：
  1. **禁止向已有公开方法添加可选参数**：改变 IL 签名，导致未重编译的二进制调用方运行时抛 `MissingMethodException` → **必须新增重载**；
  2. **审查公开 NRT 变化**：收紧入参（`T? → T`）或放宽出参（`T → T?`）对开启 `<WarningsAsErrors>` 的消费方构成源码破坏。

---

## §2 AOT/Trimming 与 Unsafe 边界

### Trimming 与 Native AOT
- **核心区分**：`PublishTrimmed`（ILLink 静态可达裁剪）容忍部分 `Reflection.Emit`；`PublishAot` 强制裁剪且无 JIT，不支持 `Reflection.Emit` 和未知运行时泛型构造。
- **库声明**：`<IsTrimmable>true</IsTrimmable>` / `<IsAotCompatible>true</IsAotCompatible>`，并通过一个引用该库的最小发布测试应用执行 `dotnet publish -c Release -r <rid> -p:PublishAot=true` 验证零警告。
- **注解而非盲目去反射**：
  - 让链接器看到反射目标：在 `Type` 参数/泛型参数上传播最窄的 `[DynamicallyAccessedMembers(...)]`；
  - 无法静态分析的入口标 `[RequiresUnreferencedCode]` / `[RequiresDynamicCode]`；
  - 用源生成器、`System.Text.Json` 源生成上下文或 `[UnsafeAccessor]`（.NET 8+）替代运行时反射扫描；
  - 仅在已证明不变量的叶子处用 `[UnconditionalSuppressMessage(..., Justification = "...")]`，**绝不用 `#pragma`**（不持久化到 IL）。

### `unsafe` 代码与内存安全边界
- **三选一边界策略**：能用 `Span<T>` / `ReadOnlySpan<T>` / `BinaryPrimitives` / `SafeHandle` 等价替代的直接**移除 `unsafe`**；实现内部能校验全部前置条件的**局部化到最小 `unsafe` 块**暴露安全 API；必须由调用方保证内存/生命周期契约的**显式向上传播**。
- **证明清单**：每处 `unsafe` 必须核验边界、所有权、pinning/GC 移动、对齐、重叠、异常/释放清理，并在非显而易见处写简明 `// SAFETY:` 注释说明不变量。

---

## §3 性能、委托分配与数据访问

### 热路径委托与对象分配
- **闭包分配**：捕获外层变量的 lambda（如 `ctx => next.Invoke(ctx)`）每次构造分配闭包对象；高频路径改用 `static` lambda、在构建期缓存委托，或用参数透传状态。
- **方法组分配**：将实例方法组直接传给委托参数可能每次分配，热路径缓存为字段或基准验证。
- **测量优于直觉**：虚调用、接口分发、委托工厂的 JIT 去虚化与内联行为随 .NET 版本变化，任何热路径优化须经 **BenchmarkDotNet** 前后对比验证，不凭直觉做复杂抽象。
- **缓冲复用**：小临时缓冲用 `stackalloc`（严控尺寸防栈溢出），大缓冲用 `ArrayPool<T>.Shared.Rent/Return`（`try/finally` 归还，敏感数据归还前清零）。

### EF Core 与数据库性能
- **只读不追踪**：查询展示/只读数据默认 `.AsNoTracking()`；只选需要字段（`.Select(...)` 投影）避免搬运整行大列。
- **防 N+1 与无界查询**：禁止循环内逐条查库，合并为批量查询或显式 `Include`/拆分查询；列表查询必设 `Take`/分页硬上限。
- **参数化与事务边界**：Raw SQL 用 `FromSqlInterpolated` / 参数化命令，绝不拼接 SQL；事务内不做外部 HTTP/RPC 调用。

---

## §4 高信号测试与反作弊门禁

1. **`Slopwatch`（防 LLM Reward Hacking）**：
   - 本地工具安装后用 `slopwatch init` 建立 `.slopwatch/baseline.json` 隔离存量债务；
   - 每次改动后跑 `slopwatch analyze -d . --fail-on warning`，卡死 `SW001`（跳过测试）、`SW002`（`#pragma` 抑制）、`SW003`（空 `catch`）、`SW004`（测试延迟）、`SW005`（`<NoWarn>` / 关 `TreatWarningsAsErrors`）、`SW006`（绕过 CPM）。
2. **`CRAP Score`（Change Risk Anti-Patterns）**：
   - 公式：`CRAP = Complexity × (1 - Coverage)²`；用 `coverlet` 输出 `opencover` 格式 + `ReportGenerator` 生成 Risk Hotspots；
   - 优先重构或补测 `CRAP > 30` 的高复杂度低覆盖方法，而非对简单属性刷覆盖率。
3. **`CsCheck`（属性与模型测试）**：
   - 对状态机、编解码往返、并发数据结构、复杂规则引擎，用 `Gen` + `Sample` / `SampleModelBased` 自动生成边界序列并自动 shrink 最小反例；复现失败种子后把关键边界固化为普通回归测试。
4. **Roslyn 静态分析器标配建议**（若项目尚未引入，向用户建议而非私自修改配置）：
   - `Meziantou.Analyzer` + `Microsoft.VisualStudio.Threading.Analyzers` + `SonarAnalyzer.CSharp`。

---

## §5 .NET 安全防御清单

1. **鉴权与授权**：ASP.NET Core 新增端点核对 `[Authorize]` / 策略 / 最小 API `.RequireAuthorization()`；校验资源归属（防 IDOR 越权）；避免直接绑定领域实体导致 overposting（使用专用 DTO）。
2. **反序列化与执行**：严禁 `BinaryFormatter` 与不受限 `Newtonsoft.Json` `TypeNameHandling`；不可信输入的多态反序列化必须使用白名单派生类型；`Process.Start` 禁拼不可信参数。
3. **注入与传输**：SQL 参数化；文件路径用 `Path.GetFullPath` + 根目录前缀校验防穿越；严禁 `ServerCertificateCustomValidationCallback` 恒返 `true`；CORS 不在带凭据模式下放开任意源。
4. **敏感信息与供应链**：密钥/连接串不进源码、日志与异常返回；通过 `dotnet list package --vulnerable --include-transitive` 核查已知漏洞。
