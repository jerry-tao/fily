"use client";

import { useTranslation } from "@/i18n/provider";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RotateCw } from "lucide-react";
import { Loading, QueryError } from "@/components/workspace";
import { BucketSources } from "@/features/settings/bucket-sources";
import { tasksQuery } from "@/features/dashboard/tasks";
import { fetchResponse, jsonBody, request } from "@/lib/api-client";
import { base, isScanning, sourcesQuery, type Source } from "./api";

const status: Record<string, string> = {
  ready: "已完成",
  pending: "等待扫描",
  indexing: "正在建立存储桶索引",
  scanning: "后台扫描中",
  error: "扫描遇到问题",
  offline: "来源离线",
};

function useRefreshMedia() {
  const client = useQueryClient();
  return () => Promise.all([
    client.invalidateQueries({ queryKey: ["media"] }),
    client.invalidateQueries({ queryKey: tasksQuery.queryKey }),
  ]);
}

function ScanDetails({ source, legacy = false }: { source: Source; legacy?: boolean }) {
  const tr = useTranslation();
  const [showIssues, setShowIssues] = useState(false);
  const refresh = useRefreshMedia();
  const change = useMutation({
    mutationFn: (action: "remove" | "refresh" | "rebind") => {
      const url = base + "/sources/" + source.id;
      return action === "remove"
        ? fetchResponse(url, { method: "DELETE" })
        : fetchResponse(url + "/" + action, { method: "POST" });
    },
    onSettled: refresh,
  });
  const issues = useQuery({
    queryKey: ["media", "issues", source.id, source.lastScan],
    enabled: showIssues,
    queryFn: ({ signal }) =>
      request<{ path: string; reason: string }[]>(
        base + "/sources/" + source.id + "/issues",
        { signal },
      ),
  });
  return (
    <div className="media-scan">
      <div className="media-toolbar">
        <p role="status">
          {tr.message(status[source.state] ?? source.state)} ·{" "}
          {source.kind === "movie"
            ? tr("{0} 部电影", source.count)
            : source.kind === "show"
              ? tr("{0} 集", source.count)
              : tr("{0} 个条目", source.count)}
          {source.lastScan && tr(" · 上次完成 ") + new Date(source.lastScan).toLocaleString(tr.locale)}
        </p>
        <div className="actions">
          <button
            type="button"
            className="btn"
            disabled={change.isPending || isScanning(source)}
            onClick={() => change.mutate("refresh")}
          >
            <RotateCw size={15} aria-hidden="true" />
            {tr("重新扫描")}
          </button>
          <button
            className="btn"
            aria-expanded={showIssues}
            onClick={() => setShowIssues(!showIssues)}
          >
            {showIssues ? tr("收起扫描问题") : tr("查看扫描问题")}
          </button>
          {source.bucketId === 0 && source.state === "offline" && (
            <button
              className="btn"
              disabled={change.isPending}
              onClick={() => {
                if (window.confirm(tr("请核对挂载和内容。确认当前目录是原片库后，将按当前文件重建索引。"))) {
                  change.mutate("rebind");
                }
              }}
            >
              {tr("重新确认目录")}
            </button>
          )}
          {legacy && (
            <button
              className="btn"
              disabled={change.isPending}
              onClick={() => {
                if (window.confirm(tr("移除「{0}」？原文件保留，重新添加时需选择整个存储桶。", source.name))) {
                  change.mutate("remove");
                }
              }}
            >
              {tr("移除")}
            </button>
          )}
        </div>
      </div>
      {source.message && <p className="error-text" role="alert">{tr.message(source.message)}</p>}
      {change.error && <p className="error-text" role="alert">{tr.message(change.error.message)}</p>}
      {showIssues &&
        (issues.isPending ? (
          <Loading />
        ) : issues.isError ? (
          <QueryError error={issues.error} retry={issues.refetch} />
        ) : issues.data.length ? (
          <ul className="media-issues">
            {issues.data.map((i) => (
              <li key={i.path + i.reason}>
                <code>{i.path}</code> · {tr.message(i.reason)}
              </li>
            ))}
          </ul>
        ) : (
          <p>{tr("没有扫描问题。")}</p>
        ))}
    </div>
  );
}

export function MediaSources() {
  const tr = useTranslation();
  const sources = useQuery(sourcesQuery);
  const refresh = useRefreshMedia();
  const [kinds, setKinds] = useState<Record<number, string>>({});
  const selected = new Map<number, Source>();
  const partial = new Set<number>();
  const legacy: Source[] = [];
  for (const source of sources.data ?? []) {
    if (source.bucketId && source.path === ".") {
      selected.set(source.bucketId, source);
    } else {
      legacy.push(source);
      if (source.bucketId) partial.add(source.bucketId);
    }
  }
  async function setSource(id: number, enabled: boolean) {
    const source = selected.get(id);
    if (enabled) {
      await fetchResponse(base + "/sources", jsonBody("POST", {
        bucketId: id,
        kind: kinds[id] ?? "movie",
      }));
    } else if (source) {
      await fetchResponse(base + "/sources/" + source.id, { method: "DELETE" });
    }
  }

  return (
    <>
      <BucketSources
        kind="媒体"
        sources={sources}
        setSource={setSource}
        refresh={refresh}
        onCancel={() => setKinds({})}
        selected={(id) => selected.has(id)}
        row={({ id, name }) => {
          const source = selected.get(id);
          if (partial.has(id)) {
            return {
              disabled: true,
              details: <p className="media-scan">{tr("已收录该桶的子目录，移除对应来源后可勾选整个桶。")}</p>,
            };
          }
          return {
            option: (
              <select
                className="media-source-kind"
                aria-label={name + tr(" 的内容类型")}
                value={source?.kind ?? kinds[id] ?? "movie"}
                disabled={!!source}
                title={source ? tr("移除来源后可更改类型") : tr("内容类型")}
                onChange={(e) => setKinds({ ...kinds, [id]: e.target.value })}
              >
                <option value="movie">{tr("电影")}</option>
                <option value="show">{tr("剧集")}</option>
                <option value="mixed">{tr("混合（电影与剧集）")}</option>
              </select>
            ),
            details: source && <ScanDetails key={source.id} source={source} />,
          };
        }}
      />
      {legacy.length ? (
        <section className="panel source-settings media-legacy">
          <h2>{tr("已有目录来源")}</h2>
          {legacy.map((src) => (
            <article className="media-source" key={src.id}>
              <strong>
                {src.name} ·{" "}
                {src.kind === "movie"
                  ? tr("电影")
                  : src.kind === "show"
                    ? tr("剧集")
                    : tr("混合（电影与剧集）")}
              </strong>
              <p>{src.path}</p>
              <ScanDetails source={src} legacy />
            </article>
          ))}
        </section>
      ) : null}
    </>
  );
}
