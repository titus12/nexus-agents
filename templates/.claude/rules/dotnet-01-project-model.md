# .NET Project Model

Before changing a .NET project, inspect the nearest applicable:

```text
global.json
*.sln / *.slnx
*.csproj
Directory.Build.props / Directory.Build.targets
Directory.Packages.props
packages.lock.json
existing analyzer and test-project configuration
documented CI commands
```

Respect existing SDK, `TargetFramework`/`TargetFrameworks`, nullable, implicit
using, analyzer, package-management, and test conventions. Do not create or
overwrite `global.json`, project files, or package-management files merely to
apply this AI configuration.

## SDK Policy

1. Respect `global.json` when it exists.
2. Respect existing `TargetFramework` or `TargetFrameworks`.
3. For new-project guidance only, prefer `net10.0`; allow `net9.0` when the
   repository, dependency, or deployment constraint requires it.
4. Do not change `global.json`, target frameworks, or package versions unless
   the user explicitly requests that change.

Reuse established DI and Options patterns instead of introducing new
frameworks or abstractions without evidence.

## Verification Commands

Locate the documented CI command and existing test layout first, then use the
narrowest valid target:

```text
dotnet restore <solution-or-project>
dotnet build <solution-or-project> --no-restore
dotnet test <solution-or-project> --no-build
```

Use a test filter only when it targets the changed behavior and does not hide
related failures. When the repository configures Roslyn analyzers, `dotnet format`,
or `slopwatch` (for example in `.config/dotnet-tools.json` or `.slopwatch/`),
run them against the changed scope and treat newly introduced warnings or slop as
blocking; do not weaken `<NoWarn>` or `<TreatWarningsAsErrors>` to pass. Report
commands that actually ran, their exit status, and any unverified path.
