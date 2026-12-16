import assert from "node:assert/strict";
import test from "node:test";
import {
  defaultFileSort,
  sortFileEntries,
  toggleFileSort,
  type SortableFileEntry,
} from "../src/features/files/file-sort";

const sample: SortableFileEntry[] = [
  { id: 1, name: "12.txt", path: "/12.txt", isDir: false, size: 100, modTime: "2026-01-03T00:00:00Z" },
  { id: 2, name: "2.txt", path: "/2.txt", isDir: false, size: 500, modTime: "2026-01-05T00:00:00Z" },
  { id: 3, name: "1.txt", path: "/1.txt", isDir: false, size: 50, modTime: "2026-01-01T00:00:00Z" },
  { id: 4, name: "11.txt", path: "/11.txt", isDir: false, size: 1000, modTime: "2026-01-02T00:00:00Z" },
  { id: 5, name: "folder10", path: "/folder10", isDir: true, size: 750, modTime: "2026-01-04T00:00:00Z" },
  { id: 6, name: "folder2", path: "/folder2", isDir: true, size: 0, modTime: "2026-01-06T00:00:00Z" },
  { id: 7, name: "folder1", path: "/folder1", isDir: true, size: 500, modTime: "2026-01-05T00:00:00Z" },
];

test("name sort uses natural ordering and keeps folders ahead of files", () => {
  const before = sample.map((item) => item.name);
  const asc = sortFileEntries(sample, defaultFileSort, "zh-CN");
  assert.deepEqual(
    asc.map((item) => item.name),
    ["folder1", "folder2", "folder10", "1.txt", "2.txt", "11.txt", "12.txt"],
  );
  // Original array must remain untouched.
  assert.deepEqual(sample.map((item) => item.name), before);

  const desc = sortFileEntries(sample, { key: "name", direction: "desc" }, "zh-CN");
  assert.deepEqual(
    desc.map((item) => item.name),
    ["folder10", "folder2", "folder1", "12.txt", "11.txt", "2.txt", "1.txt"],
  );
});

test("size sort includes folders alongside files by recursive size", () => {
  const desc = sortFileEntries(sample, { key: "size", direction: "desc" }, "zh-CN");
  assert.deepEqual(
    desc.map((item) => item.name),
    ["11.txt", "folder10", "2.txt", "folder1", "12.txt", "1.txt", "folder2"],
  );

  const asc = sortFileEntries(sample, { key: "size", direction: "asc" }, "zh-CN");
  assert.deepEqual(
    asc.map((item) => item.name),
    ["folder2", "1.txt", "12.txt", "2.txt", "folder1", "folder10", "11.txt"],
  );
});

test("modTime sort orders files and folders together with natural name tie-breaking", () => {
  const desc = sortFileEntries(sample, { key: "modTime", direction: "desc" }, "zh-CN");
  assert.deepEqual(
    desc.map((item) => item.name),
    ["folder2", "2.txt", "folder1", "folder10", "12.txt", "11.txt", "1.txt"],
  );

  const asc = sortFileEntries(sample, { key: "modTime", direction: "asc" }, "zh-CN");
  assert.deepEqual(
    asc.map((item) => item.name),
    ["1.txt", "11.txt", "12.txt", "folder10", "2.txt", "folder1", "folder2"],
  );
});

test("toggleFileSort chooses intuitive defaults and flips the active column", () => {
  assert.deepEqual(toggleFileSort(defaultFileSort, "name"), { key: "name", direction: "desc" });
  assert.deepEqual(toggleFileSort(defaultFileSort, "size"), { key: "size", direction: "desc" });
  assert.deepEqual(toggleFileSort({ key: "size", direction: "desc" }, "size"), {
    key: "size",
    direction: "asc",
  });
  assert.deepEqual(toggleFileSort({ key: "size", direction: "asc" }, "modTime"), {
    key: "modTime",
    direction: "desc",
  });
  assert.deepEqual(toggleFileSort({ key: "modTime", direction: "desc" }, "name"), {
    key: "name",
    direction: "asc",
  });
});
