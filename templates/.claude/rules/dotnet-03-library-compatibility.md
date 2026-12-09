# .NET Library Compatibility

Before changing a public class-library contract, identify:

- public API surface and consumer call sites (never add an optional parameter
  to an existing public method — that changes the IL signature and breaks
  binary compatibility with `MissingMethodException`; add a new overload instead);
- nullable annotations and null/empty behavior (tightening an input `T? -> T`
  or loosening an output `T -> T?` can break NRT-enabled consumers at compile time);
- exception types and message/diagnostic contracts where relied upon;
- package and assembly versioning implications;
- serialization, configuration, or DI registration compatibility.

## Dependency Changes

Before adding or updating a NuGet package, inspect `Directory.Packages.props`,
`PackageReference` items, `packages.lock.json` or the repository lock-file
policy, target-framework compatibility, and the existing vulnerability and
license policy. Prefer an existing dependency or framework capability over a
new package, and do not modify package versions outside the approved task
scope.

## Breaking Changes

Avoid breaking changes and dependency expansion unless the user explicitly
approves them. When a breaking change is required, state the migration impact,
consumer verification, and release risk before implementation.
