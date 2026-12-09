#!/usr/bin/env python3
"""requirements-doc 轻量确定性校验脚本（零第三方依赖）。

检查项：
- ERROR：缺少核心命题；缺少必填章节（背景、目标、范围与非目标、约束、主任务、验收）；
  AC-NN 重复编号；有效 AC 缺少 [长期]/[长期·人工]/[临时] 标签；AC 引用的 M<n> 未在主任务定义；
  G<n> 无主任务承接或 M<n> 无 AC 承接。
- WARN：文档总行数超过 120 行预算；验收章疑似预填结果；正文疑似混入代码文件路径（.go/.cs/.csproj/.sln）。
"""

from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path
from typing import Dict, List, Optional, Sequence, Set, Tuple


REQUIRED_SECTIONS = ("背景", "目标", "范围与非目标", "约束", "主任务", "验收")
CODE_LEAK_RE = re.compile(r"(?<!\w)[A-Za-z0-9_./-]+\.(?:go|cs|csproj|sln|slnx|asmdef)\b")


def split_sections(lines: Sequence[str]) -> Dict[str, List[Tuple[int, str]]]:
    sections: Dict[str, List[Tuple[int, str]]] = {"__header__": []}
    current = "__header__"
    for idx, line in enumerate(lines, 1):
        m = re.match(r"^##\s+(?:\d+\.\s*)?(.+?)\s*$", line)
        if m:
            title = re.sub(r"（可选）|\(可选\)", "", m.group(1)).strip()
            current = title
            sections.setdefault(current, [])
            continue
        sections.setdefault(current, []).append((idx, line))
    return sections


def check_doc(text: str) -> Tuple[List[str], List[str]]:
    errors: List[str] = []
    warnings: List[str] = []
    lines = text.splitlines()
    sections = split_sections(lines)

    # 1. 核心命题
    header_text = "\n".join(ln for _, ln in sections.get("__header__", []))
    if "**核心命题：**" not in header_text and "**核心命题:**" not in header_text:
        errors.append("头部缺少 `**核心命题：**` 行")

    # 2. 必填章节
    for sec in REQUIRED_SECTIONS:
        if sec not in sections:
            errors.append(f"缺少必填章节: `## {sec}`")

    # 3. 120 行默认预算提示
    if len(lines) > 120:
        warnings.append(f"总行数 {len(lines)} 行超过默认 120 行预算，请确认已在提纲说明理由并删去膨胀内容")

    # 4. 提取 G<n>
    goals: Set[str] = set()
    for _, ln in sections.get("目标", []):
        for g in re.findall(r"\b(G\d+)\b", ln):
            goals.add(g)

    # 5. 提取 M<n> 及其覆盖的 G<n>
    tasks: Set[str] = set()
    covered_goals: Set[str] = set()
    for _, ln in sections.get("主任务", []):
        m_row = re.match(r"^\|\s*(M\d+)\s*\|([^|]*)\|([^|]*)\|", ln.strip())
        if m_row:
            tasks.add(m_row.group(1))
            covered_goals.update(re.findall(r"\b(G\d+)\b", m_row.group(3)))
            continue
        m_head = re.match(r"^(?:[-*]\s*)?(M\d+)[：:]", ln.strip())
        if m_head:
            tasks.add(m_head.group(1))
        if "对应目标" in ln:
            covered_goals.update(re.findall(r"\b(G\d+)\b", ln))

    if goals:
        for g in sorted(goals):
            if g not in covered_goals:
                errors.append(f"目标 {g} 未在主任务中被任何 M<n> 承接")

    # 6. 提取 AC-NN，检查重复、标签、M<n> 映射与预填结果
    ac_seen: Dict[str, int] = {}
    covered_tasks: Set[str] = set()
    ac_section = sections.get("验收", [])
    for line_no, ln in ac_section:
        s = ln.strip()
        if re.search(r"已验收通过|全部通过|测试已通过", s) and not s.startswith(">"):
            warnings.append(f"L{line_no}: 验收章疑似预填结果（验收章只写标准，不写结果）")

        m_ac = re.match(r"^[-*]\s*(AC-\d+)(.*)$", s)
        if not m_ac:
            continue
        ac_id = m_ac.group(1)
        rest = m_ac.group(2)
        if ac_id in ac_seen:
            errors.append(f"L{line_no}: 验收编号 {ac_id} 重复（首次出现于 L{ac_seen[ac_id]}）")
        else:
            ac_seen[ac_id] = line_no

        is_obsolete = "已废止" in rest
        if not is_obsolete:
            if not re.search(r"\[(长期|长期·人工|临时)\]", rest):
                errors.append(f"L{line_no}: {ac_id} 缺少验证方式标签（`[长期]`、`[长期·人工]` 或 `[临时]`）")
            ms = re.findall(r"\b(M\d+)\b", rest)
            for m_id in ms:
                covered_tasks.add(m_id)
                if tasks and m_id not in tasks:
                    errors.append(f"L{line_no}: {ac_id} 引用了不存在的主任务 {m_id}")

    if "验收" in sections and not ac_seen:
        errors.append("验收章未找到任何 `AC-NN` 条目")

    for m_id in sorted(tasks):
        if m_id not in covered_tasks:
            errors.append(f"主任务 {m_id} 没有任何有效 `AC-NN` 验收条目覆盖")

    # 7. 启发式检查：正文是否混入代码文件路径（忽略 markdown 链接目标与引用说明行）
    for idx, ln in enumerate(lines, 1):
        s = ln.strip()
        if s.startswith(">") or s.startswith("#"):
            continue
        # 移除 markdown 链接 URL 部分 (...)
        cleaned = re.sub(r"\[[^\]]*\]\([^)]*\)", "", ln)
        m_leak = CODE_LEAK_RE.search(cleaned)
        if m_leak:
            warnings.append(
                f"L{idx}: 疑似混入代码/构建文件路径 `{m_leak.group(0)}`（需求文档不写实现机制，必要时请改为链接）"
            )

    return errors, warnings


def main(argv: Optional[Sequence[str]] = None) -> int:
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    if hasattr(sys.stderr, "reconfigure"):
        sys.stderr.reconfigure(encoding="utf-8", errors="replace")

    parser = argparse.ArgumentParser(description="校验 requirements-doc 需求文档规范")
    parser.add_argument("doc", help="需求文档路径")
    args = parser.parse_args(argv)

    p = Path(args.doc)
    if not p.is_file():
        print(f"错误: 文件不存在: {p}", file=sys.stderr)
        return 2

    errors, warnings = check_doc(p.read_text(encoding="utf-8", errors="replace"))
    for e in errors:
        print(f"[ERROR] {e}")
    for w in warnings:
        print(f"[WARN]  {w}")
    print(f"检查完成: {len(errors)} 个错误, {len(warnings)} 个警告")
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
