import assert from "node:assert/strict";
import test from "node:test";
import {
  joinDirectoryPath,
  parentBucketPath,
  validateEntryName,
  virtualPath,
} from "../src/features/files/file-paths";

test("virtualPath formats bucket root and nested paths", () => {
  assert.equal(virtualPath("docs", "/"), "/docs");
  assert.equal(virtualPath("docs", ""), "/docs");
  assert.equal(virtualPath("docs", "/notes/a.txt"), "/docs/notes/a.txt");
  assert.equal(virtualPath("docs", "notes/a.txt/"), "/docs/notes/a.txt");
});

test("joinDirectoryPath and parentBucketPath navigate bucket paths", () => {
  assert.equal(joinDirectoryPath("/", "notes.txt"), "/notes.txt");
  assert.equal(joinDirectoryPath("/sub", "notes.txt"), "/sub/notes.txt");
  assert.equal(joinDirectoryPath("/sub/", "notes.txt"), "/sub/notes.txt");
  assert.equal(parentBucketPath("/"), "/");
  assert.equal(parentBucketPath("/notes.txt"), "/");
  assert.equal(parentBucketPath("/sub/notes.txt"), "/sub");
  assert.equal(parentBucketPath("/a/b/c"), "/a/b");
});

test("validateEntryName rejects empty, traversal, and invalid characters", () => {
  assert.equal(validateEntryName("report 2026.pdf"), null);
  assert.equal(validateEntryName(".env"), null);
  assert.equal(validateEntryName("中文文件名.txt"), null);
  assert.notEqual(validateEntryName(""), null);
  assert.notEqual(validateEntryName("   "), null);
  assert.notEqual(validateEntryName("."), null);
  assert.notEqual(validateEntryName(".."), null);
  assert.notEqual(validateEntryName("a/b"), null);
  assert.notEqual(validateEntryName("a\\b"), null);
  assert.notEqual(validateEntryName("a:b"), null);
  assert.notEqual(validateEntryName("a*b"), null);
  assert.notEqual(validateEntryName("a?b"), null);
  assert.notEqual(validateEntryName('a"b'), null);
  assert.notEqual(validateEntryName("a<b"), null);
  assert.notEqual(validateEntryName("a>b"), null);
  assert.notEqual(validateEntryName("a|b"), null);
  assert.notEqual(validateEntryName("a\u0000b"), null);
});
