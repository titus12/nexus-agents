# Unity / C# 客户端检查集

仅在 §1.1 识别为 Unity 时加载。先读仓库已有规则与 skill（如 `.claude/rules/unity-*`、`uiarchitect/*`，以及 `unity-asset-safety`、`unity-logic-review`、`unity-bugfix-review`、`unity-ui-developer`、`unity-testing`），以项目规则为准；下面是补充线索。只使用与改动有关的条目。

## 线程与生命周期

- Unity API 的线程要求；主线程派发后的对象是否仍有效，取消/销毁后是否仍产生回调或状态写入。
- 对象生命周期、事件绑定/解绑、域重载、场景切换、前后台切换与初始化幂等性；区分托管空值与 Unity 对象销毁语义（`== null` 与 `?.` / `??` 的差异）。
- async、取消、超时、重试与迟到完成是否能造成重复完成、旧结果覆盖新状态或资源泄漏。
- `OnApplicationPause/Focus/Quit` 在各平台触发不同；被系统杀死通常无回调，依赖它们的行为须真机证据。

## 异常与错误处理

- 事件/回调/`UnityEvent` 分发中某个订阅者抛出异常，是否会中断同一事件的后续订阅者或后续帧逻辑。
- SDK/插件内部异常是否在公共边界捕获，不向业务抛出；协程与 `async void` 中的异常是否被观察，还是静默丢失。
- `Debug.LogException` 之后继续走成功路径；`OnDestroy`/`OnDisable` 中抛出导致清理中断。

## 资产与序列化（高风险）

- Prefab、Scene、`.meta`、GUID、图集、Sprite 与序列化引用变更：核对资产与对应 `.meta` 的配对、GUID 和引用迁移。删除资产时连同对应 `.meta` 一起删除是正常操作；只有资产仍存在却丢失/更换 `.meta`，或现有引用因 GUID 变化而失效时才报告，并先核实是否有意迁移和更新引用。
- 序列化字段、类型、命名空间、程序集身份或脚本位置变化是否使已有数据/引用失效；涉及时读取直接相关资产及 `.meta`，不扩展为无关资产扫描。
- Editor 与 Runtime 边界：Runtime 代码不得依赖 `UnityEditor`；仅 Editor 代码应在 Editor 程序集或 Editor 路径。
- 生成的 View/UI 产物（如 UIArchitect）不得手改；问题应修在生成器、模板、Resolver 元数据或源 PSD。生成字段名和绑定路径须保持确定性，公共契约变化须有兼容说明。
- 大范围资产重新生成/重写，未经需求明确要求时视为风险。

## 安全（客户端）

- 客户端是不可信环境：付费、权益、数值结算、权限判定不得只靠客户端校验；客户端可见的密钥、令牌与签名材料是否硬编码或进入 `PlayerPrefs` 明文、日志、崩溃上报。
- 深链、`Application.OpenURL`、WebView、聊天/用户生成内容（如富文本标签）作为输入时的校验与转义；`JsonUtility`/反序列化的输入来源。
- 调试开关、测试入口、`#if UNITY_EDITOR` 之外的作弊/调试后门是否可能进入发布包；TLS 证书校验是否被关闭。

## IL2CPP / AOT / 热更

- 裁剪、反射、泛型实例化、原生桥接；只有项目使用 HybridCLR 时再核对其程序集边界、新旧首包与热更 DLL 组合，并遵守项目对 RTC/HybridCLR 的边界规则。
- Android/iOS/WebGL 平台 API、权限、桥接签名、回调对象持有、线程和资源释放。编辑器通过不代表真机或目标平台行为通过。

## UI 变更

- View/ViewModel/Presenter 职责边界是否被破坏，是否复用既有 UIArchitect/UGUI/TMP 模式。
- 打开、关闭、重新打开与输入锁释放路径；锚点、轴心、安全区域、文本溢出、列表边界、加载与错误状态。

## 性能

- 高频调用（Update、事件入队）中的分配、装箱、复制与无界缓存；联系实际频率、规模和观测，不把任何分配都列成缺陷。

## 验证证据

- 编译状态与 Console 错误/警告；EditMode / PlayMode 测试是否真实执行及结果。
- 涉及帧循环、生命周期、平台差异的行为，编辑器证据不替代真机/目标平台证据。
