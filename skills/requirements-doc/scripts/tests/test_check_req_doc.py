"""check_req_doc.py 单元测试。

运行: python scripts/tests/test_check_req_doc.py -v
"""

from __future__ import annotations

import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
SKILL = HERE.parent.parent
SCRIPT = SKILL / "scripts" / "check_req_doc.py"
EXAMPLE = SKILL / "assets" / "example.md"
DELTA = SKILL / "assets" / "delta-example.md"


def run_check(path: Path):
    r = subprocess.run(
        [sys.executable, "-I", str(SCRIPT), str(path)],
        capture_output=True,
        text=True,
        encoding="utf-8",
    )
    return r.returncode, r.stdout + r.stderr


def run_text(content: str):
    with tempfile.TemporaryDirectory() as d:
        p = Path(d) / "req.md"
        p.write_text(content, encoding="utf-8", newline="\n")
        return run_check(p)


class RequirementsDocCheckTests(unittest.TestCase):
    def test_bundled_examples_pass_cleanly(self):
        for ex in (EXAMPLE, DELTA):
            code, out = run_check(ex)
            self.assertEqual(code, 0, out)
            self.assertIn("0 个错误, 0 个警告", out)

    def test_missing_core_proposition_is_error(self):
        text = EXAMPLE.read_text(encoding="utf-8").replace("**核心命题：**", "命题：", 1)
        code, out = run_text(text)
        self.assertEqual(code, 1)
        self.assertIn("核心命题", out)

    def test_duplicate_ac_and_missing_tag_are_errors(self):
        text = EXAMPLE.read_text(encoding="utf-8").replace("- AC-02（M1，连续两次超时，[长期]）", "- AC-01（M1，连续两次超时）")
        code, out = run_text(text)
        self.assertEqual(code, 1)
        self.assertIn("重复", out)
        self.assertIn("验证方式标签", out)

    def test_uncovered_goal_and_unknown_task_ref_are_errors(self):
        text = EXAMPLE.read_text(encoding="utf-8").replace("G1、G2", "G1").replace("AC-05（M1", "AC-05（M9")
        code, out = run_text(text)
        self.assertEqual(code, 1)
        self.assertIn("目标 G2", out)
        self.assertIn("不存在的主任务 M9", out)

    def test_code_file_path_leak_and_over_120_lines_warn(self):
        extra = "\n".join(f"补充行 {i}" for i in range(110))
        text = EXAMPLE.read_text(encoding="utf-8") + "\n修改 pkg/upload/retry.go 实现。\n" + extra
        code, out = run_text(text)
        self.assertEqual(code, 0, out)
        self.assertIn("retry.go", out)
        self.assertIn("120 行预算", out)


if __name__ == "__main__":
    unittest.main()
