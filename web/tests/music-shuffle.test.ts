import assert from "node:assert/strict";
import test from "node:test";
import { shuffleFromCurrent, shuffleTracks } from "../src/features/music/shuffle";

test("shuffleTracks preserves all tracks without mutating the input", () => {
  const original = ["a", "b", "c", "d", "e"];
  const snapshot = [...original];
  const draws = [0.2, 0.8, 0.5, 0.0];
  let i = 0;
  const shuffled = shuffleTracks(original, () => draws[i++] ?? 0);

  assert.deepEqual(original, snapshot);
  assert.notEqual(shuffled, original);
  assert.deepEqual([...shuffled].sort(), [...original].sort());
  assert.notDeepEqual(shuffled, original);
});

test("shuffleTracks handles empty and single-track lists", () => {
  assert.deepEqual(shuffleTracks([]), []);
  assert.deepEqual(shuffleTracks(["only"]), ["only"]);
});

test("shuffleFromCurrent keeps the current track first and shuffles the rest", () => {
  const original = ["a", "b", "c", "d", "e"];
  const draws = [0.2, 0.8, 0.5];
  let i = 0;
  const shuffled = shuffleFromCurrent(original, 2, () => draws[i++] ?? 0);

  assert.equal(shuffled[0], "c");
  assert.deepEqual([...shuffled].sort(), [...original].sort());
  assert.deepEqual(original, ["a", "b", "c", "d", "e"]);
});
