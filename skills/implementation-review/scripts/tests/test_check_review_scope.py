"""check_review_scope.py 单元测试。

运行: python scripts/tests/test_check_review_scope.py -v
"""

from __future__ import annotations

import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
SKILL = HERE.parent.parent
SCRIPT = SKILL / "scripts" / "check_review_scope.py"


def git(cwd: Path, *args: str) -> None:
    r = subprocess.run(["git", "-C", str(cwd), *args], capture_output=True, text=True, encoding="utf-8")
    if r.returncode != 0:
        raise RuntimeError(r.stderr)


def write_file(root: Path, rel: str, content: str) -> None:
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(content, encoding="utf-8", newline="\n")


def run_scope(root: Path, *extra: str):
    r = subprocess.run(
        [sys.executable, "-I", str(SCRIPT), "--root", str(root), "--json", *extra],
        capture_output=True,
        text=True,
        encoding="utf-8",
    )
    data = json.loads(r.stdout) if r.stdout.strip().startswith("{") else {}
    return r.returncode, data, r.stdout + r.stderr


class ReviewScopeTests(unittest.TestCase):
    def test_nested_dotnet_repo_and_snapshot_integrity(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            git(root, "init")
            git(root, "config", "user.email", "t@example.com")
            git(root, "config", "user.name", "T")
            write_file(root, "sub/Demo.sln", "")
            write_file(root, "sub/App/App.csproj", "<Project />\n")
            write_file(root, "sub/App/Svc.cs", "class Svc {}\n")
            write_file(root, ".claude/rules/dotnet-coding.md", "# dotnet\n")
            write_file(root, ".claude/rules/go-coding.md", "# go\n")
            git(root, "add", "-A")
            git(root, "commit", "-m", "init")

            write_file(root, "sub/App/Svc.cs", "class Svc { int X; }\n")
            code, data, out = run_scope(root)
            self.assertEqual(code, 0, out)
            self.assertEqual(data["languages"]["types"], ["dotnet"])
            self.assertEqual(data["total_changed_files"], 1)
            self.assertEqual(data["recommended_plan"], "fast-path")
            self.assertIn(".claude/rules/dotnet-coding.md", data["applicable_rules"])
            self.assertNotIn(".claude/rules/go-coding.md", data["applicable_rules"])

            # 测试只读快照核对（未改通过，改动报错）
            snap = Path(d) / "snap.json"
            r1 = subprocess.run(
                [sys.executable, "-I", str(SCRIPT), "--root", str(root), "--snapshot", str(snap)],
                capture_output=True,
                text=True,
                encoding="utf-8",
            )
            self.assertEqual(r1.returncode, 0, r1.stderr)
            c_ok, d_ok, _ = run_scope(root, "--verify-snapshot", str(snap))
            self.assertEqual(c_ok, 0)
            self.assertTrue(d_ok["unchanged"])

            write_file(root, "sub/App/Dirty.cs", "class Dirty {}\n")
            c_bad, d_bad, _ = run_scope(root, "--verify-snapshot", str(snap))
            self.assertEqual(c_bad, 1)
            self.assertFalse(d_bad["unchanged"])

    def test_unity_asset_change_disables_fast_path(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            git(root, "init")
            git(root, "config", "user.email", "t@example.com")
            git(root, "config", "user.name", "T")
            write_file(root, "ProjectSettings/ProjectVersion.txt", "m_EditorVersion: 2022.3.62f3\n")
            write_file(root, "Packages/manifest.json", "{}\n")
            write_file(root, "Assets/A.cs", "class A {}\n")
            git(root, "add", "-A")
            git(root, "commit", "-m", "init")

            write_file(root, "Assets/Main.prefab", "%YAML 1.1\n")
            code, data, out = run_scope(root)
            self.assertEqual(code, 0, out)
            self.assertEqual(data["languages"]["types"], ["unity"])
            self.assertIn("asset_or_meta_change", data["risk_flags"])
            self.assertEqual(data["recommended_plan"], "full-linear")


if __name__ == "__main__":
    unittest.main()
