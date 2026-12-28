import type { NextConfig } from "next";
import { PHASE_DEVELOPMENT_SERVER, PHASE_PRODUCTION_BUILD } from "next/constants";
import { execFileSync } from "node:child_process";
import { backend } from "./src/lib/backend";

const desktop = process.env.FILY_DESKTOP_EXPORT === "1";
const staticExport = desktop || process.env.FILY_STATIC_EXPORT === "1";

const config: NextConfig = staticExport ? {
  output: "export",
  trailingSlash: true,
  // The Go service handles APIs and transfers in packaged builds.
  pageExtensions: ["tsx"],
  env: {
    NEXT_PUBLIC_FILY_STATIC: "1",
    ...(desktop ? { NEXT_PUBLIC_FILY_DESKTOP: "1" } : {}),
  },
} : {
  devIndicators: false,
  skipTrailingSlashRedirect: true,
  experimental: { proxyTimeout: 3_600_000 },
  async redirects() {
    return [
      {
        source: "/",
        has: [{ type: "query", key: "create", value: "1" }],
        destination: "/buckets/new",
        permanent: false,
      },
    ];
  },
  async rewrites() {
    return [
      { source: "/api/auth/:action(status|setup|login|logout)", destination: `${backend}/api/auth/:action` },
      { source: "/api/auth/tokens", destination: `${backend}/api/auth/tokens` },
      { source: "/api/auth/tokens/:id(\\d+)", destination: `${backend}/api/auth/tokens/:id` },
      { source: "/api/auth/s3-credentials", destination: `${backend}/api/auth/s3-credentials` },
      { source: "/api/auth/s3-credentials/:id(\\d+)", destination: `${backend}/api/auth/s3-credentials/:id` },
      { source: "/api/openapi.json", destination: `${backend}/api/openapi.json` },
      { source: "/api/docs", destination: `${backend}/api/docs` },
      { source: "/api/docs.md", destination: `${backend}/api/docs.md` },
      { source: "/api/system/settings", destination: `${backend}/api/system/settings` },
      { source: "/api/system/listen", destination: `${backend}/api/system/listen` },
      { source: "/api/system/listen/ready", destination: `${backend}/api/system/listen/ready` },
      { source: "/api/system/sync-key", destination: `${backend}/api/system/sync-key` },
      { source: "/api/system/decrypt", destination: `${backend}/api/system/decrypt` },
      { source: "/api/system/decrypt/index", destination: `${backend}/api/system/decrypt/index` },
      {
        source: "/api/system/sync-key/export",
        destination: `${backend}/api/system/sync-key/export`,
      },
      { source: "/api/system/dirs", destination: `${backend}/api/system/dirs` },
      { source: "/api/system/audit-logs", destination: `${backend}/api/system/audit-logs` },
      { source: "/api/system/notifications", destination: `${backend}/api/system/notifications` },
      {
        source: "/api/system/notifications/:id(\\d+)",
        destination: `${backend}/api/system/notifications/:id`,
      },
      { source: "/api/system/duplicates/:path*", destination: `${backend}/api/system/duplicates/:path*` },
      { source: "/api/system/tasks", destination: `${backend}/api/system/tasks` },
      { source: "/api/system/tasks/history", destination: `${backend}/api/system/tasks/history` },
      { source: "/api/system/file-transfers", destination: `${backend}/api/system/file-transfers` },
      { source: "/api/system/file-transfers/:path*", destination: `${backend}/api/system/file-transfers/:path*` },
      { source: "/api/system/stats", destination: `${backend}/api/system/stats` },
      {
        source: "/api/photos/:action(photos|cities|dates|thumbnail|liveview|sources|folders)",
        destination: `${backend}/api/photos/:action`,
      },
      {
        source: "/api/photos/folders/:id(\\d+)",
        destination: `${backend}/api/photos/folders/:id`,
      },
      {
        source: "/api/photos/people/:path*",
        destination: `${backend}/api/photos/people/:path*`,
      },
      {
        source: "/api/photos/groups/:kind(city|date)",
        destination: `${backend}/api/photos/groups/:kind`,
      },
      {
        source: "/api/photos/sources/:id(\\d+)",
        destination: `${backend}/api/photos/sources/:id`,
      },
      { source: "/api/mobile-backup/:path*", destination: `${backend}/api/mobile-backup/:path*` },
      { source: "/api/uploads/:path*", destination: `${backend}/api/uploads/:path*` },
      { source: "/api/media/:path*", destination: `${backend}/api/media/:path*` },
      { source: "/api/music/:path*", destination: `${backend}/api/music/:path*` },
      { source: "/api/files/:id(\\d+)", destination: `${backend}/api/files/:id` },
      { source: "/api/search", destination: `${backend}/api/search` },
      { source: "/api/search/files", destination: `${backend}/api/search/files` },
      { source: "/api/events", destination: `${backend}/api/events` },
      { source: "/api/buckets", destination: `${backend}/api/buckets` },
      {
        source: "/api/buckets/:id(\\d+)",
        destination: `${backend}/api/buckets/:id`,
      },
      {
        source: "/api/buckets/:id(\\d+)/:action(file|backup|encryption|marker|scan|sync)",
        destination: `${backend}/api/buckets/:id/:action`,
      },
      { source: "/file", destination: `${backend}/file/` },
      { source: "/file/", destination: `${backend}/file/` },
      { source: "/file/:path*", destination: `${backend}/file/:path*` },
    ];
  },
};

export default function nextConfig(phase: string): NextConfig {
  if (phase !== PHASE_PRODUCTION_BUILD && phase !== PHASE_DEVELOPMENT_SERVER) return config;
  const commit = process.env.FILY_BUILD_COMMIT ||
    execFileSync("git", ["rev-parse", "HEAD"], { cwd: __dirname, encoding: "utf8" }).trim();
  const version = process.env.FILY_BUILD_VERSION || "";
  return { ...config, env: { ...config.env, FILY_BUILD_COMMIT: commit, FILY_BUILD_VERSION: version } };
}
