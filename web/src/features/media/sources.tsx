"use client";

import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { FolderOpen } from "lucide-react";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { bucketsQuery } from "@/features/buckets/api";
import { DirectoryPicker } from "@/features/buckets/directory-picker";
import { fetchResponse, jsonBody, request } from "@/lib/api-client";
import { base, sourcesQuery, type Source } from "./api";

function SourceRow({ source }: { source: Source }) {
  const client = useQueryClient();
  const [showIssues, setShowIssues] = useState(false);
  const issues = useQuery({
    queryKey: ["media", "issues", source.id, source.lastScan],
    enabled: showIssues,
    queryFn: ({ signal }) =>
      request<{ path: string; reason: string }[]>(
        base + "/sources/" + source.id + "/issues",
        { signal },
      ),
  });
  const change = useMutation({
    mutationFn: (action: "remove" | "refresh" | "rebind") =>
      fetchResponse(
        base +
          "/sources/" +
          source.id +
          (action === "remove" ? "" : "/" + action),
        { method: action === "remove" ? "DELETE" : "POST" },
      ),
    onSuccess: () => client.invalidateQueries({ queryKey: ["media"] }),
  });
  const status: Record<string, string> = {
    ready: "已完成",
    pending: "等待扫描",
    scanning: "扫描中",
    error: "扫描遇到问题",
    offline: "来源离线",
  };
  return (
    <article className="panel media-source">
      <div className="media-toolbar">
        <div>
          <h3>{source.name}</h3>
          <small>
            {source.kind === "movie" ? "电影" : "剧集"} · {source.path}
          </small>
        </div>
        <div className="actions">
          <button
            className="btn"
            disabled={change.isPending || source.state === "scanning"}
            onClick={() => change.mutate("refresh")}
          >
            刷新
          </button>
          {source.bucketId === 0 && source.state === "offline" && (
            <button
              className="btn"
              disabled={change.isPending}
              onClick={() => {
                if (
                  window.confirm(
                    "请核对挂载和内容。确认当前目录是原片库后，将按当前文件重建索引。",
                  )
                )
                  change.mutate("rebind");
              }}
            >
              重新确认目录
            </button>
          )}
          <button
            className="btn"
            disabled={change.isPending}
            onClick={() => {
              if (
                window.confirm(
                  "从媒体库移除「" + source.name + "」？原文件保留。",
                )
              )
                change.mutate("remove");
            }}
          >
            移除
          </button>
        </div>
      </div>
      <p>
        {status[source.state] ?? source.state} · {source.count}{" "}
        {source.kind === "movie" ? "部" : "集"}{" "}
        {source.lastScan &&
          " · 上次完成 " + new Date(source.lastScan).toLocaleString()}
      </p>
      {source.message && <p role="alert">{source.message}</p>}
      {change.isError && <p role="alert">{change.error.message}</p>}
      <button
        className="btn"
        aria-expanded={showIssues}
        onClick={() => setShowIssues(!showIssues)}
      >
        {showIssues ? "收起" : "查看"}扫描问题
      </button>
      {showIssues &&
        (issues.isPending ? (
          <Loading />
        ) : issues.isError ? (
          <QueryError error={issues.error} retry={issues.refetch} />
        ) : issues.data.length ? (
          <ul className="media-issues">
            {issues.data.map((i) => (
              <li key={i.path + i.reason}>
                <code>{i.path}</code> · {i.reason}
              </li>
            ))}
          </ul>
        ) : (
          <p>没有扫描问题。</p>
        ))}
    </article>
  );
}
export function MediaSources() {
  const sources = useQuery({ ...sourcesQuery, refetchInterval: 3000 });
  const buckets = useQuery(bucketsQuery);
  const client = useQueryClient();
  const [name, setName] = useState("");
  const [bucket, setBucket] = useState(0);
  const [path, setPath] = useState("");
  const [kind, setKind] = useState("movie");
  const [browse, setBrowse] = useState(false);
  const add = useMutation({
    mutationFn: () =>
      request(
        base + "/sources",
        jsonBody("POST", {
          name: name.trim(),
          kind,
          bucketId: bucket,
          path: path.trim() || ".",
        }),
      ),
    onSuccess: () => {
      setName("");
      setPath("");
      void client.invalidateQueries({ queryKey: ["media"] });
    },
  });
  return (
    <>
      <PageHeading
        title="媒体库来源"
        description="选择电影或剧集目录。Fily 会只读扫描原文件和本地 NFO。"
      />
      <form
        className="panel media-source-form form"
        onSubmit={(e) => {
          e.preventDefault();
          add.mutate();
        }}
      >
        <label>
          来源名称
          <input
            required
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </label>
        <label>
          内容类型
          <select value={kind} onChange={(e) => setKind(e.target.value)}>
            <option value="movie">电影</option>
            <option value="show">剧集</option>
          </select>
        </label>
        <label>
          目录来源
          <select
            value={bucket}
            onChange={(e) => {
              setBucket(Number(e.target.value));
              setPath("");
            }}
          >
            <option value={0}>独立只读目录</option>
            {buckets.data?.map((b) => (
              <option key={b.id} value={b.id}>
                {b.name}
              </option>
            ))}
          </select>
        </label>
        <label>
          {bucket ? "桶内子目录" : "服务器目录"}
          <input
            value={path}
            required={!bucket}
            placeholder={
              bucket ? "留空表示整个存储桶" : "输入或浏览已挂载的绝对路径"
            }
            onChange={(e) => setPath(e.target.value)}
          />
        </label>
        <div className="actions">
          {!bucket && (
            <button
              type="button"
              className="btn"
              onClick={() => setBrowse(true)}
            >
              <FolderOpen size={16} />
              浏览目录
            </button>
          )}
          <button className="btn primary" disabled={add.isPending}>
            {add.isPending ? "添加中…" : "添加并扫描"}
          </button>
        </div>
        {add.isError && (
          <p className="error-box" role="alert">
            {add.error.message}
          </p>
        )}
      </form>
      {browse && (
        <DirectoryPicker
          label="选择只读媒体目录"
          initialPath={path}
          allowNewPath={false}
          allowCreate={false}
          close={() => setBrowse(false)}
          select={(v) => {
            setPath(v);
            setBrowse(false);
          }}
        />
      )}
      {sources.isPending ? (
        <Loading />
      ) : sources.isError ? (
        <QueryError error={sources.error} retry={sources.refetch} />
      ) : (
        sources.data.map((s) => <SourceRow key={s.id} source={s} />)
      )}
    </>
  );
}
