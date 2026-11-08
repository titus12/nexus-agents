param(
  [string]$ProjectRoot = "D:\workspace\src\btd-game-server",
  [switch]$Apply
)

$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent $PSScriptRoot
$templateRoot = Join-Path $repoRoot "templates"

if (-not (Test-Path -LiteralPath $templateRoot)) {
  throw "templates directory not found: $templateRoot"
}
if (-not (Test-Path -LiteralPath $ProjectRoot -PathType Container)) {
  throw "project root not found: $ProjectRoot"
}

$ProjectRoot = (Resolve-Path -LiteralPath $ProjectRoot).ProviderPath

$copyJobs = @()

function Write-Utf8NoBom {
  param(
    [string]$Path,
    [string]$Content
  )

  $encoding = New-Object System.Text.UTF8Encoding($false)
  [System.IO.File]::WriteAllText($Path, $Content, $encoding)
}

function ConvertTo-Slug {
  param([string]$Value)

  $slug = $Value.ToLowerInvariant() -replace "[^a-z0-9]+", "-"
  return $slug.Trim("-")
}

function Normalize-RepoKey {
  param([string]$Remote)

  $value = $Remote.Trim()
  if ($value.EndsWith(".git")) {
    $value = $value.Substring(0, $value.Length - 4)
  }
  $value = $value -replace "^git@", ""
  $value = $value -replace ":", "/"
  $value = $value -replace "^https://", ""
  $value = $value -replace "^http://", ""
  return $value.ToLowerInvariant()
}

function Get-RepoKey {
  param([string]$Root)

  $config = Join-Path $Root ".git\config"
  if (Test-Path -LiteralPath $config -PathType Leaf) {
    $inOrigin = $false
    foreach ($line in Get-Content -LiteralPath $config) {
      $trimmed = $line.Trim()
      if ($trimmed.StartsWith("[")) {
        $inOrigin = $trimmed -ieq "[remote `"origin`"]"
        continue
      }
      if ($inOrigin -and $trimmed.StartsWith("url")) {
        $parts = $trimmed -split "=", 2
        if ($parts.Count -eq 2 -and $parts[1].Trim()) {
          return Normalize-RepoKey -Remote $parts[1]
        }
      }
    }
  }

  return "local:" + (ConvertTo-Slug -Value (Split-Path -Leaf $Root))
}

function Ensure-GitIgnoreRule {
  param(
    [string]$Root,
    [string]$Rule
  )

  $gitignore = Join-Path $Root ".gitignore"
  $content = ""
  if (Test-Path -LiteralPath $gitignore -PathType Leaf) {
    $content = Get-Content -LiteralPath $gitignore -Raw
    foreach ($line in ($content -split "`n")) {
      if ($line.Trim() -eq $Rule) {
        return
      }
    }
  }
  if ($content -and -not $content.EndsWith("`n")) {
    $content += "`n"
  }
  $content += "$Rule`n"
  Write-Utf8NoBom -Path $gitignore -Content $content
}

function Write-ProjectLocalMetadata {
  param([string]$Root)

  $projectName = Split-Path -Leaf $Root
  $metadataPath = Join-Path $Root ".nexus"
  $importedAt = $null
  if (Test-Path -LiteralPath $metadataPath -PathType Leaf) {
    try {
      $existing = Get-Content -LiteralPath $metadataPath -Raw | ConvertFrom-Json
      $importedAt = $existing.importedAt
    }
    catch {
      $importedAt = $null
    }
  }
  $now = (Get-Date).ToString("o")
  if (-not $importedAt) {
    $importedAt = $now
  }

  $metadata = [ordered]@{
    schemaVersion = 1
    projectId = ConvertTo-Slug -Value $projectName
    projectName = $projectName
    repoKey = Get-RepoKey -Root $Root
    localPath = $Root
    importedAt = $importedAt
    lastScannedAt = $now
  }
  Write-Utf8NoBom -Path $metadataPath -Content (($metadata | ConvertTo-Json -Depth 4) + "`n")
}

function Add-CopyJobs {
  param(
    [string]$SourceDir,
    [string]$Filter,
    [string]$DestinationDir
  )

  if (-not (Test-Path -LiteralPath $SourceDir)) {
    return
  }

  Get-ChildItem -LiteralPath $SourceDir -File -Filter $Filter | Sort-Object Name | ForEach-Object {
    $script:copyJobs += [pscustomobject]@{
      Source = $_.FullName
      Destination = Join-Path $DestinationDir $_.Name
    }
  }
}

function Add-TreeJobs {
  param(
    [string]$SourceDir,
    [string]$DestinationDir
  )

  if (-not (Test-Path -LiteralPath $SourceDir -PathType Container)) {
    return
  }

  $base = (Resolve-Path -LiteralPath $SourceDir).ProviderPath
  Get-ChildItem -LiteralPath $base -File -Recurse | Sort-Object FullName | ForEach-Object {
    $relative = $_.FullName.Substring($base.Length).TrimStart("\")
    $script:copyJobs += [pscustomobject]@{
      Source = $_.FullName
      Destination = Join-Path $DestinationDir $relative
    }
  }
}

# templates/ is a project-root overlay. Sync the Go profile: shared and Go rules,
# the review-feedback skill, and the KnowledgeBase skills. AGENTS.md is project-owned.
$rulesSource = Join-Path $templateRoot ".claude\rules"
$rulesTarget = Join-Path $ProjectRoot ".claude\rules"
foreach ($filter in @("01-communication.md", "test-driven-change.md", "knowledge-retrieval.md", "go-*.md")) {
  Add-CopyJobs -SourceDir $rulesSource -Filter $filter -DestinationDir $rulesTarget
}
Add-TreeJobs -SourceDir (Join-Path $templateRoot ".claude\skills\review-feedback") -DestinationDir (Join-Path $ProjectRoot ".claude\skills\review-feedback")
$agentSkillsRoot = Join-Path $templateRoot ".agents\skills"
if (Test-Path -LiteralPath $agentSkillsRoot -PathType Container) {
  Get-ChildItem -LiteralPath $agentSkillsRoot -Directory |
    Where-Object { $_.Name -like "kb-*" -or $_.Name -like "nexus-*" } |
    Sort-Object Name |
    ForEach-Object {
      Add-TreeJobs -SourceDir $_.FullName -DestinationDir (Join-Path $ProjectRoot ".agents\skills\$($_.Name)")
    }
}

$legacyNexusPath = Join-Path $ProjectRoot ".nexus"
$metadataPath = Join-Path $ProjectRoot ".nexus"

Write-Host "Nexus Agents btd template sync plan"
Write-Host "ProjectRoot: $ProjectRoot"
Write-Host ("Mode: " + ($(if ($Apply) { "APPLY" } else { "DRY RUN" })))
Write-Host ""

if (Test-Path -LiteralPath $legacyNexusPath -PathType Container) {
  throw "Legacy .nexus directory found. Preserve or archive its contents before writing the current .nexus project metadata file."
}
foreach ($job in $copyJobs) {
  Write-Host "COPY  $($job.Source) -> $($job.Destination)"
}
Write-Host "WRITE $metadataPath"
Write-Host "ENSURE .gitignore contains .nexus"

if (-not $Apply) {
  Write-Host ""
  Write-Host "Dry run only. Re-run with -Apply to write files."
  exit 0
}

foreach ($job in $copyJobs) {
  New-Item -ItemType Directory -Path (Split-Path -Parent $job.Destination) -Force | Out-Null
  Copy-Item -LiteralPath $job.Source -Destination $job.Destination -Force
}
Write-ProjectLocalMetadata -Root $ProjectRoot
Ensure-GitIgnoreRule -Root $ProjectRoot -Rule ".nexus"

Write-Host ""
Write-Host "OK: synced Nexus templates into btd-game-server without deleting existing files."
