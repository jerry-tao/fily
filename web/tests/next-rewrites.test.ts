import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import nextConfig from "../next.config";

test("Next.js rewrites proxy every documented File API route to backend", async () => {
  const cfg = nextConfig("phase-production-server");
  assert.equal(cfg.skipTrailingSlashRedirect, true);
  assert.equal(typeof cfg.rewrites, "function");
  const raw = await cfg.rewrites!();
  const rewrites = Array.isArray(raw) ? raw : [];

  const docsSource = fs.readFileSync(
    path.resolve(process.cwd(), "..", "pkg/http/file_api_docs.go"),
    "utf8",
  );
  const documentedPaths = new Set<string>();
  for (const match of docsSource.matchAll(/FullPath:\s*"(\/[^"]+)"/g)) {
    documentedPaths.add(match[1]);
  }
  assert.ok(documentedPaths.size > 0, "expected documented paths in file_api_docs.go");

  // Also ensure public docs endpoints are proxied.
  for (const extra of ["/api/openapi.json", "/api/docs", "/api/docs.md"]) {
    documentedPaths.add(extra);
  }

  for (const docPath of documentedPaths) {
    // Convert OpenAPI path templates (e.g. /api/files/{id}, /file/{bucket}/{path}) to concrete paths.
    const samplePath = docPath
      .replace(/\{bucket\}/g, "docs")
      .replace(/\{path\}/g, "notes/readme.md")
      .replace(/\{[^}]+\}/g, "1");
    const matched = rewrites.some((rule) => {
      const pattern = "^" + rule.source
        .replace(/:([a-zA-Z0-9_]+)\(([^)]+)\)/g, "($2)")
        .replace(/:([a-zA-Z0-9_]+)\*/g, ".*")
        .replace(/:([a-zA-Z0-9_]+)/g, "[^/]+") + "$";
      return new RegExp(pattern).test(samplePath);
    });
    assert.ok(matched, `missing Next.js rewrite in web/next.config.ts for ${docPath} (tested ${samplePath})`);
  }
});
