import path from "node:path";
import { existsSync, readFileSync, statSync } from "node:fs";
import { readFile } from "node:fs/promises";

const MAX_SNIPPETS = 12;
const MAX_SNIPPET_LINES = 4;
const MAX_SNIPPET_CHARS = 200;
const MAX_SOURCE_BYTES = 1024 * 1024;
const SEED_LINE = /^\s*[-*]\s+`([^`]+?)::([^`]+?)`/;

function parseArgs(argv) {
  const args = {};
  for (let index = 0; index < argv.length; index += 1) {
    const value = argv[index];
    if (!value.startsWith("--")) continue;
    const key = value.slice(2);
    const next = argv[index + 1];
    if (next && !next.startsWith("--")) {
      args[key] = next;
      index += 1;
    } else {
      args[key] = "true";
    }
  }
  return args;
}

function normalizeLocalPath(value) {
  if (!value) return "";
  const resolved = path.resolve(value).replaceAll("\\", "/").replace(/\/+$/, "");
  return process.platform === "win32" ? resolved.toLowerCase() : resolved;
}

async function requestJson(url, options = {}) {
  const response = await fetch(url, {
    ...options,
    headers: { Accept: "application/json", ...(options.body ? { "Content-Type": "application/json" } : {}) },
  });
  if (!response.ok) {
    const body = await response.text();
    throw new Error(`${url} returned ${response.status}: ${body.trim()}`);
  }
  return response.json();
}

const args = parseArgs(process.argv.slice(2));
const query = String(args.query || "").trim();
const globalActions = [args["list-global"], args["record-global"], args["remove-global"]].filter(Boolean);
if (Number(Boolean(query)) + globalActions.length !== 1) {
  console.error('Use exactly one of --query "<question>", --list-global, --record-global <json-file>, or --remove-global <id>.');
  process.exit(2);
}

const endpoint = String(args.endpoint || process.env.NEXUS_URL || "http://127.0.0.1:8766").replace(/\/+$/, "");
const cwd = normalizeLocalPath(args.cwd || process.cwd());
const projects = await requestJson(`${endpoint}/api/projects`);
const matches = projects.filter((project) => {
  const localPath = normalizeLocalPath(project.localPath || project.path);
  return localPath && localPath === cwd;
});

if (matches.length === 0) {
  throw new Error(`Current repository is not imported into Nexus: ${cwd}`);
}
if (matches.length > 1) {
  throw new Error(`Multiple Nexus projects match the current repository: ${matches.map((project) => project.id).join(", ")}`);
}

const project = matches[0];
const knowledge = `${endpoint}/api/projects/${encodeURIComponent(project.id)}/knowledge`;
if (args["list-global"]) {
  console.log(JSON.stringify(await requestJson(`${knowledge}/global-relations`), null, 2));
} else if (args["record-global"]) {
  const relation = JSON.parse(await readFile(args["record-global"], "utf8"));
  const record = await requestJson(`${knowledge}/global-relations`, { method: "PUT", body: JSON.stringify(relation) });
  console.log(JSON.stringify(record, null, 2));
} else if (args["remove-global"]) {
  const params = new URLSearchParams({ id: args["remove-global"] });
  const response = await fetch(`${knowledge}/global-relations?${params}`, { method: "DELETE" });
  if (!response.ok) throw new Error(await response.text());
  console.log(`Removed global relation ${args["remove-global"]}`);
} else {
  const retrievalParams = new URLSearchParams({
    q: query,
    mode: "context",
    maxTokens: String(args["max-tokens"] || "6000"),
  });
  // One retrieve call feeds both the raw-text hits (loadedKnowledgeMarkdown) and the diagnostics, so the
  // diagnostics always describe the content printed here.
  let loadedKnowledgeMarkdown = "";
  let diagnostics = null;
  let projectIds = [project.id];
  try {
    const retrieval = await requestJson(`${knowledge}/retrieve?${retrievalParams}`);
    loadedKnowledgeMarkdown = retrieval.loadedKnowledgeMarkdown ?? "";
    diagnostics = retrieval.diagnostics ?? null;
    if (Array.isArray(retrieval.projectIds) && retrieval.projectIds.length > 0) {
      projectIds = retrieval.projectIds;
    }
  } catch (error) {
    diagnostics = { error: String(error.message || error) };
  }
  const searched = new Set(projectIds)
  const projectRoots = Object.fromEntries(projects
    .filter((item) => searched.has(item.id))
    .map((item) => [item.id, item.localPath || item.path]));
  if (args.json) {
    console.log(JSON.stringify({ query, projectRoots, entries: [], loadedKnowledgeMarkdown, diagnostics }, null, 2));
  } else {
    console.log(renderMarkdown(query, projectRoots, loadedKnowledgeMarkdown, diagnostics));
  }
}

// findDeclaration returns the source line and signature text of a seed symbol, or null when the symbol is not
// declared in the file. The match is lexical, so it only accepts a type declaration or a member declaration
// with a type/modifier before the name; calls and comments are skipped rather than guessed at.
function findDeclaration(projectRoots, relPath, symbol) {
  const name = symbol.split(/[.#:]/).filter(Boolean).pop();
  if (!name || !/^[\w$]+$/.test(name)) return null;
  let source = null;
  for (const root of Object.values(projectRoots)) {
    const file = path.join(root, relPath);
    try {
      if (existsSync(file) && statSync(file).isFile() && statSync(file).size <= MAX_SOURCE_BYTES) {
        source = readFileSync(file, "utf8").split(/\r?\n/);
        break;
      }
    } catch {
      // An unreadable file leaves the seed as a bare pointer.
    }
  }
  if (!source) return null;
  const escaped = name.replace(/[$]/g, "\\$");
  const typeDecl = new RegExp(`\\b(?:class|interface|enum|struct|record|type)\\s+${escaped}\\b|\\bfunc\\s+(?:\\([^)]*\\)\\s*)?${escaped}\\b`);
  const memberDecl = new RegExp(`(?:^|[^.\\w])(?:[\\w<>\\[\\],?*&]+\\s+)+${escaped}\\s*(?:<[^>]*>)?\\s*(?:\\(|=|;|\\{|=>|$)`);
  const skip = /^\s*(?:\/\/|\*|\/\*|#|return\b|new\b|throw\b)/;
  const start = source.findIndex((line) => !skip.test(line) && (typeDecl.test(line) || memberDecl.test(line)));
  if (start < 0) return null;
  const collected = [];
  let balance = 0;
  for (let index = start; index < source.length && collected.length < MAX_SNIPPET_LINES; index += 1) {
    const text = source[index].trim();
    if (text === "{") break;
    collected.push(text);
    balance += (text.match(/\(/g) || []).length - (text.match(/\)/g) || []).length;
    if (balance <= 0) break;
  }
  const signature = collected.join(" ").replace(/\s*\{\s*$/, "").replace(/\s+/g, " ").slice(0, MAX_SNIPPET_CHARS);
  return { line: start + 1, signature };
}

// annotateSeeds follows each map seed (`path::symbol`) with the declaration found in its source file, so a
// question about a signature, default value or field needs no extra file read.
function annotateSeeds(markdown, projectRoots) {
  let remaining = MAX_SNIPPETS;
  const output = [];
  for (const line of markdown.split("\n")) {
    output.push(line);
    const match = remaining > 0 ? SEED_LINE.exec(line) : null;
    if (!match) continue;
    const declaration = findDeclaration(projectRoots, match[1], match[2]);
    if (!declaration) continue;
    remaining -= 1;
    output.push(`  ↳ L${declaration.line}: ${declaration.signature}`);
  }
  return output.join("\n");
}

// renderMarkdown prints the result as the agent reads it: the ranked sections as-is, then the next step
// that turns map seeds into graphify queries when the searched project has a graph.
function renderMarkdown(query, projectRoots, loadedKnowledgeMarkdown, diagnostics) {
  const lines = [`# Nexus 知识检索：${query}`, "", "项目根目录："];
  for (const [id, root] of Object.entries(projectRoots)) lines.push(`- ${id}: ${root}`);
  const body = annotateSeeds(loadedKnowledgeMarkdown.trim(), projectRoots);
  lines.push("", body || "无命中。用源码搜索继续。");

  const searched = Array.isArray(diagnostics?.searched) ? diagnostics.searched : [];
  const mapHits = searched.reduce((total, item) => total + (item.hits?.knowledge || 0), 0);
  const hasGraph = Object.values(projectRoots).some((root) => root && existsSync(path.join(root, "graphify-out", "graph.json")));
  if (mapHits > 0 && hasGraph) {
    lines.push(
      "",
      "## 下一步",
      "",
      "- 种子下方的 `↳ L行号: 声明` 是直接从源码摘出的签名或字段行；问签名、默认值、字段时先看它，够用就不必再读文件。",
      "- 地图命中的 `路径::符号` 可原样作为 graphify 种子：用 `get_node` / `get_neighbors` / `affected`（MCP）或 `graphify explain` / `graphify affected`（CLI）展开调用方和相关节点，再读需要的文件。",
      "- 问“谁直接引用/调用/实现”时，用 `affected` 并设 `depth=1`，或用 `get_neighbors`；`affected` 默认 depth=2，会把间接受影响项也列出来。只有问“改它会波及什么”时才用更大的 depth，并在回答里把间接项标明为“间接”。",
      "- graphify 返回 Ambiguous 时，按列出的候选节点 id 重试。返回空、`No unique node match`、`No node matching` 或 `No affected nodes found` 时，不要据此下结论，改用文本搜索（Grep）核实一次。",
    );
  }

  const notes = [];
  if (diagnostics?.error) notes.push(`检索失败：${diagnostics.error}`);
  for (const item of searched) {
    const raw = item.rawIndex?.state;
    if (raw && raw !== "ready") notes.push(`${item.projectId} 原文索引 ${raw}${item.rawIndex.reason ? `（${item.rawIndex.reason}）` : ""}`);
    if (item.rawIndex?.truncated) notes.push(`${item.projectId} 原文索引已截断，无命中不代表不存在`);
    if (item.knowledgeBase?.reason) notes.push(`${item.projectId} 地图：${item.knowledgeBase.reason}`);
  }
  if (notes.length > 0) lines.push("", "## 诊断", "", ...notes.map((note) => `- ${note}`));
  return lines.join("\n");
}

