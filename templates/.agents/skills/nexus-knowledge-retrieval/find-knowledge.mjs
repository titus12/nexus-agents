import path from "node:path";
import { readFile } from "node:fs/promises";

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
  const params = new URLSearchParams({ q: query, limit: String(args.limit || "4") });
  const result = await requestJson(`${knowledge}/directory?${params}`);
  const projectIds = new Set(result.entries.flatMap((entry) => entry.targets.map((target) => target.projectId)));
  const projectRoots = Object.fromEntries(projects
    .filter((item) => projectIds.has(item.id))
    .map((item) => [item.id, item.localPath || item.path]));
  const retrievalParams = new URLSearchParams({
    q: query,
    mode: "context",
    maxTokens: String(args["max-tokens"] || "6000"),
  });
  // One retrieve call feeds both the raw-text hits (loadedKnowledgeMarkdown) and the diagnostics, so the
  // diagnostics always describe the content printed here.
  let loadedKnowledgeMarkdown = "";
  let diagnostics = null;
  try {
    const retrieval = await requestJson(`${knowledge}/retrieve?${retrievalParams}`);
    loadedKnowledgeMarkdown = retrieval.loadedKnowledgeMarkdown ?? "";
    diagnostics = retrieval.diagnostics ?? null;
  } catch (error) {
    diagnostics = { error: String(error.message || error) };
  }
  console.log(JSON.stringify({ query, projectRoots, entries: result.entries, loadedKnowledgeMarkdown, diagnostics }, null, 2));
}

