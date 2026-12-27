"use client";

import { useTranslation } from "@/i18n/provider";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Film, FolderCog, Sparkles } from "lucide-react";
import Image from "next/image";
import Link from "next/link";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { request } from "@/lib/api-client";
import {
  asset,
  base,
  detailUrl,
  isScanning,
  mediaScrapeSummaryQuery,
  numberLabel,
  playUrl,
  sourcesQuery,
  type MediaHome,
  type MediaItem,
} from "./api";
import { MediaScrapeReviewDialog } from "./scrape-review-dialog";

type MediaTab = "home" | "movie" | "show";

function formatClock(seconds: number) {
  const total = Math.max(0, Math.floor(seconds));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  const pad = (n: number) => String(n).padStart(2, "0");
  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${m}:${pad(s)}`;
}

export function Poster({
  item,
  progress,
  rev,
}: {
  item: MediaItem;
  progress?: number;
  rev?: number;
}) {
  const [failed, setFailed] = useState(false);
  const ratio = progress !== undefined ? Math.min(1, Math.max(0, progress)) : 0;
  return (
    <div className="media-poster">
      {item.poster && !failed ? (
        <Image
          fill
          unoptimized
          sizes="(max-width: 600px) 40vw, 180px"
          src={asset(item.id, "poster", rev)}
          alt=""
          onError={() => setFailed(true)}
        />
      ) : (
        <span>
          <Film size={24} />
          {item.title}
        </span>
      )}
      {ratio > 0 && (
        <div className="media-progress" aria-hidden="true">
          <i style={{ width: `${Math.round(ratio * 100)}%` }} />
        </div>
      )}
    </div>
  );
}

export function MediaLibrary() {
  const tr = useTranslation();
  const [tab, setTab] = useState<MediaTab>("home");
  const [search, setSearch] = useState("");
  const [offset, setOffset] = useState(0);
  const [reviewOpen, setReviewOpen] = useState(false);
  const sources = useQuery(sourcesQuery);
  const scrapeQueue = useQuery(mediaScrapeSummaryQuery);
  const pendingReviewCount =
    (scrapeQueue.data?.summary.ambiguous ?? 0) +
    (scrapeQueue.data?.summary.unmatched ?? 0) +
    (scrapeQueue.data?.summary.failed ?? 0);
  const selected =
    tab === "home"
      ? sources.data
      : sources.data?.filter(
          (source) => source.kind === tab || source.kind === "mixed",
        );
  const scanning = selected?.some(isScanning);
  const revision = selected?.map(({ id, lastScan }) => [id, lastScan]);
  const home = useQuery({
    queryKey: ["media", "home", revision],
    enabled: !sources.isPending && tab === "home",
    staleTime: 0,
    queryFn: ({ signal }) => request<MediaHome>(base + "/home", { signal }),
  });
  const catalog = useQuery({
    queryKey: ["media", "catalog", tab, search, offset, revision],
    enabled: !sources.isPending && tab !== "home",
    queryFn: ({ signal }) =>
      request<{ items: MediaItem[]; more: boolean }>(
        base +
          "/catalog?" +
          new URLSearchParams({ kind: tab, q: search, offset: String(offset) }),
        { signal },
      ),
  });
  return (
    <>
      <PageHeading
        title={tr("媒体")}
        description={tr("浏览电影与剧集。")}
        action={
          <div className="inline-actions">
            <button
              type="button"
              className="btn"
              onClick={() => setReviewOpen(true)}
            >
              <Sparkles size={16} />
              {scrapeQueue.data?.summary.running
                ? tr("自动刮削中…")
                : pendingReviewCount > 0
                  ? tr("待确认 ({0})", pendingReviewCount)
                  : tr("自动刮削")}
            </button>
            <Link className="btn" href="/settings/media">
              <FolderCog size={16} />
              {tr("管理来源")}
            </Link>
          </div>
        }
      />
      {reviewOpen && (
        <MediaScrapeReviewDialog close={() => setReviewOpen(false)} />
      )}
      <div className="media-toolbar">
        <div className="actions">
          {(
            [
              ["home", tr("首页")],
              ["movie", tr("电影")],
              ["show", tr("剧集")],
            ] as const
          ).map(([value, label]) => (
            <button
              className={"btn" + (tab === value ? " primary" : "")}
              aria-pressed={tab === value}
              key={value}
              onClick={() => {
                setOffset(0);
                setTab(value);
              }}
            >
              {label}
            </button>
          ))}
        </div>
        {tab !== "home" && (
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
        )}
      </div>
      {scanning && (
        <p role="status" className="media-scan-status">
          {tr("正在后台扫描，完成后会自动更新。")}
        </p>
      )}
      {tab === "home" ? (
        home.isPending ? (
          <Loading />
        ) : home.isError ? (
          <QueryError error={home.error} retry={home.refetch} />
        ) : home.data.history.length || home.data.recent.length ? (
          <div className="media-home">
            <section className="media-section">
              <h2>{tr("播放历史")}</h2>
              {home.data.history.length ? (
                <div className="media-wall">
                  {home.data.history.map((entry) => {
                    const posterItem = entry.show ?? entry.item;
                    const title = entry.show ? entry.show.title : entry.item.title;
                    const progress =
                      entry.duration > 0 ? entry.position / entry.duration : 0;
                    const progressText =
                      entry.position > 0 && entry.duration > 0
                        ? `${formatClock(entry.position)} / ${formatClock(entry.duration)}`
                        : entry.position > 0
                          ? formatClock(entry.position)
                          : "";
                    const subtitle = entry.show
                      ? [numberLabel(entry.item), entry.item.title]
                          .filter(Boolean)
                          .join(" · ")
                      : [entry.item.year, progressText].filter(Boolean).join(" · ");
                    return (
                      <Link
                        key={entry.item.id}
                        className="media-card"
                        href={playUrl(entry.item.id)}
                      >
                        <Poster item={posterItem} progress={progress} />
                        <strong>{title}</strong>
                        {subtitle && <small>{subtitle}</small>}
                      </Link>
                    );
                  })}
                </div>
              ) : (
                <p className="media-section-empty">{tr("暂无播放记录")}</p>
              )}
            </section>
            <section className="media-section">
              <h2>{tr("最近新增")}</h2>
              {home.data.recent.length ? (
                <div className="media-wall">
                  {home.data.recent.map((item) => (
                    <Link
                      key={item.id}
                      className="media-card"
                      href={detailUrl(item.id)}
                    >
                      <Poster item={item} />
                      <strong>{item.title}</strong>
                      <small>
                        {[
                          item.kind === "show" ? tr("剧集") : tr("电影"),
                          item.year,
                          sources.data?.find((s) => s.id === item.sourceId)?.name,
                        ]
                          .filter(Boolean)
                          .join(" · ")}
                      </small>
                    </Link>
                  ))}
                </div>
              ) : (
                <p className="media-section-empty">{tr("片库中暂无条目")}</p>
              )}
            </section>
          </div>
        ) : scanning ? null : (
          <div className="empty">
            <Film />
            <h3>{tr("片库中暂无条目")}</h3>
            <Link className="btn" href="/settings/media">
              {tr("查看媒体来源")}
            </Link>
          </div>
        )
      ) : catalog.isPending ? (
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
      {tab !== "home" && (offset > 0 || catalog.data?.more) && (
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
