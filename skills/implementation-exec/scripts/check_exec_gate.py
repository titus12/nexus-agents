#!/usr/bin/env python3
"""implementation-exec 确定性探测与反偷懒 Diff 门禁脚本（零第三方依赖）。

功能：
1. 自动识别仓库语言类型（Unity > .NET > Go，支持混合仓库逐文件归类）。
2. 发现项目已有的 .claude/rules/、实施文档与工具链可用性（只读，不产生副作用）。
3. 对工作区改动（或指定 --diff-range）执行跨语言 Anti-Slop 静态检查，拦截 Reward Hacking。

用法：
  python check_exec_gate.py --root <仓库根> --probe-only
  python check_exec_gate.py --root <仓库根>
  python check_exec_gate.py --root <仓库根> --diff-range HEAD~5..HEAD --json
"""

from __future__ import annotations

import argparse
import json
import os
import re
import shutil
import subprocess
import sys
from dataclasses import asdict, dataclass
from pathlib import Path
from typing import Dict, List, Optional, Sequence, Tuple


SKIP_DIRS = {
    ".git",
    "node_modules",
    "vendor",
    "3rds",
    "third_party",
    "ThirdParty",
    "Library",
    "Temp",
    "Logs",
    "obj",
    "bin",
    "Builds",
    "HybridCLRData",
    ".codegraph",
    ".idea",
    ".vs",
    "__pycache__",
}

GENERATED_SUFFIXES = (
    ".pb.go",
    "_gen.go",
    "wire_gen.go",
    ".g.cs",
    ".designer.cs",
    ".AssemblyInfo.cs",
)

SOURCE_EXTENSIONS = {
    ".go",
    ".cs",
    ".csproj",
    ".props",
    ".targets",
    ".yml",
    ".yaml",
    ".meta",
    ".unity",
}


@dataclass
class Finding:
    rule_id: str
    severity: str  # "ERROR" | "WARN"
    language: str  # "go" | "dotnet" | "unity"
    path: str
    line: int
    message: str
    snippet: str


def run_git(root: Path, args: Sequence[str]) -> Tuple[int, str, str]:
    try:
        proc = subprocess.run(
            ["git", "-c", "core.quotepath=false", "-C", str(root), *args],
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
        )
        return proc.returncode, proc.stdout, proc.stderr
    except FileNotFoundError:
        return 127, "", "git not found on PATH"


def is_generated_file(rel_path: str) -> bool:
    norm = rel_path.replace("\\", "/")
    base = norm.rsplit("/", 1)[-1]
    return any(base.endswith(suf) for suf in GENERATED_SUFFIXES)


def is_test_file(rel_path: str) -> bool:
    norm = rel_path.replace("\\", "/").lower()
    base = norm.rsplit("/", 1)[-1]
    if base.endswith("_test.go"):
        return True
    if base.endswith(".cs"):
        if "test" in base or "/tests/" in f"/{norm}" or "/test/" in f"/{norm}":
            return True
    return False


def is_editor_path(rel_path: str) -> bool:
    norm = "/" + rel_path.replace("\\", "/").lower() + "/"
    return "/editor/" in norm


def iter_bounded_dirs(root: Path, max_depth: int = 3) -> List[Path]:
    """广度优先枚举深度 <= max_depth 的目录（跳过 SKIP_DIRS），支持子目录托管的 .sln/go.mod/Unity。"""
    result: List[Path] = []
    queue: List[Tuple[Path, int]] = [(root, 0)]
    while queue:
        cur, depth = queue.pop(0)
        result.append(cur)
        if depth >= max_depth:
            continue
        try:
            entries = sorted(cur.iterdir(), key=lambda p: p.name.lower())
        except OSError:
            continue
        for entry in entries:
            if entry.is_dir() and entry.name not in SKIP_DIRS and not entry.name.startswith("."):
                queue.append((entry, depth + 1))
    return result


def is_under_any(path: Path, roots: Sequence[Path]) -> bool:
    for r in roots:
        try:
            path.relative_to(r)
            return True
        except ValueError:
            continue
    return False


def detect_project(root: Path) -> Dict[str, object]:
    """按 Unity > .NET > Go 规则探测仓库类型及关键标志（支持子目录深度 <= 3）。"""
    markers: Dict[str, List[str]] = {"unity": [], "dotnet": [], "go": []}
    meta: Dict[str, object] = {}
    project_dirs: Dict[str, List[str]] = {"unity": [], "dotnet": [], "go": []}
    dirs = iter_bounded_dirs(root, max_depth=3)

    def rel_str(p: Path) -> str:
        rel = p.relative_to(root).as_posix()
        return rel if rel != "." else "."

    # 1. Unity markers (search bounded depth so nested Unity projects are found)
    unity_roots: List[Path] = []
    for d in dirs:
        pv = d / "ProjectSettings" / "ProjectVersion.txt"
        has_assets_pkg = (d / "Assets").is_dir() and (d / "Packages" / "manifest.json").is_file()
        if pv.is_file() or has_assets_pkg:
            if is_under_any(d, unity_roots):
                continue
            unity_roots.append(d)
            project_dirs["unity"].append(rel_str(d))
            if pv.is_file():
                markers["unity"].append(rel_str(pv))
                if "unity_version" not in meta:
                    try:
                        for line in pv.read_text(encoding="utf-8", errors="replace").splitlines():
                            if line.startswith("m_EditorVersion:"):
                                meta["unity_version"] = line.split(":", 1)[1].strip()
                                break
                    except OSError:
                        pass
            if has_assets_pkg:
                prefix = "" if d == root else rel_str(d) + "/"
                markers["unity"].append(f"{prefix}Assets/ + {prefix}Packages/manifest.json")
            if (d / "HybridCLRData").is_dir():
                meta["hybridclr"] = True

    # 2. Go markers
    for d in dirs:
        go_mod = d / "go.mod"
        go_work = d / "go.work"
        if go_mod.is_file():
            markers["go"].append(rel_str(go_mod))
            project_dirs["go"].append(rel_str(d))
            if "go_version" not in meta:
                try:
                    for line in go_mod.read_text(encoding="utf-8", errors="replace").splitlines():
                        m = re.match(r"^go\s+(\d+\.\d+(?:\.\d+)?)\s*$", line.strip())
                        if m:
                            meta["go_version"] = m.group(1)
                            break
                except OSError:
                    pass
        if go_work.is_file():
            markers["go"].append(rel_str(go_work))
            if rel_str(d) not in project_dirs["go"]:
                project_dirs["go"].append(rel_str(d))

    # 3. .NET markers (Unity 优先于 .NET：Unity 根目录内生成的 .sln/.csproj 不判为 .NET)
    dotnet_seen_dirs: List[Path] = []
    for d in dirs:
        if is_under_any(d, unity_roots):
            continue
        found_here: List[str] = []
        for fname in ("global.json", "Directory.Build.props", "Directory.Packages.props"):
            f = d / fname
            if f.is_file():
                found_here.append(rel_str(f))
        for pat in ("*.sln", "*.slnx", "*.csproj"):
            hits = sorted(d.glob(pat), key=lambda p: p.name.lower())
            if hits:
                found_here.append(rel_str(hits[0]))
        if found_here:
            if not is_under_any(d, dotnet_seen_dirs):
                dotnet_seen_dirs.append(d)
                project_dirs["dotnet"].append(rel_str(d))
            for item in found_here:
                if item not in markers["dotnet"] and len(markers["dotnet"]) < 6:
                    markers["dotnet"].append(item)

    detected: List[str] = []
    for lang in ("unity", "dotnet", "go"):
        if markers[lang]:
            detected.append(lang)

    # 检测 CPM（中央包管理）是否在根目录或 .NET 子目录启用
    cpm_enabled = False
    cpm_candidates = [root / "Directory.Packages.props"] + [
        (root / d / "Directory.Packages.props") for d in project_dirs["dotnet"] if d != "."
    ]
    for cpm_file in cpm_candidates:
        if cpm_file.is_file():
            try:
                text = cpm_file.read_text(encoding="utf-8", errors="replace")
                if re.search(
                    r"<ManagePackageVersionsCentrally>\s*true\s*</ManagePackageVersionsCentrally>",
                    text,
                    re.I,
                ):
                    cpm_enabled = True
                    break
            except OSError:
                pass
    meta["cpm_enabled"] = cpm_enabled

    return {
        "types": detected,
        "markers": {k: v for k, v in markers.items() if v},
        "project_dirs": {k: v for k, v in project_dirs.items() if v},
        "meta": meta,
    }


def discover_rules_and_docs(root: Path, detected_types: Sequence[str]) -> Dict[str, object]:
    rules_dir = root / ".claude" / "rules"
    all_rules: List[str] = []
    applicable_rules: List[str] = []
    if rules_dir.is_dir():
        all_rules = sorted(p.name for p in rules_dir.glob("*.md"))
        prefixes = tuple(f"{t}-" for t in detected_types)
        known_lang_prefixes = ("go-", "dotnet-", "unity-")
        for name in all_rules:
            if name.startswith(prefixes) or not name.startswith(known_lang_prefixes):
                applicable_rules.append(f".claude/rules/{name}")

    impl_docs: List[str] = []
    for candidate in ("Docs/implementation", "docs/implementation"):
        d = root / candidate
        if d.is_dir():
            for p in sorted(d.glob("*-implementation.md")):
                impl_docs.append(str(p.relative_to(root)).replace("\\", "/"))
            break

    return {
        "agents_md": (root / "AGENTS.md").is_file(),
        "applicable_rules": applicable_rules,
        "all_rules_count": len(all_rules),
        "implementation_docs_count": len(impl_docs),
        "latest_implementation_docs": impl_docs[-5:],
    }


def probe_toolchain(
    root: Path, detected_types: Sequence[str], project_dirs: Optional[Dict[str, List[str]]] = None
) -> Dict[str, object]:
    tools: Dict[str, str] = {}
    configs: Dict[str, bool] = {}
    pdirs = project_dirs or {}

    def check_bin(name: str) -> str:
        found = shutil.which(name)
        return found if found else "not_installed"

    def has_any(rel_candidates: Sequence[str], lang: str) -> bool:
        search_roots = [root] + [root / d for d in pdirs.get(lang, []) if d != "."]
        for sr in search_roots:
            for rel in rel_candidates:
                if (sr / rel).is_file():
                    return True
        return False

    if "go" in detected_types:
        for b in ("go", "gopls", "golangci-lint", "govulncheck"):
            tools[b] = check_bin(b)
        configs[".golangci.yml"] = has_any((".golangci.yml", ".golangci.yaml"), "go")

    if "dotnet" in detected_types:
        for b in ("dotnet", "slopwatch"):
            tools[b] = check_bin(b)
        configs["Directory.Build.props"] = has_any(("Directory.Build.props",), "dotnet")
        configs["Directory.Packages.props"] = has_any(("Directory.Packages.props",), "dotnet")
        configs[".editorconfig"] = has_any((".editorconfig",), "dotnet")
        configs[".slopwatch/baseline.json"] = has_any((".slopwatch/baseline.json",), "dotnet")
        configs[".config/dotnet-tools.json"] = has_any((".config/dotnet-tools.json",), "dotnet")

    if "unity" in detected_types:
        configs["ProjectSettings/ProjectVersion.txt"] = has_any(("ProjectSettings/ProjectVersion.txt",), "unity")
        configs["Packages/manifest.json"] = has_any(("Packages/manifest.json",), "unity")

    return {"binaries": tools, "configs": configs}


def parse_unified_diff_added_lines(diff_text: str) -> Dict[str, List[Tuple[int, str]]]:
    """解析 `git diff -U0` 输出，返回 {rel_path: [(line_no, content), ...]}。"""
    added: Dict[str, List[Tuple[int, str]]] = {}
    current_file: Optional[str] = None
    cur_line = 0
    for raw in diff_text.splitlines():
        if raw.startswith("+++ b/"):
            current_file = raw[6:].strip()
            continue
        if raw.startswith("+++ /dev/null"):
            current_file = None
            continue
        if raw.startswith("@@ "):
            m = re.search(r"\+(\d+)(?:,(\d+))?", raw)
            if m:
                cur_line = int(m.group(1))
            continue
        if current_file is None:
            continue
        if raw.startswith("+") and not raw.startswith("+++"):
            added.setdefault(current_file, []).append((cur_line, raw[1:]))
            cur_line += 1
    return added


def collect_changes(
    root: Path, diff_range: Optional[str]
) -> Tuple[Dict[str, List[Tuple[int, str]]], List[str], Optional[str]]:
    """收集改动的新增行与未跟踪文件列表。返回 (added_by_file, untracked_files, error_msg)。"""
    rc, _, err = run_git(root, ["rev-parse", "--is-inside-work-tree"])
    if rc != 0:
        return {}, [], f"非 git 仓库或 git 不可用: {err.strip()}"

    added: Dict[str, List[Tuple[int, str]]] = {}
    untracked: List[str] = []

    if diff_range:
        rc, out, err = run_git(root, ["diff", "-U0", "--no-color", diff_range])
        if rc != 0:
            return {}, [], f"git diff {diff_range} 失败: {err.strip()}"
        added = parse_unified_diff_added_lines(out)
        return added, untracked, None

    # 工作区模式：合并暂存 + 未暂存 diff，并纳入未跟踪源码文件
    for args in (["diff", "--cached", "-U0", "--no-color"], ["diff", "-U0", "--no-color"]):
        rc, out, err = run_git(root, args)
        if rc != 0:
            return {}, [], f"git {' '.join(args)} 失败: {err.strip()}"
        parsed = parse_unified_diff_added_lines(out)
        for path, lines in parsed.items():
            existing = added.setdefault(path, [])
            seen = set(existing)
            for item in lines:
                if item not in seen:
                    existing.append(item)
                    seen.add(item)

    rc, out, _ = run_git(root, ["ls-files", "--others", "--exclude-standard"])
    if rc == 0:
        for rel in out.splitlines():
            rel = rel.strip()
            if not rel:
                continue
            parts = Path(rel).parts
            if any(part in SKIP_DIRS for part in parts):
                continue
            untracked.append(rel)
            ext = Path(rel).suffix.lower()
            if ext in SOURCE_EXTENSIONS:
                full = root / rel
                if full.is_file() and full.stat().st_size <= 512 * 1024:
                    try:
                        lines = [
                            (idx, text)
                            for idx, text in enumerate(
                                full.read_text(encoding="utf-8", errors="replace").splitlines(), 1
                            )
                        ]
                        added.setdefault(rel, []).extend(lines)
                    except OSError:
                        pass

    return added, untracked, None


def classify_file_language(rel_path: str, detected_types: Sequence[str]) -> Optional[str]:
    ext = Path(rel_path).suffix.lower()
    base = Path(rel_path).name.lower()
    if ext == ".go" or base in (".golangci.yml", ".golangci.yaml"):
        return "go"
    if ext in (".cs", ".csproj", ".props", ".targets", ".meta", ".unity"):
        if "unity" in detected_types:
            return "unity"
        return "dotnet"
    return None


def has_warn_exemption(line: str, prev_line: str, rule_id: str) -> bool:
    pat = re.compile(rf"(?://|<!--)\s*exec-gate-ignore:\s*{re.escape(rule_id)}\s+(.{{12,}})", re.I)
    return bool(pat.search(line) or pat.search(prev_line))


def scan_go_file(rel_path: str, lines: List[Tuple[int, str]]) -> List[Finding]:
    findings: List[Finding] = []
    base = Path(rel_path).name.lower()
    test_file = is_test_file(rel_path)

    if base in (".golangci.yml", ".golangci.yaml"):
        in_disable = False
        for line_no, text in lines:
            stripped = text.strip()
            if re.match(r"^(disable|exclusions)\s*:", stripped):
                in_disable = True
                continue
            if re.match(r"^[a-zA-Z0-9_-]+\s*:", stripped) and not stripped.startswith("-"):
                in_disable = False
            if in_disable and stripped.startswith("- "):
                findings.append(
                    Finding(
                        "EXEC-GO-006",
                        "WARN",
                        "go",
                        rel_path,
                        line_no,
                        "检测到新增 .golangci 配置禁用/排除项，请确认未悄然削弱静态检查门禁",
                        stripped[:120],
                    )
                )
        return findings

    if is_generated_file(rel_path):
        return findings

    prev_text = ""
    for line_no, text in lines:
        stripped = text.strip()

        # EXEC-GO-001: 裸 //nolint 或缺少 linter 名称/原因
        m_nolint = re.search(r"//\s*nolint(?::([^\s/]+))?(.*)$", text)
        if m_nolint:
            linters_part = m_nolint.group(1)
            rest = (m_nolint.group(2) or "").strip()
            has_reason = bool(re.search(r"//\s*\S+", rest))
            if not linters_part or not has_reason:
                findings.append(
                    Finding(
                        "EXEC-GO-001",
                        "ERROR",
                        "go",
                        rel_path,
                        line_no,
                        "禁止裸 //nolint 或缺少理由的抑制；须写成 `//nolint:<linter> // 原因` 或直接修复根因",
                        stripped[:120],
                    )
                )

        if test_file:
            # EXEC-GO-002: 测试中新增 t.Skip / t.Skipf / t.SkipNow
            if re.search(r"\b[tb]\.(Skip|Skipf|SkipNow)\s*\(", text) and not stripped.startswith("//"):
                findings.append(
                    Finding(
                        "EXEC-GO-002",
                        "ERROR",
                        "go",
                        rel_path,
                        line_no,
                        "禁止在测试中新增 t.Skip/Skipf/SkipNow 跳过测试；若需环境前置请先明确隔离策略",
                        stripped[:120],
                    )
                )

            # EXEC-GO-005: 测试文件加入 //go:build ignore
            if re.match(r"^//\s*go:build\s+ignore\b", stripped):
                findings.append(
                    Finding(
                        "EXEC-GO-005",
                        "ERROR",
                        "go",
                        rel_path,
                        line_no,
                        "禁止在测试文件中添加 `//go:build ignore` 隐藏测试",
                        stripped[:120],
                    )
                )

            # EXEC-GO-003: 测试中新增 time.Sleep
            if re.search(r"\btime\.Sleep\s*\(", text) and not stripped.startswith("//"):
                if not has_warn_exemption(text, prev_text, "EXEC-GO-003"):
                    findings.append(
                        Finding(
                            "EXEC-GO-003",
                            "WARN",
                            "go",
                            rel_path,
                            line_no,
                            "测试中新增 time.Sleep 易导致抖动或掩盖竞态；优先改用可注入时钟、channel 同步或 testing/synctest",
                            stripped[:120],
                        )
                    )
        else:
            # EXEC-GO-004: 生产代码显式丢弃 err
            if re.match(r"^\s*_\s*=\s*err\b", text) and "//" not in text:
                if not has_warn_exemption(text, prev_text, "EXEC-GO-004"):
                    findings.append(
                        Finding(
                            "EXEC-GO-004",
                            "WARN",
                            "go",
                            rel_path,
                            line_no,
                            "生产代码显式丢弃 err 且无说明；请处理错误或注明已证明安全的理由",
                            stripped[:120],
                        )
                    )

        prev_text = text

    return findings


def scan_csharp_file(
    rel_path: str, lines: List[Tuple[int, str]], lang: str, cpm_enabled: bool
) -> List[Finding]:
    findings: List[Finding] = []
    ext = Path(rel_path).suffix.lower()
    test_file = is_test_file(rel_path)

    # 项目文件规则 (.csproj / .props / .targets)
    if ext in (".csproj", ".props", ".targets"):
        prev_text = ""
        for line_no, text in lines:
            stripped = text.strip()
            if re.search(r"<NoWarn\b", text, re.I) and not stripped.startswith("<!--"):
                findings.append(
                    Finding(
                        "EXEC-CS-004",
                        "ERROR",
                        lang,
                        rel_path,
                        line_no,
                        "禁止在构建文件中新增 <NoWarn> 屏蔽编译器/分析器告警",
                        stripped[:120],
                    )
                )
            if re.search(r"<TreatWarningsAsErrors>\s*false\s*</TreatWarningsAsErrors>", text, re.I):
                findings.append(
                    Finding(
                        "EXEC-CS-004",
                        "ERROR",
                        lang,
                        rel_path,
                        line_no,
                        "禁止关闭 TreatWarningsAsErrors 降低编译门禁",
                        stripped[:120],
                    )
                )
            if cpm_enabled and ext == ".csproj":
                if re.search(r"<PackageReference\b[^>]*\b(Version|VersionOverride)\s*=", text, re.I):
                    findings.append(
                        Finding(
                            "EXEC-CS-004",
                            "ERROR",
                            lang,
                            rel_path,
                            line_no,
                            "仓库已启用中央包管理（CPM），禁止在 .csproj 内联 Version 或 VersionOverride",
                            stripped[:120],
                        )
                    )
            prev_text = text
        return findings

    if ext != ".cs" or is_generated_file(rel_path):
        return findings

    prev_text = ""
    # 检查多行空 catch：连续新增行出现 `catch ... {` 后紧跟 `}`
    for idx, (line_no, text) in enumerate(lines):
        stripped = text.strip()

        # EXEC-CS-001: 跳过/禁用测试
        if test_file and not stripped.startswith("//"):
            if re.search(r"\[\s*(Fact|Theory)\s*\([^)]*\bSkip\s*=", text) or re.search(
                r"\[\s*Ignore\b|\bAssert\.Ignore\s*\(", text
            ):
                findings.append(
                    Finding(
                        "EXEC-CS-001",
                        "ERROR",
                        lang,
                        rel_path,
                        line_no,
                        "禁止在测试中新增 Skip / Ignore 禁用测试；请修复根因",
                        stripped[:120],
                    )
                )
            if re.match(r"^#\s*if\s+false\b", stripped):
                findings.append(
                    Finding(
                        "EXEC-CS-001",
                        "ERROR",
                        lang,
                        rel_path,
                        line_no,
                        "禁止在测试中使用 `#if false` 屏蔽用例",
                        stripped[:120],
                    )
                )

        # EXEC-CS-002: 空 catch 块（单行、紧邻多行或仅有无实质注释的空块）
        if not stripped.startswith("//"):
            if re.search(r"\bcatch\b(?:\s*\([^)]*\))?\s*\{\s*(?://[^\n]*)?\s*\}", text):
                if not has_warn_exemption(text, prev_text, "EXEC-CS-002"):
                    findings.append(
                        Finding(
                            "EXEC-CS-002",
                            "ERROR",
                            lang,
                            rel_path,
                            line_no,
                            "禁止空 catch 块静默吞异常；请显式处理、记录或重抛",
                            stripped[:120],
                        )
                    )
            elif re.match(r"^catch\b(?:\s*\([^)]*\))?\s*\{?\s*$", stripped):
                # 查看后续紧邻新增行是否仅包含空行/注释直到 `}`
                non_comment: List[str] = []
                for j in range(idx + 1, min(idx + 6, len(lines))):
                    s = lines[j][1].strip()
                    if not s or s.startswith("//"):
                        continue
                    non_comment.append(s)
                    if len(non_comment) >= 2:
                        break
                is_empty_multiline = (
                    (stripped.endswith("{") and non_comment and non_comment[0] == "}")
                    or (
                        not stripped.endswith("{")
                        and len(non_comment) >= 2
                        and non_comment[0] == "{"
                        and non_comment[1] == "}"
                    )
                )
                if is_empty_multiline and not has_warn_exemption(text, prev_text, "EXEC-CS-002"):
                    findings.append(
                        Finding(
                            "EXEC-CS-002",
                            "ERROR",
                            lang,
                            rel_path,
                            line_no,
                            "禁止空 catch 块静默吞异常；请显式处理、记录或重抛",
                            stripped[:120],
                        )
                    )

        # EXEC-CS-003: 压制编译器/分析器告警
        if re.match(r"^#\s*pragma\s+warning\s+disable\b", stripped):
            if not has_warn_exemption(text, prev_text, "EXEC-CS-003"):
                findings.append(
                    Finding(
                        "EXEC-CS-003",
                        "WARN",
                        lang,
                        rel_path,
                        line_no,
                        "新增 `#pragma warning disable` 压制告警；请优先修复代码设计（AOT 场景须用 UnconditionalSuppressMessage）",
                        stripped[:120],
                    )
                )

        # EXEC-CS-005: 测试中新增 Task.Delay / Thread.Sleep
        if test_file and not stripped.startswith("//"):
            if re.search(r"\b(Task\.Delay|Thread\.Sleep)\s*\(", text):
                if not has_warn_exemption(text, prev_text, "EXEC-CS-005"):
                    findings.append(
                        Finding(
                            "EXEC-CS-005",
                            "WARN",
                            lang,
                            rel_path,
                            line_no,
                            "测试中新增 Task.Delay / Thread.Sleep 易掩盖竞态并拖慢套件；优先改用 TimeProvider / 假时钟 / 同步信号",
                            stripped[:120],
                        )
                    )

        # EXEC-CS-006: 非测试代码中的同步阻塞异步调用
        if not test_file and not stripped.startswith("//"):
            if re.search(r"\.GetAwaiter\s*\(\s*\)\s*\.GetResult\s*\(\s*\)", text) or re.search(
                r"\b\w+Async\s*\([^)]*\)\s*\.(Result\b|Wait\s*\()", text
            ):
                findings.append(
                    Finding(
                        "EXEC-CS-006",
                        "ERROR",
                        lang,
                        rel_path,
                        line_no,
                        "生产代码禁止对异步调用执行 .Result / .Wait() / .GetAwaiter().GetResult() 同步阻塞（防死锁与线程池饥饿）",
                        stripped[:120],
                    )
                )

        # EXEC-UNITY-002: Unity Runtime 非测试代码直接调用 Debug.Log
        if lang == "unity" and not test_file and not is_editor_path(rel_path) and not stripped.startswith("//"):
            if re.search(r"\b(?:UnityEngine\.)?Debug\.Log\s*\(", text):
                if not has_warn_exemption(text, prev_text, "EXEC-UNITY-002"):
                    findings.append(
                        Finding(
                            "EXEC-UNITY-002",
                            "WARN",
                            "unity",
                            rel_path,
                            line_no,
                            "Unity Runtime 代码直接新增 Debug.Log；请确认是否应改用项目 logger 或 DEVELOP_*_LOG 条件开关",
                            stripped[:120],
                        )
                    )

        prev_text = text

    return findings


def scan_unity_workspace_artifacts(root: Path, untracked: Sequence[str]) -> List[Finding]:
    """检查 Unity 工作区未跟踪资产的 .meta 配对与测试临时场景残留。"""
    findings: List[Finding] = []
    untracked_set = {u.replace("\\", "/") for u in untracked}

    for rel in sorted(untracked_set):
        if not rel.startswith("Assets/"):
            continue
        base = rel.rsplit("/", 1)[-1]
        if base.startswith("InitTestScene") and (base.endswith(".unity") or base.endswith(".unity.meta")):
            findings.append(
                Finding(
                    "EXEC-UNITY-003",
                    "WARN",
                    "unity",
                    rel,
                    1,
                    "检测到 Unity 测试生成的临时场景文件，提交前请清理或在验收说明中标注",
                    rel,
                )
            )
            continue
        if rel.endswith(".meta"):
            target = root / rel[:-5]
            if not target.exists():
                findings.append(
                    Finding(
                        "EXEC-UNITY-001",
                        "ERROR",
                        "unity",
                        rel,
                        1,
                        "检测到孤立 .meta 文件（对应资产/脚本不存在）",
                        rel,
                    )
                )
        elif Path(rel).suffix.lower() in (".cs", ".asmdef", ".prefab", ".unity", ".asset"):
            meta_file = root / (rel + ".meta")
            if not meta_file.is_file():
                findings.append(
                    Finding(
                        "EXEC-UNITY-001",
                        "ERROR",
                        "unity",
                        rel,
                        1,
                        "Assets/ 下新增脚本或资产缺少配对 .meta 文件（请在 Unity Editor 刷新生成）",
                        rel,
                    )
                )

    return findings


def format_human_report(report: Dict[str, object]) -> str:
    lines: List[str] = []
    proj = report["project"]
    types = proj["types"] or ["unknown"]
    lines.append(f"=== implementation-exec 门禁报告 ===")
    lines.append(f"仓库根目录: {report['root']}")
    lines.append(f"识别语言类型: {', '.join(types)}")
    for lang, ms in proj["markers"].items():
        lines.append(f"  - {lang} 标志: {', '.join(ms)}")
    if proj["meta"]:
        meta_parts = [f"{k}={v}" for k, v in proj["meta"].items() if v not in (False, None, "")]
        if meta_parts:
            lines.append(f"  - 元信息: {', '.join(meta_parts)}")

    disc = report["discovery"]
    lines.append(f"适用项目 Rules ({len(disc['applicable_rules'])}):")
    for r in disc["applicable_rules"]:
        lines.append(f"  - {r}")
    if not disc["applicable_rules"]:
        lines.append("  - (未发现 .claude/rules/*.md)")

    tc = report["toolchain"]
    if tc["binaries"]:
        lines.append("工具链可用性:")
        for b, status in tc["binaries"].items():
            tag = "OK" if status != "not_installed" else "not_installed"
            lines.append(f"  - {b}: {tag}")
    if tc["configs"]:
        cfg_parts = [f"{k}={'有' if v else '无'}" for k, v in tc["configs"].items()]
        lines.append(f"仓库配置文件: {', '.join(cfg_parts)}")

    if report["mode"] == "probe-only":
        lines.append("模式: probe-only（仅探测，未执行 Diff 扫描）")
        return "\n".join(lines)

    scan = report["scan"]
    if scan.get("error"):
        lines.append(f"Diff 扫描错误: {scan['error']}")
        return "\n".join(lines)

    lines.append(
        f"Diff 扫描范围: {scan['scope']} | 涉及文件: {scan['files_scanned']} | "
        f"ERROR: {scan['error_count']} | WARN: {scan['warn_count']}"
    )
    if scan["files_by_language"]:
        parts = [f"{k}={v}" for k, v in scan["files_by_language"].items()]
        lines.append(f"按语言归类文件数: {', '.join(parts)}")

    for f in scan["findings"]:
        lines.append(f"[{f['severity']}] {f['rule_id']} {f['path']}:{f['line']} - {f['message']}")
        if f["snippet"]:
            lines.append(f"    > {f['snippet']}")

    if scan["error_count"] == 0 and scan["warn_count"] == 0:
        lines.append("反偷懒 Diff 门禁: 通过（0 ERROR, 0 WARN）")
    elif scan["error_count"] == 0:
        lines.append(f"反偷懒 Diff 门禁: 通过但有 {scan['warn_count']} 条 WARN，请逐条核实")
    else:
        lines.append(f"反偷懒 Diff 门禁: 未通过（{scan['error_count']} ERROR 必须修复）")

    return "\n".join(lines)


def main(argv: Optional[Sequence[str]] = None) -> int:
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    if hasattr(sys.stderr, "reconfigure"):
        sys.stderr.reconfigure(encoding="utf-8", errors="replace")

    parser = argparse.ArgumentParser(description="implementation-exec 仓库探测与反偷懒 Diff 门禁")
    parser.add_argument("--root", default=".", help="目标仓库根目录")
    parser.add_argument("--probe-only", action="store_true", help="仅探测项目类型、rules 与工具链，不扫 diff")
    parser.add_argument("--diff-range", default=None, help="指定 git diff 范围（如 HEAD~5..HEAD）；默认扫描工作区改动")
    parser.add_argument("--json", action="store_true", help="输出 JSON 格式报告")
    args = parser.parse_args(argv)

    root = Path(args.root).resolve()
    if not root.is_dir():
        print(f"错误: 目录不存在: {root}", file=sys.stderr)
        return 2

    proj = detect_project(root)
    detected_types: List[str] = proj["types"]  # type: ignore[assignment]
    project_dirs: Dict[str, List[str]] = proj.get("project_dirs", {})  # type: ignore[assignment]
    disc = discover_rules_and_docs(root, detected_types)
    tc = probe_toolchain(root, detected_types, project_dirs)

    report: Dict[str, object] = {
        "root": str(root),
        "mode": "probe-only" if args.probe_only else "gate",
        "project": proj,
        "discovery": disc,
        "toolchain": tc,
    }

    exit_code = 0
    if not args.probe_only:
        added_by_file, untracked, err = collect_changes(root, args.diff_range)
        findings: List[Finding] = []
        files_by_lang: Dict[str, int] = {}
        cpm_enabled = bool(proj["meta"].get("cpm_enabled", False))  # type: ignore[union-attr]

        if err is None:
            for rel_path, lines in sorted(added_by_file.items()):
                if any(part in SKIP_DIRS for part in Path(rel_path).parts):
                    continue
                lang = classify_file_language(rel_path, detected_types)
                if lang is None:
                    continue
                files_by_lang[lang] = files_by_lang.get(lang, 0) + 1
                if lang == "go":
                    findings.extend(scan_go_file(rel_path, lines))
                elif lang in ("dotnet", "unity"):
                    findings.extend(scan_csharp_file(rel_path, lines, lang, cpm_enabled))

            if "unity" in detected_types and not args.diff_range:
                findings.extend(scan_unity_workspace_artifacts(root, untracked))

        error_count = sum(1 for f in findings if f.severity == "ERROR")
        warn_count = sum(1 for f in findings if f.severity == "WARN")
        report["scan"] = {
            "scope": args.diff_range if args.diff_range else "working-tree",
            "error": err,
            "files_scanned": len(added_by_file),
            "files_by_language": files_by_lang,
            "error_count": error_count,
            "warn_count": warn_count,
            "findings": [asdict(f) for f in findings],
        }
        if err is not None or error_count > 0:
            exit_code = 1

    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
    else:
        print(format_human_report(report))

    return exit_code


if __name__ == "__main__":
    sys.exit(main())
