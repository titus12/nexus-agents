import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const app = readFileSync(new URL("../src/App.vue", import.meta.url), "utf8");
const start = app.indexOf("async function importProjectAction");
const end = app.indexOf("async function finishProjectImport", start);
const importFlow = app.slice(start, end);

test("import project initializes AI config, CodeGraph, and rescans idempotently", () => {
  assert.notEqual(start, -1, "import flow should exist");
  assert.notEqual(end, -1, "project finish flow should follow import flow");
  assert.match(importFlow, /previewTemplateInitialization/);
  assert.match(importFlow, /applyTemplateInitialization/);
  assert.match(importFlow, /ensureProjectCodeGraph/);
  assert.match(importFlow, /rescanProject/);
  assert.match(importFlow, /setImportProgress/);
  assert.match(importFlow, /project\.localPath \|\| project\.path/);
  assert.doesNotMatch(importFlow, /bootstrapImportedProjectKnowledge/);
  assert.doesNotMatch(importFlow, /fetchKnowledgeSyncProfile/);
  assert.doesNotMatch(importFlow, /initializeKnowledgePreview/);
  assert.doesNotMatch(importFlow, /rebuildKnowledgeGraph/);
  assert.ok(
    importFlow.indexOf("previewTemplateInitialization") <
      importFlow.indexOf("applyTemplateInitialization") &&
      importFlow.indexOf("applyTemplateInitialization") <
        importFlow.indexOf("ensureProjectCodeGraph") &&
      importFlow.indexOf("ensureProjectCodeGraph") <
        importFlow.indexOf("rescanProject"),
    "import setup should apply templates, initialize CodeGraph, then rescan",
  );
});

test("import modal advertises the actual CodeGraph MCP artifacts", () => {
  assert.match(app, /\.codex\/config\.toml/);
  assert.match(app, /\.codegraph\//);
  assert.match(app, /保持幂等/);
  assert.match(app, /import-progress-status/);
  assert.match(app, /knowledge-progress-indeterminate/);
  assert.match(app, /indeterminate/);
});