---
paths:
  - "**/*.cs"
---

# .NET Comments and Logging

Applies when writing or changing .NET code. Extends `coding.md`, including its
precedence rule: a project's own convention wins.

| Section | Read when |
|---|---|
| [Comments](#comments) | Adding or changing a public API or method |
| [Logging](#logging) | Adding or changing a log call |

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
