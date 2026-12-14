import assert from "node:assert/strict";
import test from "node:test";
import { pendingSourceChanges, saveSourceChanges, type SourceChanges } from "../src/features/settings/source-changes";

test("confirmation only includes edited buckets that are still available and different", () => {
  const draft: SourceChanges = new Map([
    [1, { enabled: true }],
    [2, { enabled: false }],
    [3, { enabled: true }],
    [4, { enabled: false }],
    [5, { enabled: true }],
  ]);
  const rows = [
    { id: 1, current: false },
    { id: 2, current: true },
    { id: 3, current: true },
    { id: 4, current: false },
    { id: 5, current: false, disabled: true },
    { id: 6, current: true },
  ];
  assert.deepEqual([...pendingSourceChanges(rows, draft)], [
    [1, { enabled: true }],
    [2, { enabled: false }],
  ]);
  assert.equal(pendingSourceChanges(rows.slice(1), draft).has(1), false);
  assert.equal(pendingSourceChanges(rows, new Map()).size, 0);
});

test("a failed source stays pending without resubmitting successful changes", async () => {
  const changes: SourceChanges = new Map([
    [1, { enabled: true }],
    [2, { enabled: false }],
    [3, { enabled: true }],
  ]);
  const calls: [number, boolean][] = [];
  const failed = await saveSourceChanges(changes, async (id, enabled) => {
    calls.push([id, enabled]);
    if (id === 2) throw new Error("offline");
  });
  assert.deepEqual([...failed], [[2, { enabled: false, error: "offline" }]]);
  const remaining = await saveSourceChanges(failed, async (id, enabled) => {
    calls.push([id, enabled]);
  });
  assert.equal(remaining.size, 0);
  assert.deepEqual(calls, [[1, true], [2, false], [3, true], [2, false]]);
});
