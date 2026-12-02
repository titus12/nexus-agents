"""Repeatable retrieval evaluation against a running Nexus.

Metrics are computed on the markdown an agent actually reads: distinct files in order of appearance,
map targets first, then raw hits. A query is a hit@k when any expected file is within the first k files.

  python tools/retrieval_eval/eval.py run --endpoint http://127.0.0.1:8766 --out-json new.json --out-md new.md
  python tools/retrieval_eval/eval.py compare base.json new.json --out-md compare.md
  python tools/retrieval_eval/eval.py check-truth --repo <project root>
"""
import argparse
import json
import re
import statistics
import time
import urllib.parse
import urllib.request
from pathlib import Path

HERE = Path(__file__).parent
KS = (5, 10, 20)
MAP_TARGET = re.compile(r"^- `([^`:]+?)(?:::[^`]*)?`")
RAW_HEADING = re.compile(r"^### (?:\S+ · )?(.+?):\d+-\d+\s*$")


def load_queries(path):
    data = json.loads(Path(path).read_text(encoding="utf-8"))
    return data["project"], data["queries"]


def retrieve(endpoint, project, query, max_tokens=6000):
    params = urllib.parse.urlencode({"q": query, "mode": "context", "maxTokens": str(max_tokens)})
    url = f"{endpoint}/api/projects/{project}/knowledge/retrieve?{params}"
    started = time.perf_counter()
    with urllib.request.urlopen(url, timeout=60) as response:
        payload = json.load(response)
    return payload, (time.perf_counter() - started) * 1000


def ordered_files(markdown):
    """Distinct files in reading order, with the section each first appeared in."""
    section, seen, files = None, set(), []
    for line in markdown.splitlines():
        if line.startswith("## "):
            section = {"## 地图命中": "map", "## 原文命中": "raw"}.get(line.strip())
            continue
        match = MAP_TARGET.match(line) if section == "map" else RAW_HEADING.match(line) if section == "raw" else None
        if not match:
            continue
        path = match.group(1).replace("\\", "/")
        if path not in seen:
            seen.add(path)
            files.append((path, section))
    return files


def first_rank(files, expect, section=None):
    wanted = [e.lower() for e in expect]
    for index, (path, origin) in enumerate(files, start=1):
        if section and origin != section:
            continue
        lowered = path.lower()
        if any(lowered == e or lowered.endswith("/" + e) for e in wanted):
            return index
    return None


def evaluate(endpoint, queries, project, repeat):
    rows, latencies = [], []
    for item in queries:
        times = []
        for _ in range(repeat):
            payload, elapsed = retrieve(endpoint, project, item["q"])
            times.append(elapsed)
        latencies.extend(times)
        markdown = payload.get("loadedKnowledgeMarkdown", "")
        files = ordered_files(markdown)
        searched = (payload.get("diagnostics") or {}).get("searched") or [{}]
        hits = searched[0].get("hits", {})
        rank = first_rank(files, item["expect"])
        map_files = [f for f in files if f[1] == "map"]
        rows.append({
            "id": item["id"], "kind": item["kind"], "q": item["q"], "holdout": bool(item.get("holdout")),
            "rank": rank,
            "map_rank": first_rank(map_files, item["expect"]),
            "map_hits": hits.get("knowledge", 0), "raw_hits": hits.get("raw", 0),
            "zero": hits.get("knowledge", 0) + hits.get("raw", 0) == 0,
            "tokens": (payload.get("tokenBudget") or {}).get("usedTokens", 0),
            "latency_ms": round(statistics.median(times), 1),
            "top": [p.split("/")[-1] for p, _ in files[:3]],
        })
    return rows, latencies


def summarize(rows, latencies):
    summary = {"queries": len(rows), "zero_hit": sum(r["zero"] for r in rows),
               "tokens_median": statistics.median(r["tokens"] for r in rows),
               "latency_p95_ms": round(sorted(latencies)[max(0, int(len(latencies) * 0.95) - 1)], 1)}
    for k in KS:
        summary[f"recall@{k}"] = round(sum(1 for r in rows if r["rank"] and r["rank"] <= k) / len(rows), 3)
    summary["map_recall@5"] = round(sum(1 for r in rows if r["map_rank"] and r["map_rank"] <= 5) / len(rows), 3)
    return summary


def cmd_run(args):
    project, queries = load_queries(args.queries)
    rows, latencies = evaluate(args.endpoint.rstrip("/"), queries, args.project or project, args.repeat)
    result = {"endpoint": args.endpoint, "summary": summarize(rows, latencies), "rows": rows}
    by_kind = {}
    for row in rows:
        by_kind.setdefault(row["kind"], []).append(row)
    result["by_kind"] = {kind: summarize(items, [r["latency_ms"] for r in items]) for kind, items in by_kind.items()}
    holdout = [r for r in rows if r["holdout"]]
    result["holdout"] = summarize(holdout, [r["latency_ms"] for r in holdout]) if holdout else None
    if args.out_json:
        Path(args.out_json).write_text(json.dumps(result, ensure_ascii=False, indent=2), encoding="utf-8")
    text = render_run(result)
    if args.out_md:
        Path(args.out_md).write_text(text, encoding="utf-8")
    print(text)


def render_run(result):
    lines = ["| 查询 | 类别 | 首个命中名次 | 地图名次 | 零命中 | token | 前三个文件 |", "|---|---|---|---|---|---|---|"]
    for r in result["rows"]:
        lines.append(f"| {r['q'][:30]} | {r['kind']} | {r['rank'] or '-'} | {r['map_rank'] or '-'} | {'是' if r['zero'] else ''} | {r['tokens']} | {', '.join(r['top'])} |")
    lines += ["", "```json", json.dumps(result["summary"], ensure_ascii=False, indent=2), "```"]
    return "\n".join(lines)


def cmd_compare(args):
    base, new = (json.loads(Path(p).read_text(encoding="utf-8")) for p in (args.base, args.new))
    lines = ["| 指标 | 基线 | 新版 |", "|---|---|---|"]
    for key in base["summary"]:
        lines.append(f"| {key} | {base['summary'][key]} | {new['summary'][key]} |")
    if base.get("holdout") and new.get("holdout"):
        for key in ("recall@5", "zero_hit"):
            lines.append(f"| 留出集 {key} | {base['holdout'][key]} | {new['holdout'][key]} |")
    lines += ["", "| 类别 | 基线 recall@5 | 新版 recall@5 |", "|---|---|---|"]
    for kind in base["by_kind"]:
        lines.append(f"| {kind} | {base['by_kind'][kind]['recall@5']} | {new['by_kind'][kind]['recall@5']} |")
    old_rows = {r["id"]: r for r in base["rows"]}
    regressions = [r["q"] for r in new["rows"] if old_rows[r["id"]]["rank"] and not r["rank"]]
    zero_regress = [r["q"] for r in new["rows"] if not old_rows[r["id"]]["zero"] and r["zero"]]
    both = [r["id"] for r in new["rows"] if not old_rows[r["id"]]["zero"] and not r["zero"]]
    ratio = (statistics.median(r["tokens"] for r in new["rows"] if r["id"] in both) /
             max(1, statistics.median(old_rows[i]["tokens"] for i in both))) if both else 0
    lines += ["", f"- 由命中退化为未命中：{regressions or '无'}", f"- 由有结果退化为零命中：{zero_regress or '无'}",
              f"- 两版都有结果的查询上 token 中位数比值：{ratio:.2f}"]
    lines += ["", "| 查询 | 基线名次 | 新版名次 |", "|---|---|---|"]
    for r in new["rows"]:
        lines.append(f"| {r['q'][:30]} | {old_rows[r['id']]['rank'] or '-'} | {r['rank'] or '-'} |")
    text = "\n".join(lines)
    if args.out_md:
        Path(args.out_md).write_text(text, encoding="utf-8")
    print(text)


def cmd_check_truth(args):
    root = Path(args.repo)
    _, queries = load_queries(args.queries)
    names = {p.name.lower() for p in root.rglob("*") if p.suffix in (".cs", ".md", ".go")
             and not any(part in ("Library", "Temp", "Builds", "graphify-out") for part in p.parts)}
    missing = [(q["id"], e) for q in queries for e in q["expect"] if e.lower() not in names]
    print("missing ground-truth files:", missing or "none")


def main():
    parser = argparse.ArgumentParser()
    sub = parser.add_subparsers(dest="cmd", required=True)
    run = sub.add_parser("run")
    run.add_argument("--endpoint", default="http://127.0.0.1:8766")
    run.add_argument("--queries", default=str(HERE / "queries.json"))
    run.add_argument("--project")
    run.add_argument("--repeat", type=int, default=3)
    run.add_argument("--out-json")
    run.add_argument("--out-md")
    compare = sub.add_parser("compare")
    compare.add_argument("base")
    compare.add_argument("new")
    compare.add_argument("--out-md")
    check = sub.add_parser("check-truth")
    check.add_argument("--repo", required=True)
    check.add_argument("--queries", default=str(HERE / "queries.json"))
    args = parser.parse_args()
    {"run": cmd_run, "compare": cmd_compare, "check-truth": cmd_check_truth}[args.cmd](args)


if __name__ == "__main__":
    main()
