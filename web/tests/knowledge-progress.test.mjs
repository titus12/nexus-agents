import test from "node:test";
import assert from "node:assert/strict";
import { knowledgeJobPercent } from "../.tmp-tests/knowledge-progress.js";

test("knowledgeJobPercent walks forward across every phase", () => {
  const values = [
    knowledgeJobPercent({ state: "running", phase: "scan" }),
    knowledgeJobPercent({ state: "running", phase: "plan" }),
    knowledgeJobPercent({ state: "running", phase: "generate", done: 1, total: 4 }),
    knowledgeJobPercent({ state: "running", phase: "generate", done: 4, total: 4 }),
    knowledgeJobPercent({ state: "running", phase: "convert", done: 1, total: 4 }),
    knowledgeJobPercent({ state: "running", phase: "convert", done: 4, total: 4 }),
    knowledgeJobPercent({ state: "running", phase: "write", done: 1, total: 4 }),
    knowledgeJobPercent({ state: "running", phase: "write", done: 4, total: 4 }),
    knowledgeJobPercent({ state: "done", phase: "done" }),
  ];
  for (let index = 1; index < values.length; index += 1) {
    assert.ok(values[index] >= values[index - 1], `progress went backwards at ${index}: ${values}`);
  }
  assert.equal(values[values.length - 1], 100);
});

test("knowledgeJobPercent stays inside 0-100 and tolerates missing totals", () => {
  assert.equal(knowledgeJobPercent(null), null);
  assert.equal(knowledgeJobPercent({ state: "running", phase: "generate" }), 8);
  assert.equal(knowledgeJobPercent({ state: "running", phase: "write", done: 9, total: 3 }), 99);
  assert.equal(knowledgeJobPercent({ state: "running", phase: "unknown" }), null);
});