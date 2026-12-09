---
paths:
  - "**/*.cs"
---

# .NET Coding, Testing, Comments and Logging

Applies when writing or changing .NET code (non-Unity). Extends `coding.md`,
including its precedence rule: a project's own convention wins.

| Section | Read when |
|---|---|
| [Code Quality & Type Safety](#code-quality--type-safety) | Writing or changing C# types, APIs, or hot paths |
| [Async & Error Handling](#async--error-handling) | Writing async methods, error paths, or disposal |
| [Comments](#comments) | Adding or changing a public API or method |
| [Logging](#logging) | Adding or changing a log call |
| [.NET Testing](#net-testing) | Adding or changing tests |

## Code Quality & Type Safety

- Keep types `sealed` by default unless intentionally designed for inheritance;
  prefer composition over abstract base hierarchies.
- Respect nullable reference types (NRT): narrow nullability with guard clauses
  (`ArgumentNullException.ThrowIfNull`), pattern matching, or
  `System.Diagnostics.CodeAnalysis` attributes rather than scattering `!` or
  `#pragma warning disable CS86xx`.
- Mark immutable value types `readonly struct` (prevents hidden defensive
  copies). Do not force large types (>16 bytes) or invariant-bearing domain
  objects into `struct` blindly — `default(T)` bypasses constructors.
- Avoid hot-path hidden allocations: do not allocate capturing closures or
  repeated method-group delegates inside tight loops, avoid redundant `.ToList()`
  materialization in LINQ chains, and return read-only collection views
  (`IReadOnlyList<T>`) across API boundaries.
- For EF Core / database queries: use `AsNoTracking()` for read-only paths,
  bound list queries with explicit limits, prevent N+1 queries inside loops,
  and parameterize all raw SQL.
- For trimming/AOT-enabled libraries or apps: never suppress `IL2xxx`/`IL3xxx`
  with `#pragma`; annotate reflection boundaries or use
  `[UnconditionalSuppressMessage]` with justification only at invariant-proven
  leaves.

## Async & Error Handling

- Use `Task` for real I/O; reserve `ValueTask` for hot paths that frequently
  complete synchronously, and never await a `ValueTask` twice or read `.Result`
  before completion.
- Rethrow with `throw;` (never `throw ex;`); never leave empty `catch` blocks;
  keep `OperationCanceledException` distinct from business failures.
- Never block on async code in production (`.Result`, `.Wait()`,
  `.GetAwaiter().GetResult()`) and avoid `async void` outside event handlers.

## Comments

- XML documentation with a single-line `<summary>`.
- Add `<param>`, `<returns>`, `<exception>` only when they add caller-relevant
  information beyond the signature.
- Use `<remarks>` for constraints: blocking, latency risk, thread affinity,
  lifecycle requirements, side effects.
- Document every `public` and `protected` type and member that is part of the
  project's externally callable API (library, package, or cross-project
  boundary); other members follow the internal conditions in `coding.md`.

## Logging

- Use the project's `ILogger<T>` or abstraction.
- Message templates with named placeholders (`"Order {OrderId} failed"`), not
  interpolation or concatenation.
- Pass the exception as the exception argument; do not format `ex.Message`.
- Hot paths: guard with `IsEnabled` or use source-generated `LoggerMessage`.
- Redact secrets, connection strings, tokens, and personal data.

## .NET Testing

Test necessity and retention are governed by `test-driven-change.md`; this
section defines .NET test mechanics.

- Inject `TimeProvider` (.NET 8+) or an existing clock abstraction for timeouts,
  expiration, and retries; avoid `Task.Delay` / `Thread.Sleep` for timing.
- Never mask failures by adding `[Fact(Skip=...)]`, `[Ignore]`, `#if false`,
  `<NoWarn>`, `#pragma warning disable`, or bypassing Central Package Management
  (`Directory.Packages.props`).
- For complex state machines, parsers, or high-complexity hotspots, consider
  property-based tests (`CsCheck`) and CRAP hotspot analysis alongside targeted
  unit/integration tests.

## Deep-Topic Routing (On Demand)

When working on NRT migration, AOT/Trimming, `unsafe` boundaries, EF Core/perf
profiling, `Slopwatch`/`CsCheck`/`CRAP`, or ASP.NET Core security, consult the
matching section in `implementation-exec`'s `references/profile-dotnet.md` and
`references/deep-dotnet-topics.md`.
