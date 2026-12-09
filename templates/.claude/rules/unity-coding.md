---
paths:
  - "**/*.cs"
---

# Unity C# Comments and Logging

Applies when writing or changing Unity C# code. Extends `coding.md`, including
its precedence rule: the project's existing logger, switch, and conventions win.

| Section | Read when |
|---|---|
| [Runtime & Memory Guardrails](#runtime--memory-guardrails) | Writing or changing Unity C# logic or async/hot paths |
| [Comments](#comments) | Adding or changing a method or type |
| [Logging](#logging) | Adding or changing a log call |
| [Enabling develop logs](#enabling-develop-logs) | Adding Debug logs or a new feature switch |

## Runtime & Memory Guardrails

- Respect Unity's actual C# / .NET Standard compatibility level in
  `ProjectSettings/ProjectVersion.txt`; do not introduce server-side .NET 8+
  APIs unless the project explicitly provides them.
- Keep Unity API calls on the main thread; background threads operate only on
  immutable snapshots taken at enqueue time. Re-check destruction, cancellation,
  or generation guards after async/main-thread dispatch.
- For `UnityEngine.Object` subclasses, check destruction with `obj == null` /
  `if (obj)` — never replace with `?.`, `??`, or `is null` (they bypass
  Unity's destroyed-object overload).
- Avoid allocations in `Update` and high-frequency enqueue paths (no boxing,
  LINQ chains, or capturing closures); keep queues and retry buffers bounded.
- Account for IL2CPP/AOT trimming (avoid unpreserved dynamic reflection or
  runtime `MakeGenericType` over value types) and HybridCLR assembly boundaries
  when enabled.
- Catch SDK/internal exceptions at public boundaries; isolate event subscriber
  exceptions; use monotonic clocks and injectable dependencies so EditMode and
  PlayMode tests remain deterministic without `Task.Delay` or `WaitForSeconds`.

## Comments

- XML documentation with a single-line `<summary>`.
- `<param>`, `<returns>`, `<exception>` only when they add caller-relevant
  information beyond the signature.
- `<remarks>` only for real constraints: main-thread only, lifecycle ordering
  (`Awake`/`OnEnable`/`OnDestroy`), callbacks after destruction or
  cancellation, side effects.
- In Unity, "externally callable" means the package or SDK boundary (types
  exposed across an asmdef or in an `Api` folder); comments there are required.
  Other `public` members, including `MonoBehaviour` public members, are treated
  as internal under `coding.md`.
- Do not comment Unity message methods (`Awake`, `Update`, ...) unless they
  hold non-obvious behavior. Do not edit comments in generated View files;
  change the generator or source.

## Logging

- Use the project's logger or wrapper; call `UnityEngine.Debug` directly only
  when none exists.
- Warning and Error are never compiled out. They are controlled only by the
  runtime level.
- Info keeps the `coding.md` meaning (lifecycle and state transitions) and is
  never compiled out. Only Debug, which is diagnostic, goes through a develop
  switch (below).
- No logs in `Update`, `FixedUpdate`, `LateUpdate`, or per-frame loops above
  Debug; aggregate or guard.
- Logs may be captured on device or uploaded: no tokens, signatures,
  credentials, or personal data.
- Log an exception with its stack trace once, at the handling boundary.

## Enabling develop logs

Debug logs are off by default and removed at compile time unless the
feature's symbol is defined.

- Symbol name: `DEVELOP_<FEATURE>_LOG` (for example `DEVELOP_SESSION_LOG`),
  one per feature. If the project already has a switch scheme, use it instead.
- Wrap the Debug call site; do not add a new method just for gating:

  ```csharp
  #if DEVELOP_SESSION_LOG
  _logger.Debug("session refreshed");
  #endif
  ```

  If the project's logger already exposes `[Conditional]` methods, use those
  instead of `#if`.
- With `[Conditional]`, arguments are not evaluated when the symbol is
  undefined, so they must have no side effects.
- Enable by adding the symbol under Player Settings > Other Settings >
  Scripting Define Symbols for the target platform. Record each new symbol and
  what it covers in the project's docs or KB so others can find it.
