"use client";

import { useTranslation } from "@/i18n/provider";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Film, FolderCog } from "lucide-react";
import Image from "next/image";
import Link from "next/link";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { request } from "@/lib/api-client";
import { asset, base, detailUrl, isScanning, sourcesQuery, type MediaItem } from "./api";

export function Poster({ item }: { item: MediaItem }) {
  const [failed, setFailed] = useState(false);
  return (
    <div className="media-poster">
      {item.poster && !failed ? (
        <Image
          fill
          unoptimized
          sizes="(max-width: 600px) 40vw, 180px"
          src={asset(item.id, "poster")}
          alt=""
          onError={() => setFailed(true)}
        />
      ) : (
        <span>
          <Film size={24} />
          {item.title}
        </span>
      )}
    </div>
  );
}

export function MediaLibrary() {
  const tr = useTranslation();
  const [kind, setKind] = useState("movie");
  const [search, setSearch] = useState("");
  const [offset, setOffset] = useState(0);
  const sources = useQuery(sourcesQuery);
  const selected = sources.data?.filter((source) => source.kind === kind);
  const scanning = selected?.some(isScanning);
  const revision = selected?.map(({ id, lastScan }) => [id, lastScan]);
  const catalog = useQuery({
    queryKey: ["media", "catalog", kind, search, offset, revision],
    enabled: !sources.isPending,
    queryFn: ({ signal }) =>
      request<{ items: MediaItem[]; more: boolean }>(
        base +
          "/catalog?" +
          new URLSearchParams({ kind, q: search, offset: String(offset) }),
        { signal },
      ),
  });
  return (
    <>
      <PageHeading
        title={tr("媒体")}
        description={tr("浏览电影与剧集。")}
        action={
          <Link className="btn" href="/settings/media">
            <FolderCog size={16} />
            {tr("管理来源")}
          </Link>
        }
      />
      <div className="media-toolbar">
        <div className="actions">
          {[
            ["movie", tr("电影")],
            ["show", tr("剧集")],
          ].map(([value, label]) => (
            <button
              className={"btn" + (kind === value ? " primary" : "")}
              aria-pressed={kind === value}
              key={value}
              onClick={() => {
                setOffset(0);
                setKind(value);
              }}
            >
              {label}
            </button>
          ))}
        </div>
        <input
          type="search"
          aria-label={tr("搜索影视")}
          placeholder={tr("搜索片名、原名或文件名")}
          value={search}
          onChange={(e) => {
            setOffset(0);
            setSearch(e.target.value);
          }}
        />
      </div>
      {scanning && (
        <p role="status" className="media-scan-status">{tr("正在后台扫描，完成后会自动更新。")}</p>
      )}
      {catalog.isPending ? (
        <Loading />
      ) : catalog.isError ? (
        <QueryError error={catalog.error} retry={catalog.refetch} />
      ) : catalog.data.items.length ? (
        <div className="media-wall">
          {catalog.data.items.map((item) => (
            <Link
              key={item.id}
              className="media-card"
              href={detailUrl(item.id)}
            >
              <Poster item={item} />
              <strong>{item.title}</strong>
              <small>
                {[
                  item.year,
                  sources.data?.find((s) => s.id === item.sourceId)?.name,
                ]
                  .filter(Boolean)
                  .join(" · ")}
              </small>
            </Link>
          ))}
        </div>
      ) : scanning ? null : (
        <div className="empty">
          <Film />
          <h3>{search ? tr("没有匹配的影片") : tr("片库中暂无条目")}</h3>
          {!search && (
            <Link className="btn" href="/settings/media">
              {tr("查看媒体来源")}
            </Link>
          )}
        </div>
      )}
      {(offset > 0 || catalog.data?.more) && (
        <div className="actions media-pages">
          <button
            className="btn"
            disabled={!offset}
            onClick={() => setOffset(offset - 60)}
          >
            {tr("上一页")}
          </button>
          <span>{tr("第 {0} 页", Math.floor(offset / 60) + 1)}</span>
          <button
            className="btn"
            disabled={!catalog.data?.more}
            onClick={() => setOffset(offset + 60)}
          >
            {tr("下一页")}
          </button>
        </div>
      )}
    </>
  );
}
