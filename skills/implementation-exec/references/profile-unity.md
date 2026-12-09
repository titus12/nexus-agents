# Unity / C# 客户端编码执行 Profile

仅在 §1.2 识别为 `Unity` 时加载（**Unity 优先于 .NET**，不因存在 Unity 生成的 `.csproj`/`.sln` 而误套用服务端 `.NET` 现代特性）。**先显式读取当前仓库的 `.claude/rules/`**（如 `coding.md`、`test-driven-change.md`、`unity-01-project-model.md`、`unity-coding.md` 及 `unity-id-*` 安全规则），以项目规则为最高权威。

## 1. 编码前核对

- 读 `ProjectSettings/ProjectVersion.txt` 确认实际 Unity 版本及对应 C# / .NET Standard 兼容级别——**严禁盲用服务端 .NET 8–11 专属 API**（如 `FrozenDictionary`、`TimeProvider`、C# 14 `field` 等，除非项目明确提供或 polyfill）。
- 区分 **Runtime 与 Editor 程序集边界**（检查 `.asmdef`）：Runtime 代码绝不引用 `UnityEditor`。
- 检查是否涉及生成产物（如 UIArchitect View、自动绑定文件）或高风险资产（Prefab、Scene、`.meta`、GUID、HybridCLR 热更边界）：**不得手改生成文件**，也不得未经确认重做资产或破坏 `.meta` 配对。

## 1.5 新功能接口与数据结构设计选型（§2.1 核对表）

- **模块与接口边界**：
  - **`MonoBehaviour` 保持极薄**：只承接 Unity 生命周期、场景/Inspector 绑定与主线程桥接，核心业务规则、状态机、调度逻辑全部放在纯 C# 类型中（可直接跑在 EditMode 单测）；
  - 明确包/SDK 公共边界（跨 `asmdef` 或 `Api/` 目录）与内部实现隔离，对外接口显式定义线程要求、取消路径与异常吞吐边界。
- **数据结构与状态建模**：
  - 用**显式状态枚举 + 代次计数器（generation/epoch）**替代零散生命周期 `bool`（`isInit`/`isStopping`/`isDisposed`），天然防御异步回调或切后台恢复后的迟到写入；
  - **跨线程快照隔离**：入队到后台线程（序列化/压缩/上传）的数据必须设计为不可变快照结构体/只读对象，绝不把可变 Unity 对象或共享容器传给后台线程；
  - **热路径容器选型**：每帧/高频入队路径优先预分配数组、环形缓冲、结构体缓冲或对象池，并明确条数与字节上限及淘汰策略。

## 2. 编码期高频暗坑防线（逐项自查）

### 主线程、生命周期与对象销毁语义
- **Unity API 主线程约束**：凡涉及后台线程（网络、序列化、压缩、文件 I/O），必须显式写明线程切换边界与回调触发线程；后台线程不得读取可变的 Unity 对象，只操作入队时冻结的数据快照。
- **Unity `== null` vs `?.`/`??` 陷阱**：继承自 `UnityEngine.Object` 的对象在 `Destroy` 后，C# 重载的 `obj == null` 为 `true`，但原生 `?.`、`??`、`is null` 仍将其视为非空托管引用！对 `UnityEngine.Object` 判活必须用 `obj == null` / `if (obj)`，不可盲目改写成 `?.`。
- **迟到回调与取消**：异步完成、协程恢复、主线程派发后必须二次检查宿主是否已销毁/取消/重置（代次/版本号守卫），防止旧结果覆盖新状态或操作已销毁对象。
- **平台生命周期差异**：`OnApplicationPause` / `OnApplicationFocus` / `OnApplicationQuit` 在 iOS/Android/WebGL/小游戏平台行为不一致，被系统强杀无回调；核心数据持久化与上报不得假定退出回调一定触发，依赖此类回调的行为必须标明需真机验证。

### 异常、事件分发与日志
- **SDK / 事件边界隔离**：SDK 公共边界捕获内部异常不向业务层裸抛；事件/`UnityEvent` 分发时防范单个订阅者异常中断后续订阅者或帧循环；`OnDestroy`/`OnDisable` 中不抛出未捕获异常导致清理中断。
- **禁止 `async void` 静默吞异常**与仅 `Debug.LogException` 后仍按成功路径继续执行。
- **高频日志门禁**：`Update`/`FixedUpdate`/`LateUpdate` 及高频事件入队路径严禁输出 Debug 以上日志；Debug 诊断日志按项目 `unity-coding.md` 的 `DEVELOP_<FEATURE>_LOG` / `[Conditional]` 开关隔离，绝不记录密钥、令牌或用户敏感信息。

### 内存、GC 与 IL2CPP / AOT / 热更
- **高频路径零分配**：每帧或高频入队路径避免隐式装箱、临时数组、LINQ 链以及**捕获外部变量的 lambda/方法组委托分配**；必要时使用对象池或预分配缓冲区。
- **有界缓存与队列**：内存队列、重试缓冲、离线事件池必须有明确条数/字节上限与淘汰规则，避免异常断网下 OOM。
- **IL2CPP / AOT / HybridCLR 兼容**：警惕动态反射、运行时构造未知值类型泛型实例（如 `MakeGenericType`）、无 `[Preserve]`/`link.xml` 保护的序列化类型被裁剪；项目启用 HybridCLR 时严格遵守首包 AOT 与热更程序集边界。

### 资产、安全与可测试性
- **`.meta` 配对纪律**：新增 `.cs` 或资产时确认对应 `.meta`（由 Unity Editor 生成），删除文件时连同 `.meta` 一并清理，不丢失或替换已有文件的 GUID。
- **客户端不可信**：数值结算、权益、权限不得只靠客户端校验；密钥/签名材料不硬编码也不明文存 `PlayerPrefs`；调试/测试后门必须限定在 `#if UNITY_EDITOR` 或显式开发开关内。
- **时钟与依赖注入**：耗时/退避/超时使用单调时钟而非设备墙钟；时钟、随机源、传输层、存储通过接口或委托注入，使 EditMode/PlayMode 测试确定性可复现。

## 3. 验证与门禁执行顺序

优先通过项目约定的验证入口（如 UnityMCP `run_tests` / Console 查询，或项目脚本）执行：

1. **编译与 Console 门禁**：触发脚本编译，检查 Unity Console 确认**零编译错误、零本次新增 Warning**；
2. **定向测试（先红后绿）**：
   - 纯逻辑/架构/故障注入优先跑 **EditMode** 测试；
   - 涉及帧循环、主线程调度或 MonoBehaviour 生命周期的跑定向 **PlayMode** 测试（指定 `group_names`/filter）；
3. **扩面回归**：按影响面扩大至相关测试程序集；若存在存量基线失败，明确与本次改动对照，确认**无新增失败**；
4. **真机/目标平台标明**：涉及平台生命周期回调、小游戏/WebGL 桥接、IL2CPP 裁剪或真实性能结论的，编辑器通过只记为“编辑器验证通过”，真机项标 `not_run` / `[待实测]`；
5. **临时产物核对**：检查测试运行是否产生未跟踪的临时文件（如 `Assets/InitTestScene*.unity` 及 `.meta`、`UserSettings/` 漂移），在报告中注明或按项目约定清理；
6. **确定性反偷懒 Diff 门禁（必跑）**：

```bash
python <skill目录>/scripts/check_exec_gate.py --root <仓库根>
```

## 4. 深水区按需路由（平时不读，命中场景再读）

| 遇到以下场景 | 按需读取 [deep-unity-topics.md](deep-unity-topics.md) 对应小节 |
| --- | --- |
| 高频入队/Update 零 GC、闭包分配、对象池、有界队列设计 | §1 热路径内存与零分配 |
| IL2CPP 裁剪、泛型共享、HybridCLR 热更边界、WebGL/小游戏平台差异 | §2 IL2CPP / AOT 与平台边界 |
| EditMode vs PlayMode 分层、手动推进时钟、异步确定性测试与真机验证 | §3 Unity 确定性测试与验证 |
