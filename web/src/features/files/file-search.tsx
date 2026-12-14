"use client";

import { useQuery } from "@tanstack/react-query";
import { Search } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import { bucketsQuery, type Bucket } from "@/features/buckets/api";
import { request } from "@/lib/api-client";
import { useTranslation } from "@/i18n/provider";
import type { FileEntry } from "./api";
import { FileTable } from "./file-table";
import "./file-search.css";

type Directory = { bucket: Bucket; path: string };
type SearchPage = { items: FileEntry[]; hasMore: boolean };
const pageSize = 50;
const kinds = {
  folder: "文件夹", image: "图片", video: "视频", audio: "音乐", document: "文档", archive: "压缩包",
} as const;
const mb = 1024 ** 2;
const sizes = [
  { label: "不限大小" },
  { label: "小于 1 MB", max: mb - 1 },
  { label: "1 MB 至 100 MB", min: mb, max: 100 * mb - 1 },
  { label: "100 MB 至 1 GB", min: 100 * mb, max: 1024 * mb - 1 },
  { label: "1 GB 及以上", min: 1024 * mb },
] as const;

function SearchResults({ params, buckets, close }: {
  params: string;
  buckets: Bucket[];
  close: () => void;
}) {
  const tr = useTranslation();
  const [offset, setOffset] = useState(0);
  const query = useQuery({
    queryKey: ["file-search", params, offset],
    queryFn: ({ signal }) => request<SearchPage>(
      `/api/search/files?${params}&limit=${pageSize}&offset=${offset}`, { signal },
    ),
    retry: false,
    gcTime: 0,
  });
  if (query.isPending) return <Loading />;
  if (query.isError) return <QueryError error={query.error} retry={query.refetch} />;
  const { items, hasMore } = query.data;
  return (
    <>
      {items.length ? (
        <FileTable key={offset} entries={items} buckets={buckets} closeSearch={close} />
      ) : (
        <p className="empty compact" role="status">{tr("未找到匹配的文件或文件夹。")}</p>
      )}
      {(offset > 0 || hasMore) && (
        <div className="file-search-pages">
          <button className="btn" disabled={!offset} onClick={() => setOffset(offset - pageSize)}>
            {tr("上一页")}
          </button>
          <span role="status">{tr("第 {0} 页", offset / pageSize + 1)}</span>
          <button className="btn" disabled={!hasMore} onClick={() => setOffset(offset + pageSize)}>
            {tr("下一页")}
          </button>
        </div>
      )}
    </>
  );
}

function FileSearchDialog({ directory, close }: { directory?: Directory; close: () => void }) {
  const tr = useTranslation();
  const buckets = useQuery(bucketsQuery);
  const input = useRef<HTMLInputElement>(null);
  const [draft, setDraft] = useState("");
  const [composing, setComposing] = useState(false);
  const [term, setTerm] = useState("");
  const [scope, setScope] = useState(directory ? directory.path === "/" ? String(directory.bucket.id) : "directory" : "");
  const [kind, setKind] = useState("");
  const [size, setSize] = useState(0);
  const [days, setDays] = useState(0);
  const [now] = useState(() => Math.floor(Date.now() / 1000));
  const text = draft.trim();
  useEffect(() => { input.current?.focus(); }, []);
  useEffect(() => {
    if (composing || !text || text === term) return;
    const timer = window.setTimeout(() => setTerm(text), 300);
    return () => window.clearTimeout(timer);
  }, [text, term, composing]);

  const params = new URLSearchParams({ q: term });
  if (scope === "directory" && directory) {
    params.set("bucketId", String(directory.bucket.id));
    params.set("dir", directory.path);
  } else if (scope) {
    params.set("bucketId", scope);
  }
  if (kind) params.set("type", kind);
  const range = sizes[size];
  if ("min" in range) params.set("minSize", String(range.min));
  if ("max" in range) params.set("maxSize", String(range.max));
  if (days) params.set("modifiedSince", String(now - days * 86400));
  const search = params.toString();
  const tooMany = text.split(/\s+/).length > 32;

  return (
    <Dialog title={tr("搜索文件")} className="file-search-dialog" busy={false} close={close}>
      <label className="search">
        <Search size={18} />
        <input type="search" ref={input} value={draft} maxLength={1024}
          placeholder={tr("输入文件名、文件夹名或路径")} aria-label={tr("搜索文件")}
          onCompositionStart={() => setComposing(true)} onCompositionEnd={() => setComposing(false)}
          onChange={(event) => setDraft(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === "Enter" && !event.nativeEvent.isComposing) setTerm(text);
          }} />
      </label>
      <div className="file-search-filters">
        <select aria-label={tr("搜索范围")} value={scope} onChange={(event) => setScope(event.target.value)}>
          {directory && directory.path !== "/" && (
            <option value="directory">{tr("当前目录及子目录")} · {directory.path}</option>
          )}
          <option value="">{tr("全部存储桶")}</option>
          {buckets.data?.map((bucket) => (
            <option key={bucket.id} value={bucket.id}>{bucket.name}</option>
          ))}
        </select>
        <select aria-label={tr("文件类型")} value={kind} onChange={(event) => {
          setKind(event.target.value);
          if (event.target.value === "folder") setSize(0);
        }}>
          <option value="">{tr("全部类型")}</option>
          {Object.entries(kinds).map(([key, name]) => <option key={key} value={key}>{tr(name)}</option>)}
        </select>
        <select aria-label={tr("大小")} value={size} disabled={kind === "folder"}
          onChange={(event) => setSize(Number(event.target.value))}>
          {sizes.map(({ label }, index) => <option key={label} value={index}>{tr(label)}</option>)}
        </select>
        <select aria-label={tr("修改时间")} value={days} onChange={(event) => setDays(Number(event.target.value))}>
          <option value={0}>{tr("不限修改时间")}</option>
          <option value={1}>{tr("最近 24 小时")}</option>
          {[7, 30, 365].map((n) => <option key={n} value={n}>{tr("最近 {0} 天", n)}</option>)}
        </select>
      </div>
      {buckets.isError ? <QueryError error={buckets.error} retry={buckets.refetch} /> :
        tooMany ? <p className="error-box" role="alert">{tr("最多输入 32 个关键词。")}</p> :
        !text ? (
          <div className="empty compact">
            <Search size={28} />
            <p>{tr("用空格分隔多个关键词，结果需同时包含这些词。")}</p>
          </div>
        ) : composing || text !== term || buckets.isPending ? <Loading /> : (
          <SearchResults key={search} params={search} buckets={buckets.data} close={close} />
        )}
    </Dialog>
  );
}

export function FileSearchButton({ directory }: { directory?: Directory }) {
  const tr = useTranslation();
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (directory) return;
    function shortcut(event: KeyboardEvent) {
      if (!(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey ||
        event.key.toLowerCase() !== "k" || event.isComposing || document.querySelector("dialog[open]")) return;
      event.preventDefault();
      setOpen(true);
    }
    window.addEventListener("keydown", shortcut);
    return () => window.removeEventListener("keydown", shortcut);
  }, [directory]);

  const label = directory ? tr("搜索当前目录") : tr("搜索文件");
  return (
    <>
      <button className={directory ? "btn search-directory" : "search-global"}
        type="button" aria-haspopup="dialog" aria-label={label} title={label}
        aria-keyshortcuts={directory ? undefined : "Control+k Meta+k"} onClick={() => setOpen(true)}>
        <Search size={16} />
        <span>{label}</span>
        {!directory && <kbd>{typeof navigator !== "undefined" && /Mac/.test(navigator.platform) ? "⌘ K" : "Ctrl K"}</kbd>}
      </button>
      {open && <FileSearchDialog directory={directory} close={() => setOpen(false)} />}
    </>
  );
}
