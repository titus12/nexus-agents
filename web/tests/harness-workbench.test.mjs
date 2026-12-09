import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  buildTemplateFleetStatus,
  copyBadgeInfo,
  defaultCreateSkeleton,
  filterWorkbenchCopies,
  parseUnifiedDiffLines,
  summarizeWorkbenchHealth,
} from "../.tmp-tests/harness-workbench.js";

const app = readFileSync(new URL("../src/App.vue", import.meta.url), "utf8");

function makeCopy(overrides = {}) {
  return {
    id: "proj_rule_demo_example",
    kind: "rule",
    name: "example",
    origin: null,
    localVersion: 1,
    syncMode: "manual",
    status: "detached",
    ownership: "project_owned",
    path: ".claude/rules/example.md",
    diff: "",
    projections: [{ client: "claude", path: ".claude/rules/example.md", status: "synced" }],
    ...overrides,
  };
}

test("summarizeWorkbenchHealth separates active configs from retired and attention items", () => {
  const copies = [
    makeCopy({ id: "1", name: "boundary", ownership: "project_owned", status: "detached" }),
    makeCopy({
      id: "2",
      name: "coding",
      ownership: "nexus_managed",
      status: "template_updated",
      origin: { templateId: "coding", baseVersion: 1, baseHash: "h1" },
    }),
    makeCopy({
      id: "3",
      name: "unity-debugger",
      ownership: "retired_template",
      status: "detached",
      issues: [{ severity: "warning", code: "retired_template", message: "retired" }],
    }),
    makeCopy({
      id: "4",
      name: "multica-squads",
      ownership: "untracked",
      status: "detached",
      projections: [{ client: "opencode", path: ".opencode/skills/multica-squads/SKILL.md", status: "synced" }],
    }),
  ];

  const health = summarizeWorkbenchHealth(copies);
  assert.equal(health.total, 4);
  assert.equal(health.activeCount, 2);
  assert.equal(health.projectOwnedCount, 1);
  assert.equal(health.nexusManagedCount, 1);
  assert.equal(health.retiredCount, 1);
  assert.equal(health.untrackedCount, 1);
  assert.equal(health.updatableCount, 1);
  assert.equal(health.attentionCount, 3);
});

test("filterWorkbenchCopies filters by ownership tab, client, and search, sorting retired last in all view", () => {
  const copies = [
    makeCopy({ id: "retired", name: "a-retired", ownership: "retired_template" }),
    makeCopy({ id: "owned", name: "z-owned", ownership: "project_owned" }),
    makeCopy({
      id: "codex-skill",
      kind: "skill",
      name: "nexus-knowledge-retrieval",
      ownership: "nexus_managed",
      status: "synced",
      projections: [{ client: "codex", path: ".agents/skills/nexus-knowledge-retrieval/SKILL.md", status: "synced" }],
    }),
  ];

  const all = filterWorkbenchCopies(copies, { tab: "all", client: "all", search: "" });
  assert.deepEqual(
    all.map((c) => c.id),
    ["owned", "codex-skill", "retired"],
  );

  const codexOnly = filterWorkbenchCopies(copies, { tab: "all", client: "codex", search: "retrieval" });
  assert.deepEqual(
    codexOnly.map((c) => c.id),
    ["codex-skill"],
  );

  const attentionOnly = filterWorkbenchCopies(copies, { tab: "attention", client: "all", search: "" });
  assert.deepEqual(
    attentionOnly.map((c) => c.id),
    ["retired"],
  );
});

test("parseUnifiedDiffLines classifies headers, hunks, additions, deletions, and context", () => {
  const lines = parseUnifiedDiffLines("--- a/rule.md\n+++ b/rule.md\n@@ -1,2 +1,2 @@\n-old\n+new\n same");
  assert.deepEqual(
    lines.map((l) => l.kind),
    ["header", "header", "hunk", "del", "add", "ctx"],
  );
});

test("buildTemplateFleetStatus computes per-project status sorted by priority", () => {
  const template = { id: "unity-coding", kind: "rule", name: "unity-coding" };
  const projects = [
    { id: "p-synced", name: "SyncedProj", projectType: "unity" },
    { id: "p-missing", name: "MissingProj", projectType: "unity" },
    { id: "p-update", name: "UpdateProj", projectType: "unity" },
  ];
  const configSets = {
    "p-synced": [makeCopy({ origin: { templateId: "unity-coding", baseVersion: 1, baseHash: "h" }, status: "synced" })],
    "p-missing": [],
    "p-update": [makeCopy({ origin: { templateId: "unity-coding", baseVersion: 1, baseHash: "h" }, status: "template_updated" })],
  };

  const fleet = buildTemplateFleetStatus(template, projects, configSets);
  assert.deepEqual(
    fleet.map((e) => [e.projectId, e.status]),
    [
      ["p-update", "template_updated"],
      ["p-missing", "not_installed"],
      ["p-synced", "synced"],
    ],
  );
});

test("copyBadgeInfo and defaultCreateSkeleton expose clear labels and templates", () => {
  assert.deepEqual(copyBadgeInfo(makeCopy({ ownership: "retired_template" })), { label: "已退役", tone: "red" });
  assert.deepEqual(copyBadgeInfo(makeCopy({ ownership: "project_owned" })), { label: "项目专属", tone: "purple" });
  assert.match(defaultCreateSkeleton("skill", "RTC Check", "Check build"), /name: rtc-check/);
});

test("App.vue exposes harness workbench banner, filters, editor, diff viewer, modals, and template fleet push", () => {
  for (const token of [
    "workbench-health-banner",
    "openBatchCleanupRetired",
    "openCreateCopyModal",
    "openAddFromTemplateModal",
    "showCreateCopyModal",
    "showAddFromTemplateModal",
    "showBatchDeleteModal",
    "workbench-diff-viewer",
    "workbench-linter-box",
    "adoptSelectedProjectCopy",
    "alignSelectedProjectCopyProjections",
    "promoteSelectedProjectCopy",
    "pushSelectedTemplateToFleet",
    "selectedSyncPaths",
  ]) {
    assert.ok(app.includes(token), `App.vue missing workbench token ${token}`);
  }
});
