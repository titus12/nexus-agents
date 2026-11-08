# .NET Library Compatibility

Before changing a public class-library contract, identify:

- public API surface and consumer call sites;
- nullable annotations and null/empty behavior;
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
