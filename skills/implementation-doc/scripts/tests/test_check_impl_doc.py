"""check_impl_doc.py 的回归样例。以 assets/example.md 为基线，逐个制造问题，断言脚本给出预期结果。

运行: python scripts/tests/test_check_impl_doc.py
"""
import re
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
SKILL = HERE.parent.parent
SCRIPT = SKILL / "scripts" / "check_impl_doc.py"
EXAMPLE = (SKILL / "assets" / "example.md").read_text(encoding="utf-8")
REQ = SKILL / "assets" / "example-requirements.md"


def run(doc_text, *extra, req=REQ):
    with tempfile.TemporaryDirectory() as d:
        p = Path(d) / "doc.md"
        p.write_text(doc_text, encoding="utf-8", newline="\n")
        cmd = [sys.executable, "-I", str(SCRIPT), str(p)]
        if req is not None:
            cmd += ["--req", str(req)]
        cmd += list(extra)
        r = subprocess.run(cmd, capture_output=True, text=True, encoding="utf-8")
        after = p.read_text(encoding="utf-8")
        return r.returncode, r.stdout + r.stderr, after


class Baseline(unittest.TestCase):
    def test_example_passes_final(self):
        code, out, _ = run(EXAMPLE, "--final")
        self.assertEqual(code, 0, out)
        self.assertIn("0 个错误, 0 个警告", out)


class Structure(unittest.TestCase):
    def test_missing_task_field_is_error(self):
        doc = EXAMPLE.replace("- 为什么：", "- 缘由：", 1)
        code, out, _ = run(doc)
        self.assertEqual(code, 1)
        self.assertIn("为什么", out)

    def test_dependency_cycle_is_error(self):
        # T-01 的前置任务改成 T-02，而 T-02 本来就依赖 T-01
        m = re.search(r"#### T-01.*?- 前置任务：([^\n]*)", EXAMPLE, re.S)
        doc = EXAMPLE[: m.start(1)] + "T-02" + EXAMPLE[m.end(1):]
        code, out, _ = run(doc)
        self.assertEqual(code, 1)
        self.assertIn("循环依赖", out)

    def test_ac_missing_from_index_is_error(self):
        lines = [ln for ln in EXAMPLE.splitlines() if not ln.startswith("| R-7-01 |")]
        self.assertLess(len(lines), len(EXAMPLE.splitlines()), "样例里没找到 AC-01 的索引行，请更新本测试")
        code, out, _ = run(chr(10).join(lines))
        self.assertEqual(code, 1)

    def test_nonexistent_reference_is_error(self):
        doc = re.sub(r"(?m)^- 完成标准：.*$", "- 完成标准：TC-99", EXAMPLE, count=1)
        code, out, _ = run(doc)
        self.assertEqual(code, 1)
        self.assertIn("TC-99", out)

    def test_task_without_case_coverage_chain(self):
        # 任务完成标准只能写用例编号
        doc = re.sub(r"(?m)^- 完成标准：.*$", "- 完成标准：功能正常", EXAMPLE, count=1)
        code, out, _ = run(doc)
        self.assertEqual(code, 1)


class CardLayout(unittest.TestCase):
    TABLE = ("\n\n  | 条件 | 动作 | 对应用例 |\n  |---|---|---|\n  | 失败 | 重试 | %s |\n  | 成功 | 结束 | %s |\n")

    def _with_table(self, c1, c2):
        return EXAMPLE.replace("\n- 改动位置：", self.TABLE % (c1, c2) + "\n- 改动位置：", 1)

    def test_anchor_after_last_field_is_not_part_of_it(self):
        sys.path.insert(0, str(SCRIPT.parent))
        import importlib
        mod = importlib.import_module("check_impl_doc")
        f = mod.parse_fields(["- 完成标准：TC-01", "", '<a id="t-02"></a>'], ["完成标准"])
        self.assertEqual(f["完成标准"], "TC-01")
        f = mod.parse_fields(["- 状态：可开工", "", "**验收**", "", "- 完成标准：TC-01"], ["状态", "完成标准"])
        self.assertEqual(f["状态"], "可开工")

    def test_group_labels_do_not_pollute_fields(self):
        code, out, _ = run(EXAMPLE, "--final")
        self.assertEqual(code, 0, out)
        self.assertNotIn("状态须为", out)

    def test_behavior_table_row_without_case_warns(self):
        _, out, _ = run(self._with_table("TC-01", ""))
        self.assertIn("没有对应用例", out)

    def test_behavior_table_with_unknown_case_is_error(self):
        code, out, _ = run(self._with_table("TC-99", "TC-01"))
        self.assertEqual(code, 1)
        self.assertIn("TC-99", out)

    def test_behavior_table_with_all_cases_is_clean(self):
        _, out, _ = run(self._with_table("TC-01", "TC-02"))
        self.assertNotIn("没有对应用例", out)

    def test_long_bullet_warns(self):
        long = "x" * 200
        doc = re.sub(r"(?m)^- 实现要点：", "- 实现要点：\n  - " + long + "\n  - 另一条\n  - 原文：", EXAMPLE, count=1)
        _, out, _ = run(doc)
        self.assertIn("过长", out)

    def test_missing_baseline_warns(self):
        doc = re.sub(r"(?m)^- 代码基线：.*\n", "", EXAMPLE, count=1)
        _, out, _ = run(doc)
        self.assertIn("代码基线", out)

    def test_branch_table_without_review_focus_hints(self):
        doc = self._with_table("TC-01", "TC-02")
        doc = re.sub(r"(?m)^- 审阅重点：.*\n", "", doc)
        _, out, _ = run(doc)
        self.assertIn("审阅重点", out)

    def test_completion_labels_added_by_linkify(self):
        plain = re.sub(r"(?m)^- 完成标准：.*$", "- 完成标准：TC-01、TC-02", EXAMPLE, count=1)
        code, _, after = run(plain, "--linkify")
        self.assertRegex(after, r"- 完成标准：\[TC-01\]\(#tc-01\)（")
        code2, out2, _ = run(after)
        self.assertEqual(code2, 0, out2)


class LightCard(unittest.TestCase):
    NAMES = ["覆盖需求", "目标行为", "改动位置", "前置任务", "完成标准", "状态"]
    JUDGE = "- 轻量判定：要做什么确定（一句话说清）；改动范围明确（入口明确）；简短说明足够（现有测试设施可判定）。\n"
    JUDGE_REBUTTAL = "- 轻量判定：要做什么确定（规则已定）；改动范围明确（入口明确）；简短说明足够（边界规则：同一批次沿用同一标识；验证：现有替身可确定性断言）。\n"

    def _light_doc(self, drop_field=None, location=None, judge=None, behavior=None):
        m = re.search(r"#### T-03 ([^\n]*)\n(.*?)(?=\n#### |\n### |\n## )", EXAMPLE, re.S)
        self.assertIsNotNone(m)
        body = m.group(2)

        def field(name):
            f = re.search(r"^- " + name + r"：.*?(?=^- |\Z)", body, re.S | re.M)
            return f.group(0).rstrip() + "\n" if f else ""

        keep = [n for n in self.NAMES if n != drop_field]
        parts = []
        for n in keep:
            text = field(n)
            if n == "改动位置" and location is not None:
                text = "- 改动位置：" + location + "\n"
            if n == "目标行为" and behavior is not None:
                text = "- 目标行为：" + behavior + "\n"
            parts.append(text)
            if n == "覆盖需求":
                parts.append(self.JUDGE if judge is None else judge)
        card = "#### T-03 [轻量] " + m.group(1) + "\n\n" + "".join(parts)
        return EXAMPLE[: m.start()] + card + EXAMPLE[m.end():]

    def test_light_card_passes_with_minimal_fields(self):
        code, out, _ = run(self._light_doc())
        self.assertNotIn("缺少或为空字段", out)
        self.assertEqual(code, 0, out)

    def test_light_card_still_needs_completion_standard(self):
        code, out, _ = run(self._light_doc(drop_field="完成标准"))
        self.assertEqual(code, 1)
        self.assertIn("完成标准", out)

    def test_light_card_touching_many_files_does_not_warn_by_itself(self):
        # 文件数只能参考, 不再单独触发警告
        _, out, _ = run(self._light_doc(location="`[代码 A/One.cs:1]`、`[代码 B/Two.cs:2]`、`[代码 C/Three.cs:3]`"))
        self.assertNotIn("按完整任务卡写", out)

    def test_light_card_timing_word_without_rebuttal_warns(self):
        _, out, _ = run(self._light_doc(behavior="失败后重试时复用同一标识。"))
        self.assertIn("时序类", out)

    def test_light_card_timing_word_with_rebuttal_is_clean(self):
        _, out, _ = run(self._light_doc(behavior="失败后重试时复用同一标识。", judge=self.JUDGE_REBUTTAL))
        self.assertNotIn("时序类", out)

    def test_light_card_contract_word_always_warns(self):
        _, out, _ = run(self._light_doc(location="`[代码 A/One.cs:1]`（新增公开接口参数）", judge=self.JUDGE_REBUTTAL))
        self.assertIn("契约类", out)

    def test_light_card_missing_question_is_error(self):
        j = "- 轻量判定：要做什么确定（x）；改动范围明确（y）。\n"
        code, out, _ = run(self._light_doc(judge=j))
        self.assertEqual(code, 1)
        self.assertIn("简短说明足够", out)

    def test_calibration_ui_text_fix_is_light(self):
        _, out, _ = run(self._light_doc(behavior="把已确认的文案“提交”改成“确认提交”。", location="`[代码 UI/Text.cs:1]`（文案常量）"))
        self.assertNotIn("时序类", out)
        self.assertNotIn("契约类", out)

    def test_calibration_late_callback_fix_needs_rebuttal(self):
        _, out, _ = run(self._light_doc(behavior="停止后晚到的回调不再更新状态。"))
        self.assertIn("时序类", out)

    def test_calibration_public_parameter_is_never_light(self):
        _, out, _ = run(self._light_doc(behavior="给接口增加一个公开参数。", judge=self.JUDGE_REBUTTAL))
        self.assertIn("契约类", out)

    def test_light_card_without_judge_is_error(self):
        code, out, _ = run(self._light_doc(judge=""))
        self.assertEqual(code, 1)
        self.assertIn("轻量判定", out)

    def test_light_card_with_branch_table_warns(self):
        _, out, _ = run(self._light_doc(behavior="按下表处理：\n\n  | 输入 | 动作 |\n  |---|---|\n  | a | b |"))
        self.assertIn("简短说明不够", out)

    def test_heavy_card_still_needs_why(self):
        code, out, _ = run(EXAMPLE.replace("- 为什么：", "- 缘由：", 1))
        self.assertEqual(code, 1)


class Linkify(unittest.TestCase):
    def test_linkify_is_idempotent(self):
        _, _, once = run(EXAMPLE, "--linkify")
        _, _, twice = run(once, "--linkify")
        self.assertEqual(once, twice)


class Heuristics(unittest.TestCase):
    def test_overview_without_titles_warns(self):
        doc = re.sub(r"\| (M1)[^\n]*\n", "| M1 | T-01、T-02 | 可开工 |\n", EXAMPLE, count=1)
        doc = re.sub(r"\| (M2)[^\n]*\n", "| M2 | T-03 | 可开工 |\n", doc, count=1)
        doc = re.sub(r"\| (M3)[^\n]*\n", "| M3 | T-04 | 可开工 |\n", doc, count=1)
        _, out, _ = run(doc)
        self.assertIn("概览没有列出任务标题", out)

    def test_out_of_scope_marker_is_error_only_in_final(self):
        doc = EXAMPLE.replace("- 目标行为：", "- 目标行为：[超出需求] ", 1)
        code, out, _ = run(doc)
        self.assertIn("超出需求", out)
        self.assertEqual(code, 0, out)  # 草案期只警告
        code, out, _ = run(doc, "--final")
        self.assertEqual(code, 1, out)

    def test_reflection_case_warns(self):
        doc = EXAMPLE.replace("- 通过条件：", "- 通过条件：通过反射读取公开字段集；", 1)
        _, out, _ = run(doc)
        self.assertIn("反射", out)

    def test_assumption_weakening_ac_warns(self):
        doc = EXAMPLE.replace("| D-01 | R-5.3-01 | 默认假设 | 采用需求建议值", "| D-01 | R-7-01 | 默认假设 | 沿用现有做法，不新增上限；采用需求建议值", 1)
        self.assertNotEqual(doc, EXAMPLE, "样例 D-01 行已变化，请更新本测试")
        _, out, _ = run(doc)
        self.assertIn("改弱", out)


class Scale(unittest.TestCase):
    def test_example_has_no_scale_warning(self):
        _, out, _ = run(EXAMPLE)
        self.assertNotIn("规模", out)

    def test_extra_tasks_trigger_scale_warning(self):
        m = re.search(r"#### T-04 .*?(?=\n## |\n### )", EXAMPLE, re.S)
        self.assertIsNotNone(m)
        extra = ""
        for i in range(10, 30):
            extra += m.group(0).replace("T-04", f"T-{i}") + "\n\n"
        doc = EXAMPLE[: m.end()] + "\n\n" + extra + EXAMPLE[m.end():]
        _, out, _ = run(doc)
        self.assertIn("规模: 任务", out)


if __name__ == "__main__":
    unittest.main(verbosity=2)
