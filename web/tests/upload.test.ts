import assert from "node:assert/strict";
import test from "node:test";
import { planUpload } from "../src/features/files/upload-plan";

test("a batch cannot overwrite one of its own files", () => {
  const file = { name: "notes.txt" };
  assert.deepEqual(planUpload([file, file], []), { duplicate: file.name });
});

test("only previously listed files can be confirmed for overwrite", () => {
  const entries = [{ name: "old", isDir: false }, { name: "folder", isDir: true }];
  const files = [...entries, { name: "new" }];
  assert.deepEqual(planUpload(files, entries), { overwrite: new Set(["old"]) });
});
