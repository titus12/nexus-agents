#!/usr/bin/env python3
"""implementation-review 只读范围盘点与工作区完整性核对脚本（零第三方依赖）。

功能：
1. 按 Unity > .NET > Go 自动识别仓库语言（支持深度 <= 3 的子目录托管项目）。
2. 盘点工作区改动或 --diff-range 改动文件，按语言归类并标记高风险类别（契约/构建/资产/并发线索）。
3. 给出快速路径 vs 完整计划及是否建议并发的客观参考，同时列出应优先读取的 .claude/rules/。
4. 支持 --snapshot / --verify-snapshot，在并发只读审查前后核对工作区未被意外写入。
"""

from __future__ import annotations

import argparse
import hashlib
import json
import subprocess
import sys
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

ASSET_EXTS = {".prefab", ".unity", ".meta", ".asset", ".asmdef", ".mat", ".controller"}
BUILD_OR_CONTRACT_NAMES = {
    "go.mod",
    "go.sum",
    "go.work",
    "global.json",
    "directory.build.props",
    "directory.packages.props",
    "packages.lock.json",
    "manifest.json",
}


def run_git(root: Path, args: Sequence[str]) -> Tuple[int, str, str]:
    try:
        p = subprocess.run(
            ["git", "-c", "core.quotepath=false", "-C", str(root), *args],
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
        )
        return p.returncode, p.stdout, p.stderr
    except FileNotFoundError:
        return 127, "", "git not found"


def iter_bounded_dirs(root: Path, max_depth: int = 3) -> List[Path]:
    out: List[Path] = []
    queue: List[Tuple[Path, int]] = [(root, 0)]
    while queue:
        cur, depth = queue.pop(0)
        out.append(cur)
        if depth >= max_depth:
            continue
        try:
            entries = sorted(cur.iterdir(), key=lambda p: p.name.lower())
        except OSError:
            continue
        for entry in entries:
            if entry.is_dir() and entry.name not in SKIP_DIRS and not entry.name.startswith("."):
                queue.append((entry, depth + 1))
    return out


def is_under_any(path: Path, roots: Sequence[Path]) -> bool:
    for r in roots:
        try:
            path.relative_to(r)
            return True
        except ValueError:
            continue
    return False


def detect_languages(root: Path) -> Dict[str, object]:
    markers: Dict[str, List[str]] = {"unity": [], "dotnet": [], "go": []}
    unity_roots: List[Path] = []
    dirs = iter_bounded_dirs(root, max_depth=3)

    def rel_str(p: Path) -> str:
        r = p.relative_to(root).as_posix()
        return r if r != "." else "."

    for d in dirs:
        pv = d / "ProjectSettings" / "ProjectVersion.txt"
        ap = (d / "Assets").is_dir() and (d / "Packages" / "manifest.json").is_file()
        if pv.is_file() or ap:
            if is_under_any(d, unity_roots):
                continue
            unity_roots.append(d)
            if pv.is_file():
                markers["unity"].append(rel_str(pv))
            if ap:
                prefix = "" if d == root else rel_str(d) + "/"
                markers["unity"].append(f"{prefix}Assets/ + {prefix}Packages/manifest.json")

    for d in dirs:
        for f in ("go.mod", "go.work"):
            if (d / f).is_file():
                markers["go"].append(rel_str(d / f))

    for d in dirs:
        if is_under_any(d, unity_roots):
            continue
        for f in ("global.json", "Directory.Build.props", "Directory.Packages.props"):
            if (d / f).is_file() and len(markers["dotnet"]) < 6:
                markers["dotnet"].append(rel_str(d / f))
        for pat in ("*.sln", "*.slnx", "*.csproj"):
            hits = sorted(d.glob(pat), key=lambda p: p.name.lower())
            if hits and len(markers["dotnet"]) < 6:
                markers["dotnet"].append(rel_str(hits[0]))

    types = [k for k in ("unity", "dotnet", "go") if markers[k]]
    return {"types": types, "markers": {k: v for k, v in markers.items() if v}}


def discover_rules(root: Path, types: Sequence[str]) -> List[str]:
    rules_dir = root / ".claude" / "rules"
    if not rules_dir.is_dir():
        return []
    prefixes = tuple(f"{t}-" for t in types)
    known = ("go-", "dotnet-", "unity-")
    out: List[str] = []
    for p in sorted(rules_dir.glob("*.md")):
        if p.name.startswith(prefixes) or not p.name.startswith(known):
            out.append(f".claude/rules/{p.name}")
    return out


def list_changed_files(root: Path, diff_range: Optional[str]) -> Tuple[List[str], Optional[str]]:
    rc, _, err = run_git(root, ["rev-parse", "--is-inside-work-tree"])
    if rc != 0:
        return [], f"非 git 仓库或 git 不可用: {err.strip()}"

    files: List[str] = []
    seen = set()

    def add_lines(raw: str) -> None:
        for line in raw.splitlines():
            p = line.strip()
            if p and p not in seen and not any(part in SKIP_DIRS for part in Path(p).parts):
                files.append(p)
                seen.add(p)

    if diff_range:
        rc, out, err = run_git(root, ["diff", "--name-only", diff_range])
        if rc != 0:
            return [], f"git diff --name-only {diff_range} 失败: {err.strip()}"
        add_lines(out)
        return sorted(files), None

    for args in (
        ["diff", "--cached", "--name-only"],
        ["diff", "--name-only"],
        ["ls-files", "--others", "--exclude-standard"],
    ):
        rc, out, err = run_git(root, args)
        if rc != 0:
            return [], f"git {' '.join(args)} 失败: {err.strip()}"
        add_lines(out)
    return sorted(files), None


def classify_changed(files: Sequence[str], types: Sequence[str]) -> Dict[str, List[str]]:
    buckets: Dict[str, List[str]] = {"unity": [], "dotnet": [], "go": [], "other": []}
    for rel in files:
        ext = Path(rel).suffix.lower()
        if ext == ".go" or Path(rel).name.lower() in ("go.mod", "go.sum", "go.work"):
            buckets["go"].append(rel)
        elif ext in (".cs", ".csproj", ".sln", ".slnx", ".props", ".targets") or ext in ASSET_EXTS:
            if "unity" in types:
                buckets["unity"].append(rel)
            else:
                buckets["dotnet"].append(rel)
        else:
            buckets["other"].append(rel)
    return {k: v for k, v in buckets.items() if v}


def compute_workspace_snapshot(root: Path, ignore_path: Optional[Path] = None) -> Dict[str, str]:
    rc1, status_out, _ = run_git(root, ["status", "--porcelain=v1", "--untracked-files=all"])
    rc2, diff_stat, _ = run_git(root, ["diff", "--stat"])
    rc3, head_out, _ = run_git(root, ["rev-parse", "HEAD"])
    ignore_rel: Optional[str] = None
    if ignore_path is not None:
        try:
            ignore_rel = ignore_path.resolve().relative_to(root.resolve()).as_posix()
        except ValueError:
            ignore_rel = None
    filtered_lines: List[str] = []
    for ln in status_out.splitlines():
        if not ln.strip():
            continue
        if ignore_rel and ln[3:].strip().replace("\\", "/") == ignore_rel:
            continue
        filtered_lines.append(ln)
    filtered_status = "\n".join(filtered_lines)
    payload = f"HEAD={head_out.strip()}\nSTATUS:\n{filtered_status}\nDIFFSTAT:\n{diff_stat}"
    digest = hashlib.sha256(payload.encode("utf-8")).hexdigest()
    return {
        "head": head_out.strip() if rc3 == 0 else "",
        "status_ok": str(rc1 == 0 and rc2 == 0),
        "digest": digest,
        "status_lines": str(len(filtered_lines)),
    }


def main(argv: Optional[Sequence[str]] = None) -> int:
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    if hasattr(sys.stderr, "reconfigure"):
        sys.stderr.reconfigure(encoding="utf-8", errors="replace")

    parser = argparse.ArgumentParser(description="implementation-review 只读范围盘点与快照校验")
    parser.add_argument("--root", default=".", help="仓库根目录")
    parser.add_argument("--diff-range", default=None, help="git diff 区间，如 HEAD~3..HEAD")
    parser.add_argument("--snapshot", default=None, help="保存当前工作区只读状态快照到 JSON 文件")
    parser.add_argument("--verify-snapshot", default=None, help="与之前保存的工作区快照比对，确认只读未漂移")
    parser.add_argument("--json", action="store_true", help="输出 JSON 格式")
    args = parser.parse_args(argv)

    root = Path(args.root).resolve()
    if not root.is_dir():
        print(f"错误: 目录不存在: {root}", file=sys.stderr)
        return 2

    if args.snapshot:
        snap_path = Path(args.snapshot)
        snap = compute_workspace_snapshot(root, ignore_path=snap_path)
        snap_path.write_text(json.dumps(snap, indent=2) + "\n", encoding="utf-8")
        print(f"已保存工作区快照: digest={snap['digest'][:12]} status_lines={snap['status_lines']}")
        return 0

    if args.verify_snapshot:
        snap_path = Path(args.verify_snapshot)
        before = json.loads(snap_path.read_text(encoding="utf-8"))
        after = compute_workspace_snapshot(root, ignore_path=snap_path)
        unchanged = before.get("digest") == after.get("digest")
        if args.json:
            print(json.dumps({"unchanged": unchanged, "before": before, "after": after}, indent=2))
        else:
            if unchanged:
                print(f"工作区只读核对通过: digest={after['digest'][:12]}（未发生变化）")
            else:
                print(
                    f"[ERROR] 工作区在审查期间发生变化: before={before.get('digest', '')[:12]} "
                    f"after={after['digest'][:12]}"
                )
        return 0 if unchanged else 1

    lang_info = detect_languages(root)
    types: List[str] = lang_info["types"]  # type: ignore[assignment]
    rules = discover_rules(root, types)
    files, err = list_changed_files(root, args.diff_range)
    if err:
        print(f"错误: {err}", file=sys.stderr)
        return 1

    grouped = classify_changed(files, types)
    risk_flags: List[str] = []
    if any(Path(f).suffix.lower() in ASSET_EXTS for f in files):
        risk_flags.append("asset_or_meta_change")
    if any(Path(f).name.lower() in BUILD_OR_CONTRACT_NAMES or Path(f).suffix.lower() in (".proto", ".csproj", ".props") for f in files):
        risk_flags.append("build_or_contract_change")

    fast_path = len(files) <= 5 and not risk_flags
    recommend_parallel = len(files) > 15

    report = {
        "root": str(root),
        "scope": args.diff_range if args.diff_range else "working-tree",
        "languages": lang_info,
        "applicable_rules": rules,
        "total_changed_files": len(files),
        "files_by_language": grouped,
        "risk_flags": risk_flags,
        "recommended_plan": "fast-path" if fast_path else ("full-suggest-parallel" if recommend_parallel else "full-linear"),
    }

    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
    else:
        print("=== implementation-review 范围盘点 ===")
        print(f"仓库: {root} | 范围: {report['scope']}")
        print(f"识别类型: {', '.join(types) if types else 'unknown'} | 标志: {lang_info['markers']}")
        print(f"适用项目 Rules ({len(rules)}): {', '.join(rules) if rules else '无'}")
        print(f"改动文件总数: {len(files)} | 推荐计划: {report['recommended_plan']}")
        if risk_flags:
            print(f"高风险标志: {', '.join(risk_flags)}")
        for k, flist in grouped.items():
            print(f"  - {k} ({len(flist)}): {', '.join(flist[:8])}{' ...' if len(flist) > 8 else ''}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
