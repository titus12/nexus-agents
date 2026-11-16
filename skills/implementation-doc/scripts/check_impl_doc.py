#!/usr/bin/env python3
"""implementation-doc 的确定性检查：骨架、编号引用、逐字摘句、覆盖与追溯矩阵。

用法:
  python check_impl_doc.py <实施文档.md> --req <需求文档.md> [--final] [--root <仓库根>]
  python check_impl_doc.py <实施文档.md> --req <需求文档.md> --matrix   # 打印应有的追溯矩阵

退出码: 0 无错误; 1 有错误。--final 用于交付前, 会把草案期的警告升级为错误。
"""
import argparse
import re
import sys
from pathlib import Path

if hasattr(sys.stdout, "reconfigure"):
    sys.stdout.reconfigure(encoding="utf-8")

SECTIONS = [
    ("S", r"^##\s+概览", "概览"),
    ("0", r"^##\s+0[.．]", "输入基线"),
    ("1", r"^##\s+1[.．]", "跨任务澄清"),
    ("2", r"^##\s+2[.．]", "实施任务清单"),
    ("3", r"^##\s+3[.．]", "验收测试用例"),
    ("4", r"^##\s+4[.．]", "实施验收与出口标准"),
    ("A", r"^##\s+附录\s*A", "附录 A 追溯矩阵"),
    ("B", r"^##\s+附录\s*B", "附录 B 需求变更请求和外部依赖"),
    ("C", r"^##\s+附录\s*C", "附录 C 需求索引与实施内部验收"),
    ("D", r"^##\s+附录\s*D", "附录 D 待确认事项与决议"),
]
OVERVIEW_MAX_LINES = 40
DECISION_MAX_CHARS = 200
POINTS_FLAT_CHARS = 300
POINTS_MAX_CHARS = 1200
CATEGORIES = {"目标", "功能", "约束", "边界", "验收", "非目标", "待定", "风险"}
DISPOSITIONS = {"已决定", "默认假设", "阻塞", "回流变更"}
LEVELS = {"单元", "集成", "故障注入", "回归", "性能", "联调"}
KEEPS = ("长期", "临时")
TASK_FIELDS = ["覆盖需求", "目标行为", "改动位置", "实现要点", "前置任务", "完成标准", "状态"]
TASK_FIELDS_LIGHT = ["覆盖需求", "轻量判定", "目标行为", "改动位置", "前置任务", "完成标准", "状态"]
LIGHT_QUESTIONS = ["要做什么确定", "改动范围明确", "简短说明足够"]
# 契约类变化（读者包括其他团队）一律按完整任务卡写；时序类变化默认按完整任务卡写，轻量卡要在判定里举证
CONTRACT_WORDS = ["公开接口", "公开 API", "公开参数", "公共 API", "线上协议", "协议字段", "线上字段"]
TIMING_WORDS = ["重试", "取消", "并发", "线程", "定时", "超时", "生命周期", "状态机", "回调", "鉴权", "幂等", "隐私", "权限", "兼容"]
BULLET_MAX_CHARS = 150   # 目标行为/实现要点的单条要点（不计反引号里的标识符）超过这个长度，多半挤了多个意思
POINTS_MAX_COUNT = 5     # 一张卡的实现要点超过这个条数，先判断是否该拆任务
LIGHT_TAG = "[轻量]"
TASK_FIELDS_NEW = ["覆盖需求", "为什么", "证据链", "建议", "目标行为", "改动位置", "实现要点", "前置任务", "完成标准", "状态"]
PLAN_HEADERS = ["编号", "展开为任务", "前置"]
PLAN_FIELDS = ["为什么", "证据链", "建议"]
CLAR_HEADERS = ["编号", "类型", "问题", "影响的任务", "结论"]
CLAR_TYPES = {"划分分叉", "需求冲突"}
GROUP_RE = re.compile(r"(?<![A-Za-z0-9])[MS]\d+")
EVIDENCE_REQ_RE = re.compile(r"\[需求[^\]]*(?:R-\d+(?:\.\d+)*-\d+|AC-?\d+)")
EVIDENCE_OTHER_RE = re.compile(r"\[(?:代码|协议|设计)[^\]]*\]|\[推断\]|\[待实测\]")
EVIDENCE_CODE_RE = re.compile(r"\[代码\s+([^\]\s:]+)(?::(\d+)(?:-(\d+))?)?[^\]]*\]")
ALIAS_RE = re.compile(r"`([^`]+/)`\s*=\s*`([^`]+/)`")
CASE_FIELDS = ["覆盖验收", "验收原文", "层级", "前置条件", "步骤与输入", "通过条件", "测试替身与注入点", "留存", "执行方式", "状态"]
INDEX_HEADERS = ["编号", "类别", "原文摘句"]
INTERNAL_HEADERS = ["编号", "类别", "验收内容"]
DECISION_HEADERS = ["编号", "关联需求", "处置", "决议或假设", "推翻或解除条件", "影响", "负责人"]
MATRIX_HEADERS = ["需求编号", "任务", "用例"]

R_RE = re.compile(r"(?<![A-Za-z0-9])R-\d+(?:\.\d+)*-\d+")
D_RE = re.compile(r"(?<![A-Za-z0-9])D-\d+")
T_RE = re.compile(r"(?<![A-Za-z0-9])T-\d+(?:\.\d+)*")
TC_RE = re.compile(r"(?<![A-Za-z0-9])TC-\d+")
IA_RE = re.compile(r"(?<![A-Za-z0-9])IA-\d+")
AC_RE = re.compile(r"(?<![A-Za-z0-9])AC-?\d+")
AC_DEF_RE = re.compile(r"^\s*(?:[-*>]\s*)*\**\s*(AC-?\d+)\s*[（(：:]")
VAGUE = ["正常工作", "运行正常", "符合预期", "表现良好", "功能正常", "工作正常"]
WEAKEN_RE = re.compile(r"沿用|不新增|不做|不调整|不设")
SMELL_CASE_RE = re.compile(r"反射|源码文本|读取[^。]*\.cs|压力|写线程")
SCALE_TASK_RATIO = 1.5
SCALE_CASE_RATIO = 3
PROCESS_RE = re.compile(r"用户(已)?(确认|指定|选择)|展开见|细节见|依据：用户")

errors, warns = [], []


def err(loc, msg):
    errors.append(f"ERROR {loc}: {msg}")


def warn(loc, msg):
    warns.append(f"WARN  {loc}: {msg}")


def norm(s):
    return re.sub(r"[\s*`「」『』\\]", "", s)


def split_row(line):
    s = line.strip()
    if s.startswith("|"):
        s = s[1:]
    if s.endswith("|") and not s.endswith("\\|"):
        s = s[:-1]
    return [c.strip().replace("\\|", "|") for c in re.split(r"(?<!\\)\|", s)]


SEP_RE = re.compile(r"^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$")


def parse_table(lines, required):
    """返回 (rows, found); rows 为按表头取值的 dict 列表。取第一个含全部必需表头的表。"""
    header, rows, i, found = None, [], 0, False
    while i < len(lines):
        ln = lines[i]
        if ln.strip().startswith("|"):
            if i + 1 < len(lines) and SEP_RE.match(lines[i + 1]):
                h = split_row(ln)
                if found:
                    break
                header = h if all(r in h for r in required) else None
                found = header is not None
                i += 2
                continue
            if header:
                cells = split_row(ln)
                if len(cells) != len(header):
                    err("表格", f"列数不匹配 ({len(cells)} != {len(header)}): {ln.strip()[:60]}")
                else:
                    rows.append(dict(zip(header, cells)))
        elif found and ln.strip():
            break
        i += 1
    return rows, found


def parse_sections(lines):
    secs, order, cur = {}, [], None
    for i, ln in enumerate(lines):
        if ln.startswith("## "):
            cur = None
            for key, pat, _ in SECTIONS:
                if re.match(pat, ln):
                    cur = key
                    secs[key] = []
                    order.append(key)
                    break
            continue
        if cur:
            secs[cur].append(ln)
    return secs, order


def split_blocks(lines, id_re):
    blocks, cur = [], None
    for ln in lines:
        m = re.match(r"^#{3,5}\s+(" + id_re.pattern + r")\b\s*(.*)$", ln)
        if m:
            cur = (m.group(1), m.group(2), [])
            blocks.append(cur)
        elif re.match(r"^#{2,5}\s", ln):
            cur = None
        elif cur:
            cur[2].append(ln)
    return blocks


def parse_fields(lines, names):
    fields, cur = {}, None
    pat = re.compile(r"^-\s*([^：:]{1,12})[：:]\s*(.*)$")
    for ln in lines:
        m = pat.match(ln)
        if m and m.group(1).strip() in names:
            cur = m.group(1).strip()
            fields[cur] = [m.group(2)]
        elif re.match(r"^\*\*[^*]+\*\*\s*$", ln.strip()) or re.match(r'^<a id="[^"]*"></a>\s*$', ln.strip()):
            cur = None  # 任务卡里的分组小标签（如 **目标与改动**）和下一张卡的锚点只是分隔，不属于上一个字段
        elif cur is not None:
            fields[cur].append(ln)
    return {k: "\n".join(v).strip() for k, v in fields.items()}


def parse_status(text, kind):
    words = ["可开工", "受阻于", "基于假设"] if kind == "task" else ["可执行", "待阈值", "受阻于", "基于假设"]
    m = re.match(r"^(" + "|".join(words) + r")\s*(.*)$", text.strip(), re.S)
    if not m:
        return None, []
    return m.group(1), D_RE.findall(m.group(2))


# ---------------------------------------------------------------------------
# 排版辅助: --linkify 给任务卡里的引用加标签和跳转链接, --order 生成开工顺序与验收表
# ---------------------------------------------------------------------------
R_ID = r"R-\d+(?:\.\d+)*-\d+"
LINKED_RE = re.compile(r"\[((?:" + R_ID + r"|TC-\d+|T-\d+(?:\.\d+)*|D-\d+|AC-?\d+|IA-\d+))\]\(#[^)]*\)(?:（[^）]*）)?")
ANCHOR_RE = re.compile(r'<a id="[^"]*"></a>')


def _raw_cells(line):
    s = line.strip()
    if s.startswith("|"):
        s = s[1:]
    if s.endswith("|") and not s.endswith("\\|"):
        s = s[:-1]
    return [c.strip() for c in re.split(r"(?<!\\)\|", s)]


def _short(t, n):
    t = t.replace("`", "").strip()
    t = re.split(r"[，；。：（]", t)[0].strip()
    if len(t) <= n + 6:
        return t
    cut = t[:n]
    word = r"[A-Za-z0-9_/.\-]"
    while len(cut) < len(t) and re.match(word, t[len(cut)]) and re.match(word, cut[-1]):
        cut += t[len(cut)]
    return cut.strip("、 ")


def _anchor(i):
    return f'<a id="{i.lower()}"></a>'


def linkify_text(raw):
    """幂等: 给章 2 的 覆盖需求/前置任务/状态 和章 3 的 覆盖验收 里的编号加跳转链接(需求和任务带短标签),
    并给任务/用例标题、附录 C、附录 D 的条目加锚点。完成标准里的 TC 编号加用例短标题和链接（检查时会剥掉标签，只认编号）。"""
    raw = ANCHOR_RE.sub("", re.sub(r'^<a id="[^"]*"></a>\n', "", raw, flags=re.M))
    lines = raw.split("\n")
    rlabel, ac2r, tlabel, tclabel = {}, {}, {}, {}
    sec = None
    for ln in lines:
        if ln.startswith("## "):
            sec = "C" if re.match(r"^##\s+附录\s*C", ln) else None
        if sec == "C" and ln.strip().startswith("|"):
            c = _raw_cells(ln)
            if len(c) >= 5 and re.fullmatch(R_ID, c[0]):
                rlabel[c[0]] = _short(c[2], 40)
                if c[4].startswith("AC-"):
                    ac2r[c[4].split()[0]] = c[0]
        m = re.match(r"^#{4,5}\s+(T-\d+)\s+(.+)$", ln)
        if m:
            tlabel[m.group(1)] = _short(m.group(2), 30)
        m = re.match(r"^#{4,5}\s+(TC-\d+)\s+(.+)$", ln)
        if m:
            tclabel[m.group(1)] = _short(m.group(2), 30)

    def link(i, label=None):
        return f"[{i}](#{i.lower()})" + (f"（{label}）" if label else "")

    def sub(ln, pat, fn):
        return re.sub(pat, lambda m: fn(m.group(0)), LINKED_RE.sub(lambda m: m.group(1), ln))

    out, ch = [], None
    for ln in lines:
        if ln.startswith("## "):
            m = re.match(r"^##\s+(\d)[.．]", ln)
            m2 = re.match(r"^##\s+附录\s*(\w)", ln)
            ch = m.group(1) if m else ("附录" + m2.group(1) if m2 else None)
        if ch == "2":
            if ln.startswith("- 覆盖需求："):
                ln = sub(ln, R_ID, lambda x: link(x, rlabel.get(x)))
            elif ln.startswith("- 前置任务："):
                ln = sub(ln, r"T-\d+", lambda x: link(x, tlabel.get(x)))
            elif ln.startswith("- 状态："):
                ln = sub(ln, r"D-\d+", lambda x: link(x))
            elif ln.startswith("- 完成标准："):
                ln = sub(ln, r"TC-\d+", lambda x: link(x, tclabel.get(x)))
        elif ch == "3" and ln.startswith("- 覆盖验收："):
            ln = sub(ln, r"AC-?\d+", lambda x: link(x) if x not in ac2r else f"[{x}](#{ac2r[x].lower()})")
            ln = sub(ln, r"IA-\d+", lambda x: link(x))
        m = re.match(r"^#{4,5}\s+(T-\d+|TC-\d+)\s", ln)
        if m:
            out.append(_anchor(m.group(1)))
        if ch == "附录C" and ln.strip().startswith("|"):
            c = _raw_cells(ln)
            if len(c) >= 5 and re.fullmatch(R_ID, c[0]):
                c[3] += _anchor(c[0])
                ln = "| " + " | ".join(c) + " |"
            elif len(c) == 3 and re.fullmatch(r"IA-\d+", c[0]):
                c[2] += _anchor(c[0])
                ln = "| " + " | ".join(c) + " |"
        if ch == "附录D" and ln.strip().startswith("|"):
            c = _raw_cells(ln)
            if len(c) == 7 and re.fullmatch(r"D-\d+", c[0]):
                c[6] += _anchor(c[0])
                ln = "| " + " | ".join(c) + " |"
        out.append(ln)
    return "\n".join(out)


def order_text(raw):
    """按各任务的“前置任务”计算开工批次，并列出每个任务的验收用例与执行命令。"""
    raw = LINKED_RE.sub(lambda m: m.group(1), ANCHOR_RE.sub("", raw))
    sec = re.search(r"^##\s+2[.．].*?(?=^##\s+3[.．])", raw, flags=re.M | re.S)
    sec3 = re.search(r"^##\s+3[.．].*?(?=^##\s+4[.．])", raw, flags=re.M | re.S)
    if not sec or not sec3:
        return "找不到章 2 或章 3"
    tasks = {}
    for m in re.finditer(r"^#{4,5}\s+(T-\d+)\s+(.+?)\n(.*?)(?=^#{2,5}\s)", sec.group(0) + "\n## END\n", flags=re.M | re.S):
        body = m.group(3)
        pre = re.search(r"^- 前置任务：(.*)$", body, flags=re.M)
        done = re.search(r"^- 完成标准：(.*)$", body, flags=re.M)
        st = re.search(r"^- 状态：(.*)$", body, flags=re.M)
        tasks[m.group(1)] = {
            "title": re.split(r"[（]", m.group(2).replace("`", ""))[0].strip(),
            "pre": re.findall(r"T-\d+", pre.group(1)) if pre else [],
            "done": re.findall(r"TC-\d+", done.group(1)) if done else [],
            "status": st.group(1).strip() if st else "",
        }
    cases = {}
    for m in re.finditer(r"^#{4,5}\s+(TC-\d+)\s+(.+?)\n(.*?)(?=^#{2,5}\s)", sec3.group(0) + "\n## END\n", flags=re.M | re.S):
        ex = re.search(r"^- 执行方式：(.*)$", m.group(3), flags=re.M)
        cases[m.group(1)] = {"title": m.group(2).replace("`", "").strip(), "exec": ex.group(1).strip() if ex else ""}
    level = {}

    def lv(t, stack=()):
        if t in level:
            return level[t]
        if t in stack or t not in tasks:
            return 0
        level[t] = 0 if not tasks[t]["pre"] else 1 + max(lv(p, stack + (t,)) for p in tasks[t]["pre"])
        return level[t]

    for t in tasks:
        lv(t)
    num = lambda x: int(re.search(r"\d+", x).group(0))
    out = ["| 批次 | 任务 | 说明 |", "|---|---|---|"]
    for n in sorted(set(level.values())):
        ts = sorted((t for t in tasks if level[t] == n), key=num)
        notes = []
        if n == 0:
            notes.append("无前置，可并行")
        for t in ts:
            m = re.match(r"受阻于\s*(D-\d+)", tasks[t]["status"])
            if m:
                notes.append(f"{t} 受阻于 {m.group(1)}，解除前不开始")
        out.append(f"| {n + 1} | " + "、".join(f"[{t}](#{t.lower()})" for t in ts) + " | " + "；".join(notes) + " |")
    out += ["", "| 任务 | 验收用例（标题） | 执行命令 |", "|---|---|---|"]
    for t in sorted(tasks, key=num):
        cs = tasks[t]["done"]
        cell = "<br>".join(f"[{c}](#{c.lower()}) {cases.get(c, {}).get('title', '')}" for c in cs)
        cmds = []
        for c in cs:
            for f in re.findall(r"-testFilter\s+(\w+)", cases.get(c, {}).get("exec", "")):
                if f not in cmds:
                    cmds.append(f)
        cmd = "、".join(f"`-testFilter {f}`" for f in cmds) or "见用例的执行方式"
        out.append(f"| [{t}](#{t.lower()}) {tasks[t]['title']} | {cell} | {cmd} |")
    return "\n".join(out)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("doc")
    ap.add_argument("--req", help="需求文档路径, 用于逐字摘句校验")
    ap.add_argument("--final", action="store_true", help="交付前检查: 草案期警告升级为错误")
    ap.add_argument("--root", help="仓库根目录, 用于核对证据链里的 [代码 path:line] 是否存在")
    ap.add_argument("--matrix", action="store_true", help="只打印应有的追溯矩阵")
    ap.add_argument("--linkify", action="store_true", help="原地给任务卡引用加标签和跳转链接、给条目加锚点（可重复执行）")
    ap.add_argument("--order", action="store_true", help="只打印开工批次表和每个任务的验收用例与命令表")
    args = ap.parse_args()

    if args.linkify:
        raw_doc = Path(args.doc).read_text(encoding="utf-8-sig")
        with open(args.doc, "w", encoding="utf-8", newline="\n") as fh:
            fh.write(linkify_text(raw_doc))
        print("已更新链接与锚点: " + args.doc)
        return 0
    if args.order:
        print(order_text(Path(args.doc).read_text(encoding="utf-8-sig")))
        return 0

    text = Path(args.doc).read_text(encoding="utf-8-sig")
    text = re.sub(r"<!--[\s\S]*?-->", "", text)
    lines = text.splitlines()
    req_norm = None
    req_lines = []
    has_ac_req = False
    if args.req:
        req_raw = Path(args.req).read_text(encoding="utf-8-sig")
        has_ac_req = bool(AC_RE.search(req_raw))
        req_norm = norm(req_raw)
        req_lines = [(norm(x), x) for x in req_raw.splitlines()]
    elif args.final:
        err("参数", "--final 必须同时提供 --req")
    else:
        warn("参数", "未提供 --req, 跳过原文逐字校验")

    soft = err if args.final else warn

    secs, order = parse_sections(lines)
    expected = [k for k, _, _ in SECTIONS]
    PLAN = any(re.match(r"^##\s+1[.．]\s*全景", ln) for ln in lines)  # 旧版章 1：编排表加三件套
    CLAR = any(re.match(r"^##\s+1[.．]\s*跨任务澄清", ln) for ln in lines)
    NEW = PLAN or CLAR
    if NEW and "D" not in secs:
        err("骨架", "缺少章节: 附录 D 待确认事项与决议")
    for key, _, name in SECTIONS:
        if key == "D":
            continue
        if key == "S":
            if key not in secs:
                soft("骨架", "缺少概览 (章 0 之前的 ## 概览)")
        elif key == "C":
            if key not in secs and "0" in secs:
                warn("骨架", "旧结构: 需求索引在章 0; 新文档应放附录 C")
            elif key not in secs:
                err("骨架", f"缺少章节: {name}")
        elif key not in secs:
            err("骨架", f"缺少章节: {name}")
    present = [k for k in order if k in expected]
    if present != [k for k in expected if k in present]:
        err("骨架", "章节顺序不是 概览,0,1,2,3,4,附录A,附录B,附录C,附录D")

    if "【填写" in text:
        err("占位符", "存在未填写的模板占位符【填写：…】")
    n_mark = text.count("【待确认")
    n_ch4 = len(re.findall(r"【待确认：章\s*4", text))
    if n_mark - n_ch4:
        soft("草案标记", f"仍有 {n_mark - n_ch4} 处【待确认：…】标记")
    if n_ch4:
        warn("草案标记", "章 4 仍为草稿，用户确认后删除标记（该标记只给警告，不阻止 --final）")

    aliases = {}
    if NEW and "代码基线" not in chr(10).join(secs.get("0", [])):
        warn("章0", "没有说明 [代码 path:line] 行号对应的基线版本 (如 `- 代码基线：分支 xxx，HEAD yyy`); 前面的任务改动同一文件后行号会漂移")
    for a, b in ALIAS_RE.findall(chr(10).join(secs.get("0", []))):
        aliases[a] = b

    # ---- 章 0: 需求索引 ----
    index = {}
    ac_map, ac_of, ac_side = {}, {}, {}
    idx_key = "C" if "C" in secs else "0"
    rows, found = parse_table(secs.get(idx_key, []), INDEX_HEADERS)
    if not found:
        err("需求索引", f"缺少需求索引表, 表头须含 {INDEX_HEADERS}")
    for r in rows:
        rid, cat, ex = r["编号"], r["类别"], r["原文摘句"]
        if not R_RE.fullmatch(rid):
            err(f"索引 {rid}", "编号格式应为 R-<章节号>-<序号>, 如 R-5.3-01")
            continue
        if rid in index:
            err(f"索引 {rid}", "编号重复")
        if cat not in CATEGORIES:
            err(f"索引 {rid}", f"类别 '{cat}' 不在 {sorted(CATEGORIES)}")
        if not norm(ex):
            err(f"索引 {rid}", "原文摘句为空")
        elif req_norm is not None and norm(ex) not in req_norm:
            err(f"索引 {rid}", f"原文摘句不是需求原文的逐字连续片段: {ex[:40]}")
        index[rid] = {"cat": cat, "ex": ex}
        acm = AC_RE.search(r.get("需求侧编号", ""))
        if cat == "验收" and acm:
            if acm.group(0) in ac_map:
                err(f"索引 {rid}", f"需求侧编号 {acm.group(0)} 与 {ac_map[acm.group(0)]} 重复")
            ac_map[acm.group(0)] = rid
            ac_of[rid] = acm.group(0)
            ac_side[acm.group(0)] = r.get("需求侧编号", "")
    missing_ac = [rid for rid, v in index.items() if v["cat"] == "验收" and rid not in ac_of]
    if missing_ac:
        if has_ac_req:
            err("需求索引", f"需求使用了 AC 编号，但这些验收条目的“需求侧编号”列没有写 AC 编号: {', '.join(missing_ac)}")
        else:
            warn("需求索引", "需求没有 AC 编号，用例只能引用内部 R 编号；建议先让需求方给验收加稳定的 AC 编号")

    # 需求里的 AC 清单必须逐条进入索引；已废止的 AC 要在索引里标明且不建用例
    req_ac = {}
    for _, raw in req_lines:
        dm = AC_DEF_RE.match(raw)
        if dm:
            if dm.group(1) in req_ac:
                err("需求索引", f"需求中重复定义了 {dm.group(1)}，AC 编号必须全文唯一")
            else:
                req_ac[dm.group(1)] = "已废止" in raw
    dep_rids = set()
    if has_ac_req and not req_ac:
        soft("需求索引", "需求里有 AC 编号，但没能提取出 AC 清单（期望格式：`- AC-01（…）：…`），无法核对索引是否完整")
    for a, dep in req_ac.items():
        if a not in ac_map:
            err("需求索引", f"需求中的 {a} 没有进入索引（验收条目的“需求侧编号”列须写 {a}；已废止的 AC 也要保留并标“已废止”）")
        elif dep:
            dep_rids.add(ac_map[a])
            if "已废止" not in ac_side.get(a, ""):
                err("需求索引", f"需求把 {a} 标为已废止，索引的“需求侧编号”列也要标“已废止”，且不生成用例")
        elif "已废止" in ac_side.get(a, ""):
            err("需求索引", f"索引把 {a} 标为已废止，但需求中它仍有效")
    if req_ac:
        for a in ac_map:
            if a not in req_ac:
                err("需求索引", f"索引里的 {a} 不在需求的 AC 清单中")

    def resolve_refs(text, loc):
        """把文本里的 R-x 和 AC-x 统一解析为 R 编号集合，并返回直接写 R 编号的验收条目。"""
        ids = set(R_RE.findall(text))
        for a in AC_RE.findall(text):
            if a in ac_map:
                ids.add(ac_map[a])
            else:
                err(loc, f"引用的验收编号 {a} 不在索引的“需求侧编号”中")
        return ids

    internal = {}
    rows, _ = parse_table(secs.get(idx_key, []), INTERNAL_HEADERS)
    for r in rows:
        iid = r["编号"]
        if not IA_RE.fullmatch(iid):
            err(f"实施验收 {iid}", "编号格式应为 IA-01")
            continue
        if iid in internal:
            err(f"实施验收 {iid}", "编号重复")
        if r["类别"] != "实施验收":
            err(f"实施验收 {iid}", "类别须为 实施验收")
        if not r["验收内容"].strip():
            err(f"实施验收 {iid}", "验收内容为空")
        internal[iid] = r["验收内容"]

    # ---- 章 1: 决议表 ----
    dec = {}
    dec_key = "D" if NEW else "1"
    dec_where = "附录D" if NEW else "章1"
    rows, found = parse_table(secs.get(dec_key, []), DECISION_HEADERS)
    if not found:
        err(dec_where, f"缺少决议表, 表头须含 {DECISION_HEADERS}")
    for r in rows:
        did = r["编号"]
        if not D_RE.fullmatch(did):
            err(f"决议 {did}", "编号格式应为 D-01")
            continue
        if did in dec:
            err(f"决议 {did}", "编号重复")
        if r["处置"] not in DISPOSITIONS:
            err(f"决议 {did}", f"处置 '{r['处置']}' 不在 {sorted(DISPOSITIONS)}")
        for h in DECISION_HEADERS:
            if not r[h].strip():
                err(f"决议 {did}", f"'{h}' 为空 (没有内容写 无)")
        rel = R_RE.findall(r["关联需求"])
        for x in rel:
            if x not in index:
                err(f"决议 {did}", f"关联需求 {x} 不在需求索引中")
        if len(r["决议或假设"]) > DECISION_MAX_CHARS:
            warn(f"决议 {did}", f"决议或假设 {len(r['决议或假设'])} 字, 超过 {DECISION_MAX_CHARS}; 只写结论, 机制细节移到任务卡实现要点")
        if NEW and r["处置"] == "已决定":
            warn(f"决议 {did}", "已决定的设计取舍应写进任务卡的“建议”，附录 D 只收需要有人确认的事（待定、默认假设、阻塞、回流变更）")
        dec[did] = {"disp": r["处置"], "rel": set(rel), "impact": r["影响"], "text": r["决议或假设"]}

    # ---- 章 2: 任务 ----
    tasks = {}
    task_fields = TASK_FIELDS_NEW if NEW else TASK_FIELDS
    groups_seen, cur_group = {}, None
    for ln in secs.get("2", []):
        if ln.startswith("### "):
            gm = GROUP_RE.match(ln[4:].strip())
            cur_group = gm.group(0) if gm else None
            if cur_group:
                groups_seen.setdefault(cur_group, [])
        m = re.match(r"^#{4,5}\s+(" + T_RE.pattern + r")\b", ln)
        if m and "." not in m.group(1):
            if cur_group:
                groups_seen[cur_group].append(m.group(1))
            elif NEW:
                err(f"任务 {m.group(1)}", "不在任何 ### M<n> / ### S<n> 分组标题之下")
    for tid, title, body in split_blocks(secs.get("2", []), T_RE):
        if tid in tasks:
            err(f"任务 {tid}", "编号重复")
        light = NEW and title.strip().startswith(LIGHT_TAG)
        f = parse_fields(body, task_fields + ["审阅重点"] + (["轻量判定"] if light else []))
        for name in (TASK_FIELDS_LIGHT if light else task_fields):
            if not f.get(name, "").strip():
                err(f"任务 {tid}", f"缺少或为空字段 '{name}' (没有内容写 无)")
        if light:
            judge = f.get("轻量判定", "")
            for q in LIGHT_QUESTIONS:
                if q not in judge:
                    err(f"任务 {tid}", f"轻量判定缺少 '{q}' (三问: {'、'.join(LIGHT_QUESTIONS)} 都要逐项作答)")
            scan = f.get("目标行为", "") + "\n" + f.get("改动位置", "")
            contract = [w for w in CONTRACT_WORDS if w in scan]
            if contract:
                warn(f"任务 {tid}", "标了 [轻量] 但出现契约类变化 " + "、".join(contract)
                     + "; 公开 API、线上协议字段的变化一律按完整任务卡写（读者包括其他团队，需要依据和兼容说明）")
            timing = [w for w in TIMING_WORDS if w in scan]
            if timing and not ("边界规则" in judge and "验证" in judge):
                warn(f"任务 {tid}", "标了 [轻量] 但涉及时序类变化 " + "、".join(timing)
                     + "; 要写轻量卡，须在轻量判定里写出“边界规则：…”和“验证：…”（确定性、用现有设施），写不出就按完整任务卡写")
            if "|---" in f.get("目标行为", ""):
                warn(f"任务 {tid}", "标了 [轻量] 但目标行为含多分支表，简短说明不够; 按完整任务卡写")
            if re.match(r"^(受阻于|基于假设)", f.get("状态", "").strip()):
                warn(f"任务 {tid}", "标了 [轻量] 但状态依赖未决事项; 确认它不会改变实现方式，否则按完整任务卡写")
        tasks[tid] = {"title": title, "f": f, "light": light}
    if "2" in secs and not tasks:
        err("章2", "没有任务卡 (格式: #### T-01 标题)")

    # ---- 章 3: 用例 ----
    cases = {}
    for cid, title, body in split_blocks(secs.get("3", []), TC_RE):
        if cid in cases:
            err(f"用例 {cid}", "编号重复")
        f = parse_fields(body, CASE_FIELDS)
        for name in CASE_FIELDS:
            if not f.get(name, "").strip():
                err(f"用例 {cid}", f"缺少或为空字段 '{name}'")
        cases[cid] = {"title": title, "f": f}
    if "3" in secs and not cases:
        err("章3", "没有测试用例 (格式: #### TC-01 标题)")

    # ---- 任务检查 ----
    for tid, t in tasks.items():
        f = t["f"]
        cover = sorted(resolve_refs(f.get("覆盖需求", ""), f"任务 {tid}"))
        t["cover"] = set(cover)
        if f.get("覆盖需求") and not cover:
            err(f"任务 {tid}", "覆盖需求中没有有效的需求编号")
        for r in cover:
            if r not in index:
                err(f"任务 {tid}", f"覆盖需求 {r} 不在需求索引中")
            elif index[r]["cat"] == "非目标":
                err(f"任务 {tid}", f"覆盖了非目标 {r}, 属于范围外扩")
        pre = f.get("前置任务", "").strip()
        t["pre"] = set(T_RE.findall(pre))
        if pre and pre != "无" and not t["pre"]:
            err(f"任务 {tid}", "前置任务应写 无 或任务编号")
        for p in t["pre"]:
            if p not in tasks:
                err(f"任务 {tid}", f"前置任务 {p} 不存在")
            elif p == tid:
                err(f"任务 {tid}", "前置任务包含自身")
        std = LINKED_RE.sub(lambda m: m.group(1), f.get("完成标准", ""))
        t["done"] = set(TC_RE.findall(std))
        word, ds = parse_status(f.get("状态", ""), "task")
        t["status"] = (word, ds)
        if f.get("完成标准") and not t["done"]:
            err(f"任务 {tid}", "完成标准必须引用已登记的测试用例编号 TC-xx；用例未决议时登记为受阻于 D-xx 的用例")
        residual = re.sub(r"[\s、，,。；;和及与（）()]", "", TC_RE.sub("", std))
        if residual:
            err(f"任务 {tid}", "完成标准只能写用例编号 TC-xx，判定文字写进用例的通过条件")
        for c in t["done"]:
            if c not in cases:
                err(f"任务 {tid}", f"完成标准引用的用例 {c} 不存在")
        if f.get("状态") and word is None:
            err(f"任务 {tid}", "状态须为: 可开工 / 受阻于 D-xx / 基于假设 D-xx")
        check_status_refs(f"任务 {tid}", word, ds, dec)
        pts = f.get("实现要点", "")
        n_pts = len(re.findall(r"^\s*-\s", pts, re.M))
        if len(pts) > POINTS_FLAT_CHARS and n_pts < 2:
            warn(f"任务 {tid}", f"实现要点 {len(pts)} 字且未分条; 改成 `  - ` 子列表, 一条一个要点")
        if len(pts) > POINTS_MAX_CHARS:
            warn(f"任务 {tid}", f"实现要点 {len(pts)} 字, 超过 {POINTS_MAX_CHARS}; 调研记录移到台账, 或拆任务")
        for key in ("目标行为", "实现要点", "建议"):
            body_text = f.get(key, "")
            if re.search(r"TODO|TBD", body_text):
                err(f"任务 {tid}", f"{key} 含 TODO/TBD")
            if re.search(r"待定|待决策", body_text):
                soft(f"任务 {tid}", f"{key} 含 待定/待决策, 应改用状态和决议编号表达")
    for tid, t in tasks.items():
        f = t["f"]
        behavior = f.get("目标行为", "")
        tcol = None
        for ln in behavior.split("\n"):
            s_ = ln.strip()
            if not s_.startswith("|"):
                tcol = None
                continue
            cells = _raw_cells(s_)
            if "对应用例" in cells:
                tcol = cells.index("对应用例")
                continue
            if tcol is None or set(s_) <= set("|-: "):
                continue
            cell = LINKED_RE.sub(lambda m: m.group(1), cells[tcol] if tcol < len(cells) else "")
            ids = TC_RE.findall(cell)
            if not ids:
                warn(f"任务 {tid}", "目标行为表里有一行没有对应用例: " + LINKED_RE.sub(lambda m: m.group(1), cells[0])[:30])
            for c in ids:
                if c not in cases:
                    err(f"任务 {tid}", f"目标行为表引用的用例 {c} 不存在")
        long_n = 0
        for key in ("目标行为", "实现要点"):
            for ln in f.get(key, "").split("\n"):
                s_ = ln.strip()
                if s_.startswith("|") or not re.match(r"^-\s", s_):
                    continue
                if len(re.sub(r"`[^`]*`", "", s_)) > BULLET_MAX_CHARS or s_.count("；") >= 3:  # 标识符清单不算长句
                    long_n += 1
        if long_n:
            warn(f"任务 {tid}", f"{long_n} 条要点过长（超过 {BULLET_MAX_CHARS} 字）或含 3 个以上分号; 拆成一条一个意思")
        n_bul = len(re.findall(r"^\s*-\s", f.get("实现要点", ""), re.M))
        if n_bul > POINTS_MAX_COUNT:
            warn(f"任务 {tid}", f"实现要点 {n_bul} 条, 超过 {POINTS_MAX_COUNT}; 先判断是否该拆任务")
        if NEW and not t.get("light") and not f.get("审阅重点") and ("|---" in behavior or n_bul >= 3):
            warn(f"任务 {tid}", "有分支表或较多实现要点, 建议用 `- 审阅重点：` 写出审阅的人该盯的地方")
    for tid, t in tasks.items():
        word, ds = t["status"]
        deps = {}
        for r in t["cover"]:
            if r in index and index[r]["cat"] == "待定":
                deps.update({d: v["disp"] for d, v in dec.items() if r in v["rel"]})
        ref_text = t["f"].get("实现要点", "") + chr(10) + t["f"].get("建议", "")
        for d in D_RE.findall(ref_text):
            if d in dec:
                deps[d] = dec[d]["disp"]
            else:
                err(f"任务 {tid}", f"实现要点或建议引用的决议 {d} 不存在")
        for d, disp in deps.items():
            if disp in ("阻塞", "回流变更") and not (word == "受阻于" and d in ds):
                err(f"任务 {tid}", f"依赖的决议 {d} 为{disp}, 状态必须写 受阻于 {d}")
            elif disp == "默认假设" and word == "可开工":
                err(f"任务 {tid}", f"依赖的决议 {d} 为默认假设, 状态必须写 基于假设 {d}")
            elif disp == "默认假设" and word == "基于假设" and d not in ds:
                err(f"任务 {tid}", f"依赖的决议 {d} 为默认假设, 状态必须写 基于假设 {d}")
    # 循环依赖与阻塞传播
    visiting, done_set = set(), set()

    def dfs(n, path):
        if n in done_set:
            return
        if n in visiting:
            err("任务依赖", "存在循环依赖: " + " -> ".join(path + [n]))
            return
        visiting.add(n)
        for p in tasks.get(n, {}).get("pre", ()):
            if p in tasks:
                dfs(p, path + [n])
        visiting.discard(n)
        done_set.add(n)

    for tid in tasks:
        dfs(tid, [])

    def blocked(n, seen):
        if n in seen or n not in tasks:
            return None
        if tasks[n]["status"][0] == "受阻于":
            return n
        for p in tasks[n]["pre"]:
            b = blocked(p, seen | {n})
            if b:
                return b
        return None

    for tid, t in tasks.items():
        if t["status"][0] == "受阻于":
            continue
        for p in t["pre"]:
            b = blocked(p, {tid})
            if b:
                err(f"任务 {tid}", f"前置任务 {p} 经由 {b} 受阻, 本任务状态须写 受阻于 D-xx")
                break

    def keep_tag(rid):
        """需求验收行里的 [长期]/[临时] 标签; 找不到返回 None。"""
        n = norm(index[rid]["ex"])
        for nl, raw in req_lines:
            if n and n in nl:
                m = re.search(r"\[(长期|临时)(?:·[^\]]*)?\]", raw)
                if m:
                    return m.group(1)
        return None

    # ---- 用例检查 ----
    for cid, c in cases.items():
        f = c["f"]
        cover = resolve_refs(f.get("覆盖验收", ""), f"用例 {cid}")
        cover_ia = set(IA_RE.findall(f.get("覆盖验收", "")))
        if has_ac_req:
            used_r = [r for r in R_RE.findall(f.get("覆盖验收", "")) if r in ac_of]
            if used_r:
                soft(f"用例 {cid}", f"覆盖验收应写原始 AC 编号（{', '.join(ac_of[r] for r in used_r)}），不写内部编号 {', '.join(used_r)}")
        c["cover"] = cover
        c["cover_ia"] = cover_ia
        if f.get("覆盖验收") and not cover and not cover_ia:
            err(f"用例 {cid}", "覆盖验收中没有有效的需求编号或实施验收编号")
        for r in cover:
            if r in dep_rids:
                err(f"用例 {cid}", f"{ac_of.get(r, r)} 已废止，不应生成用例")
            if r not in index:
                err(f"用例 {cid}", f"覆盖验收 {r} 不在需求索引中")
            elif index[r]["cat"] != "验收":
                err(f"用例 {cid}", f"{r} 的类别是 {index[r]['cat']}, 不是验收")
        for i in cover_ia:
            if i not in internal:
                err(f"用例 {cid}", f"覆盖实施验收 {i} 不在实施内部验收表中")
        quote = norm(f.get("验收原文", ""))
        if quote and cover:
            if req_norm is not None and quote not in req_norm:
                err(f"用例 {cid}", "验收原文不是需求原文的逐字连续片段 (不得新增需求没有的验收门槛)")
            linked = [index[r]["ex"] for r in cover if r in index]
            if linked and not any(norm(e) in quote or quote in norm(e) for e in linked):
                warn(f"用例 {cid}", "验收原文与所覆盖编号的索引摘句不一致")
        if f.get("层级") and f["层级"].strip() not in LEVELS:
            err(f"用例 {cid}", f"层级 '{f['层级']}' 不在 {sorted(LEVELS)}")
        word, ds = parse_status(f.get("状态", ""), "case")
        if f.get("状态") and word is None:
            err(f"用例 {cid}", "状态须为: 可执行 / 待阈值 D-xx / 受阻于 D-xx / 基于假设 D-xx")
        check_status_refs(f"用例 {cid}", word, ds, dec)
        keep = f.get("留存", "").strip()
        km = re.match(r"(长期|临时)", keep)
        if keep and not km:
            err(f"用例 {cid}", "留存须以 长期 或 临时 开头 (长期=可重复验证并保留, 可写 长期·人工; 临时=通过并记录结论后删除脚本, AC 保留)")
        elif km:
            tags = {keep_tag(r) for r in cover if r in index} - {None}
            if len(tags) == 1 and km.group(1) not in tags:
                err(f"用例 {cid}", f"留存 {km.group(1)} 与需求验收标签 {tags.pop()} 不一致")
            if km.group(1) == "长期" and f.get("层级", "").strip() == "联调":
                warn(f"用例 {cid}", "联调用例通常为临时; 若要长期保留请确认可在 CI 重复执行")
        pc = f.get("通过条件", "")
        if pc and any(v in pc for v in VAGUE):
            soft(f"用例 {cid}", "通过条件含无法判定的表述 (如 正常工作/符合预期), 应写可观测的判定")

    # ---- 覆盖检查 ----
    referenced = set()
    for t in tasks.values():
        referenced |= t["cover"]
    for c in cases.values():
        referenced |= c["cover"]
    for v in dec.values():
        referenced |= v["rel"]
    for rid, v in index.items():
        cat = v["cat"]
        if cat == "功能" and not any(rid in t["cover"] for t in tasks.values()):
            err(f"覆盖 {rid}", "功能没有任何任务覆盖")
        elif cat == "验收" and rid not in dep_rids and not any(rid in c["cover"] for c in cases.values()):
            err(f"覆盖 {rid}", "验收没有任何测试用例覆盖")
        elif cat == "待定" and not any(rid in d["rel"] for d in dec.values()):
            err(f"覆盖 {rid}", "待定项没有决议表条目")
        elif cat == "风险" and rid not in referenced:
            err(f"覆盖 {rid}", "风险没有被任何任务、用例或决议引用 (缓解措施必须落到具体任务、用例或决议)")
        elif cat in ("目标", "约束", "边界") and rid not in referenced:
            warn(f"覆盖 {rid}", f"{cat}没有被任何任务、用例或决议引用")
    for iid in internal:
        if not any(iid in c.get("cover_ia", set()) for c in cases.values()):
            err(f"覆盖 {iid}", "实施验收没有任何测试用例覆盖")
    covered_cases = set()
    for t in tasks.values():
        covered_cases |= t["done"]
    for cid in cases:
        if cid not in covered_cases:
            warn(f"用例 {cid}", "没有任何任务的完成标准引用它")
    for did, v in dec.items():
        for x in T_RE.findall(v["impact"]):
            if x not in tasks:
                err(f"决议 {did}", f"影响中的任务 {x} 不存在")
        for x in TC_RE.findall(v["impact"]):
            if x not in cases:
                err(f"决议 {did}", f"影响中的用例 {x} 不存在")
    b_text = "\n".join(secs.get("B", []))
    for did, v in dec.items():
        if v["disp"] == "回流变更" and did not in D_RE.findall(b_text):
            err(f"决议 {did}", "处置为回流变更, 但附录 B 没有对应的需求变更请求")

    # ---- 章 1、2 只记决议与任务: 无派生表、无决议说明、无过程标注; 附录 B 同样无过程标注 ----
    for key in (("D", "2", "B") if NEW else ("1", "2", "B")):
        body_lines = secs.get(key, [])
        n_tables = sum(1 for i, ln in enumerate(body_lines[:-1])
                       if ln.strip().startswith("|") and SEP_RE.match(body_lines[i + 1]))
        if key in ("1", "D") and n_tables > 1:
            soft("附录D" if key == "D" else "章1", f"除决议表外还有 {n_tables - 1} 个表格, 派生汇总表应删除, 只记决议")
        for ln in body_lines:
            if key in ("1", "D") and re.match(r"^#{3,5}\s*决议说明", ln):
                soft("附录D" if key == "D" else "章1", "含“决议说明”段落, 展开内容应写进任务卡的实现要点, 决议行只写结论")
            if PROCESS_RE.search(ln):
                where = {"B": "附录B", "D": "附录D"}.get(key, f"章{key}")
                soft(where, f"含过程标注: {ln.strip()[:40]}; 确认来源不写进决议、任务或变更请求")

    if CLAR:
        # ---- 章 1: 跨任务澄清（只收会改变任务划分的问题与需求冲突；没有就写“无”） ----
        req_groups = []
        for _, raw in req_lines:
            gm = re.match(r"^\|\s*(M\d+)\s*\|", raw.strip())
            if gm:
                req_groups.append(gm.group(1))
        body1 = [x for x in secs.get("1", []) if x.strip() and not x.strip().startswith("<!--")]
        q_rows, q_found = parse_table(secs.get("1", []), CLAR_HEADERS)
        if q_found:
            for r in q_rows:
                qid = r["编号"].strip()
                if not re.fullmatch(r"Q-\d+", qid):
                    err(f"澄清 {qid}", "编号格式应为 Q-01")
                    continue
                if r["类型"].strip() not in CLAR_TYPES:
                    err(f"澄清 {qid}", f"类型须为 {sorted(CLAR_TYPES)}")
                for h in CLAR_HEADERS:
                    if not r[h].strip():
                        err(f"澄清 {qid}", f"列 '{h}' 为空")
                for x in T_RE.findall(r["影响的任务"]):
                    if x not in tasks:
                        err(f"澄清 {qid}", f"影响的任务 {x} 不存在")
                if r["类型"].strip() == "划分分叉" and not T_RE.findall(r["影响的任务"]):
                    err(f"澄清 {qid}", "划分分叉必须写明影响哪些任务（答案不同，哪些任务会不同）")
                if re.search(r"待回答|待定", r["结论"]):
                    soft(f"澄清 {qid}", "结论仍是待回答；章 1 在交付时应已有结论，没有结论的事改记为附录 D 的阻塞项")
        elif not any(re.fullmatch(r"\W*无\W*", x.strip()) or x.strip().startswith("无") for x in body1):
            err("章1", f"章 1 要么写“无”，要么给出澄清表, 表头须含 {CLAR_HEADERS}")
        for g in req_groups:
            if g not in groups_seen or not groups_seen[g]:
                err("覆盖", f"需求主任务 {g} 在章 2 没有 `### {g}` 分组或分组下没有任务")
        for tid, t in tasks.items():
            check_evidence(f"任务 {tid}", t["f"].get("证据链", ""), index, aliases, args.root, soft, ac_map)

    if PLAN:
        # ---- 章 1（旧版）: 全景与编排 ----
        req_groups = []
        for _, raw in req_lines:
            gm = re.match(r"^\|\s*(M\d+)\s*\|", raw.strip())
            if gm:
                req_groups.append(gm.group(1))
        plan_rows, plan_found = parse_table(secs.get("1", []), PLAN_HEADERS)
        if not plan_found:
            err("章1", f"缺少编排表, 表头须含 {PLAN_HEADERS}")
        plan_ids, plan_tasks = {}, set()
        for r in plan_rows:
            pid = r["编号"].strip()
            if not GROUP_RE.fullmatch(pid):
                err(f"编排 {pid}", "编号应为 M<n>（需求主任务）或 S<n>（共享件）")
                continue
            if pid in plan_ids:
                err(f"编排 {pid}", "编号重复")
            ts = set(T_RE.findall(r["展开为任务"]))
            if not ts:
                err(f"编排 {pid}", "展开为任务 里没有任务编号")
            plan_tasks |= ts
            plan_ids[pid] = {"pre": set(GROUP_RE.findall(r["前置"]))}
        for pid, v in plan_ids.items():
            for p in v["pre"]:
                if p not in plan_ids:
                    err(f"编排 {pid}", f"前置 {p} 不在编排表中")
        # 编排顺序无环
        seen_g, stack_g = set(), set()

        def gdfs(n, path):
            if n in seen_g:
                return
            if n in stack_g:
                err("编排依赖", "存在循环依赖: " + " -> ".join(path + [n]))
                return
            stack_g.add(n)
            for p in plan_ids.get(n, {}).get("pre", ()):
                gdfs(p, path + [n])
            stack_g.discard(n)
            seen_g.add(n)

        for pid in plan_ids:
            gdfs(pid, [])
        for g in req_groups:
            if g not in plan_ids:
                err("编排", f"需求主任务 {g} 没有出现在编排表中")
            if g not in groups_seen or not groups_seen[g]:
                err("编排", f"需求主任务 {g} 在章 2 没有 `### {g}` 分组或分组下没有任务")
        for pid in plan_ids:
            if pid not in groups_seen or not groups_seen[pid]:
                err("编排", f"编排表中的 {pid} 在章 2 没有对应分组或分组下没有任务")
        for tid in tasks:
            if "." in tid:
                continue
            if tid not in plan_tasks:
                err(f"任务 {tid}", "没有出现在编排表的“展开为任务”中")
        for tid in plan_tasks:
            if tid not in tasks:
                err("编排", f"编排表引用的任务 {tid} 不存在")
        # 编排说明: 每个编排项三件套
        for pid, title, body in split_blocks(secs.get("1", []), GROUP_RE):
            f = parse_fields(body, PLAN_FIELDS)
            for name in PLAN_FIELDS:
                if not f.get(name, "").strip():
                    err(f"编排说明 {pid}", f"缺少或为空字段 '{name}'")
            check_evidence(f"编排说明 {pid}", f.get("证据链", ""), index, aliases, args.root, soft, ac_map)
        explained = {pid for pid, _, _ in split_blocks(secs.get("1", []), GROUP_RE)}
        for pid in plan_ids:
            if pid not in explained:
                err("编排说明", f"编排项 {pid} 缺少 `#### {pid}` 说明块（为什么、证据链、建议）")
        # 任务卡三件套的证据链
        for tid, t in tasks.items():
            check_evidence(f"任务 {tid}", t["f"].get("证据链", ""), index, aliases, args.root, soft, ac_map)

    if "S" in secs:
        ov_lines = [x for x in secs["S"] if x.strip()]
        ov = "\n".join(secs["S"])
        if len(ov_lines) > OVERVIEW_MAX_LINES:
            warn("概览", f"{len(ov_lines)} 行, 超过 {OVERVIEW_MAX_LINES}; 概览只引用编号, 不复述正文")
        for pat, pool, nm in ((T_RE, tasks, "任务"), (D_RE, dec, "决议"), (TC_RE, cases, "用例")):
            for x in sorted(set(pat.findall(ov))):
                if x not in pool:
                    err("概览", f"引用的{nm} {x} 不存在")
        cr_ids = sorted(set(re.findall(r"CR-\d+", b_text)))
        for x in sorted(set(re.findall(r"CR-\d+", ov))):
            if x not in cr_ids:
                err("概览", f"引用的变更请求 {x} 不在附录 B 中")
        ov_d = set(D_RE.findall(ov))
        for did, v in dec.items():
            if v["disp"] in ("阻塞", "回流变更") and did not in ov_d:
                soft("概览", f"{v['disp']}决议 {did} 未在概览中列出")
        for x in cr_ids:
            if x not in ov:
                soft("概览", f"变更请求 {x} 未在概览中列出")
        if PLAN and tasks and not T_RE.findall(ov):
            soft("概览", "没有按任务编号列出阶段与任务分布")

    # ---- 启发式警告: 可读性、规模、做多与降级 ----
    live_ac = [a for a in ac_map if not req_ac.get(a)] if req_ac else list(ac_map)
    if tasks and live_ac:
        if len(tasks) > SCALE_TASK_RATIO * len(live_ac):
            warn("规模", f"任务 {len(tasks)} 个, 超过 AC 数 {len(live_ac)} 的 {SCALE_TASK_RATIO} 倍; 检查是否拆得过碎、能否合并")
        if len(cases) > SCALE_CASE_RATIO * len(live_ac):
            warn("规模", f"用例 {len(cases)} 个, 超过 AC 数 {len(live_ac)} 的 {SCALE_CASE_RATIO} 倍; 检查是否有重复或没有 AC 支撑的用例")
    if "S" in secs and tasks:
        ov_all = "\n".join(secs["S"])
        shown = [t for t, v in tasks.items() if v["title"].strip() and v["title"].strip()[:6] in ov_all]
        if len(shown) * 2 < len(tasks):
            warn("概览", "概览没有列出任务标题和一句话说明, 需求方只看到编号; 每个任务写成“T-xx 标题: 得到什么结果”")

    def method_symbols(text):
        out = set()
        for tok in re.findall(r"`([^`]+)`", text):
            tok = tok.strip()
            call = tok.endswith("()")
            tok = tok.rstrip("()")
            if "/" in tok or " " in tok:
                continue
            last = tok.split(".")[-1]
            if re.fullmatch(r"[A-Z]\w*", last) and (last.endswith("Async") or "." in tok or call):
                out.add(last)
        return out

    for tid, t in tasks.items():
        mine = method_symbols(t["f"].get("改动位置", ""))
        for p in t["pre"]:
            if p in tasks:
                shared = mine & method_symbols(tasks[p]["f"].get("改动位置", ""))
                if shared:
                    warn(f"任务 {tid}", f"与前置任务 {p} 改同一处 ({', '.join(sorted(shared))}) 且串行依赖; 规则会分散, 考虑合并")
        if "[超出需求]" in t["f"].get("目标行为", "") + t["f"].get("建议", "") + t["f"].get("实现要点", ""):
            soft(f"任务 {tid}", "含 [超出需求] 标记: 没有需求来源的行为不进任务, 改在附录 B 提交变更请求")
    for did, v in dec.items():
        if v["disp"] == "默认假设" and any(r in ac_of for r in v["rel"]) and WEAKEN_RE.search(v.get("text", "")):
            warn(f"决议 {did}", "默认假设关联到 AC 且含“沿用/不新增/不做”等措辞: 确认它没有把 AC 的字面要求改弱, 否则走澄清或变更请求")
    for cid, c in cases.items():
        body_c = c["f"].get("步骤与输入", "") + c["f"].get("通过条件", "")
        if SMELL_CASE_RE.search(body_c):
            warn(f"用例 {cid}", "含源码文本扫描/反射/压力类做法: 确认有 AC 原文要求, 否则删除或改为确定性用例")

    if "4" in secs:
        body4 = "\n".join(secs["4"])
        if not body4.strip():
            err("章4", "实施验收与出口标准为空")
        for x in sorted(set(TC_RE.findall(body4))):
            if x not in cases:
                err("章4", f"引用的用例 {x} 不存在")
        for x in sorted(set(D_RE.findall(body4))):
            if x not in dec:
                err("章4", f"引用的决议 {x} 不存在")
        for x in sorted(set(IA_RE.findall(body4))):
            if x not in internal:
                err("章4", f"引用的实施验收 {x} 不存在")
        for x in sorted(set(AC_RE.findall(body4))):
            if x not in ac_map:
                err("章4", f"引用的验收编号 {x} 不在索引的“需求侧编号”中")
        for x in sorted(set(R_RE.findall(body4))):
            if x not in index:
                err("章4", f"引用的需求 {x} 不在需求索引中")
        for x in sorted(set(re.findall(r"CR-\d+", body4))):
            if x not in b_text:
                err("章4", f"引用的变更请求 {x} 不在附录 B 中")

    # ---- 开工顺序与验收闭环 ----
    order_ids = list(tasks)
    for tid in order_ids:
        for p in tasks[tid].get("pre", ()):
            if p in tasks and order_ids.index(p) > order_ids.index(tid):
                soft(f"任务 {tid}", f"前置任务 {p} 在文档里排在它后面; 章 2 要按依赖顺序排列并按此顺序编号")
    if NEW and "2" in secs and tasks:
        pre_lines = []
        for ln in secs["2"]:
            if re.match(r"^###\s", ln):
                break
            pre_lines.append(ln)
        pre_text = "\n".join(pre_lines)
        if "开工顺序" not in pre_text:
            soft("章2", "章 2 开头缺少“开工顺序与每个任务的验收”（可用 --order 生成批次表和验收表）")
        else:
            missing = [t for t in tasks if t not in pre_text]
            if missing:
                soft("章2", f"开工顺序与验收表没有列出任务: {', '.join(missing)}")
    if "4" in secs and NEW and not re.search(r"^###\s+4\.4", "\n".join(secs["4"]), flags=re.M):
        soft("章4", "缺少 4.4 验收步骤与记录（验收记录位置、收口顺序、用例失败的分类处理）")

    # ---- 追溯矩阵（验收类的行以原始 AC 编号为键，附证据位置与状态供验收环节填写）----
    expected_matrix, label_rid = {}, {}
    for rid in index:
        direct_cases = {c for c, v in cases.items() if rid in v["cover"]}
        ts = {t for t, v in tasks.items() if rid in v["cover"] or v["done"] & direct_cases}
        cs = set(direct_cases)
        for t, v in tasks.items():
            if rid in v["cover"]:
                cs |= v["done"] & set(cases)
        if ts or cs:
            label = ac_of.get(rid, rid)
            expected_matrix[label] = (ts, cs)
            label_rid[label] = rid

    def keyfn(x):
        return [int(n) for n in re.findall(r"\d+", x)]

    if args.matrix:
        print("| 需求编号 | 需求条目 | 任务 | 用例 | 证据位置 | 状态 |")
        print("|---|---|---|---|---|---|")
        for label in sorted(expected_matrix, key=lambda x: (0 if x in ac_map else 1, keyfn(x))):
            ts, cs = expected_matrix[label]
            rid = label_rid[label]
            is_ac = rid in ac_of
            item = rid if is_ac else "-"
            evidence = "待验收环节填写" if index[rid]["cat"] == "验收" else "-"
            status = "未验证" if index[rid]["cat"] == "验收" else "-"
            print(f"| {label} | {item} | {'、'.join(sorted(ts, key=keyfn)) or '无'} | {'、'.join(sorted(cs, key=keyfn)) or '无'} | {evidence} | {status} |")
        return 0

    rows, found = parse_table(secs.get("A", []), MATRIX_HEADERS)
    if not found:
        err("附录A", f"缺少追溯矩阵, 表头须含 {MATRIX_HEADERS}; 可用 --matrix 生成")
    else:
        actual, actual_item = {}, {}
        for r in rows:
            key = r["需求编号"]
            if key in actual:
                err(f"附录A {key}", "矩阵行重复")
            actual[key] = (set(T_RE.findall(r["任务"])), set(TC_RE.findall(r["用例"])))
            actual_item[key] = r.get("需求条目")
        for rid, (ts, cs) in expected_matrix.items():
            if rid not in actual:
                err(f"附录A {rid}", "缺少该需求编号的矩阵行")
            elif actual[rid] != (ts, cs):
                err(f"附录A {rid}", f"与正文不一致, 应为 任务={sorted(ts)} 用例={sorted(cs)}")
        for rid in actual:
            if rid not in expected_matrix:
                warn(f"附录A {rid}", "矩阵行对应的需求编号没有任何任务或用例")
        for label, item in actual_item.items():
            if item is None or label not in label_rid:
                continue
            want = label_rid[label] if label in ac_map else "-"
            if item.strip() != want:
                err(f"附录A {label}", f"“需求条目”列应为 {want}，实际为 {item.strip() or '空'}")
        if has_ac_req and rows and not ("证据位置" in rows[0] and "状态" in rows[0]):
            soft("附录A", "矩阵缺少“证据位置”“状态”列（验收环节的交接结构），请用 --matrix 重新生成")

    for line in errors + warns:
        print(line)
    print(f"\n结果: {len(errors)} 个错误, {len(warns)} 个警告"
          f" | 索引 {len(index)} 条, 决议 {len(dec)} 条, 任务 {len(tasks)} 个, 用例 {len(cases)} 个")
    return 1 if errors else 0


def check_evidence(loc, text, index, aliases, root, soft, ac_map=None):
    """证据链: 至少一条需求依据和一条现状依据; 需求编号存在; 代码路径可核对。"""
    if not text.strip():
        return
    if not EVIDENCE_REQ_RE.search(text):
        err(loc, "证据链缺少需求依据, 应含 [需求 R-x-xx] 或 [需求 AC-xx]")
    if not EVIDENCE_OTHER_RE.search(text):
        err(loc, "证据链缺少现状依据, 应含 [代码 path:line]、[协议]、[设计]、[推断] 或 [待实测]")
    for rid in R_RE.findall(text):
        if rid not in index:
            err(loc, f"证据链引用的需求 {rid} 不在需求索引中")
    for a in AC_RE.findall(text):
        if ac_map is not None and a not in ac_map:
            err(loc, f"证据链引用的验收编号 {a} 不在索引的“需求侧编号”中")
    if root:
        base = Path(root)
        for m in EVIDENCE_CODE_RE.finditer(text):
            path = m.group(1)
            for a, b in aliases.items():
                if path.startswith(a):
                    path = b + path[len(a):]
                    break
            p = base / path
            if not p.exists():
                soft(loc, f"证据链里的代码路径不存在: {m.group(1)}")
                continue
            if m.group(2) and p.is_file():
                try:
                    n = len(p.read_text(encoding="utf-8-sig", errors="ignore").splitlines())
                except OSError:
                    continue
                last = int(m.group(3) or m.group(2))
                if last > n:
                    soft(loc, f"证据链里的行号超出文件长度: {m.group(1)}:{m.group(2)}（共 {n} 行）")


def check_status_refs(loc, word, ds, dec):
    if word in ("受阻于", "基于假设", "待阈值") and not ds:
        err(loc, f"状态 '{word}' 必须带决议编号 D-xx")
    for d in ds:
        if d not in dec:
            err(loc, f"状态引用的决议 {d} 不存在")
            continue
        disp = dec[d]["disp"]
        if word == "受阻于" and disp not in ("阻塞", "回流变更"):
            err(loc, f"状态受阻于 {d}, 但该决议处置为 {disp}, 不是阻塞或回流变更")
        if word == "基于假设" and disp != "默认假设":
            err(loc, f"状态基于假设 {d}, 但该决议处置为 {disp}, 不是默认假设")
        if word == "待阈值" and disp == "已决定":
            err(loc, f"状态待阈值 {d}, 但该决议已决定")


if __name__ == "__main__":
    sys.exit(main())
