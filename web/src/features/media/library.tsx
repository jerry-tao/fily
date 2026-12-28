"use client";

import { useTranslation } from "@/i18n/provider";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Film } from "lucide-react";
import Image from "next/image";
import Link from "next/link";
import { useRouter } from "next/navigation";
import {
  LibraryHeading,
  LibrarySelect,
  LibraryToolbar,
  ResetLibraryFilters,
} from "@/components/library-controls";
import { Loading, QueryError } from "@/components/workspace";
import { request } from "@/lib/api-client";
import { useUrlParams } from "@/lib/navigation";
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
type MediaSort =
  | "title"
  | "title_desc"
  | "added_desc"
  | "year_desc"
  | "year_asc"
  | "rating_desc";

type MediaFacets = {
  genres: string[];
  years: string[];
};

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
  refresh,
}: {
  item: MediaItem;
  progress?: number;
  rev?: number;
  refresh?: boolean;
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
          src={asset(item.id, "poster", rev, refresh)}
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

export function MediaLibrary({ tab = "home" }: { tab?: MediaTab }) {
  const tr = useTranslation();
  const router = useRouter();
  const { params, setParams } = useUrlParams();
  const search = params.get("q") ?? "";
  const sortParam = params.get("sort") ?? "title";
  const sort: MediaSort = [
    "title",
    "title_desc",
    "added_desc",
    "year_desc",
    "year_asc",
    "rating_desc",
  ].includes(sortParam)
    ? (sortParam as MediaSort)
    : "title";
  const genre = params.get("genre") ?? "";
  const year = params.get("year") ?? "";
  const sourceId = params.get("source") ?? "";
  const pageNumber = Math.max(1, Number(params.get("page")) || 1);
  const offset = (pageNumber - 1) * 60;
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
  const facets = useQuery({
    queryKey: ["media", "facets", tab, revision],
    enabled: !sources.isPending && tab !== "home",
    queryFn: ({ signal }) =>
      request<MediaFacets>(
        base + "/facets?" + new URLSearchParams({ kind: tab }),
        { signal },
      ),
  });
  const catalog = useQuery({
    queryKey: [
      "media",
      "catalog",
      tab,
      search,
      sort,
      genre,
      year,
      sourceId,
      offset,
      revision,
    ],
    enabled: !sources.isPending && tab !== "home",
    queryFn: ({ signal }) => {
      const params = new URLSearchParams({
        kind: tab,
        q: search,
        sort,
        offset: String(offset),
      });
      if (genre) params.set("genre", genre);
      if (year) params.set("year", year);
      if (sourceId) params.set("sourceId", sourceId);
      return request<{ items: MediaItem[]; more: boolean }>(
        base + "/catalog?" + params,
        { signal },
      );
    },
  });
  const hasFilters = Boolean(genre || year || sourceId);
  const resetFilters = () => {
    setParams({ genre: null, year: null, source: null, page: null });
  };
  return (
    <>
      <LibraryHeading
        title={tr("媒体")}
        description={tr("浏览电影与剧集。")}
        sourcesHref="/settings/media"
        reviewCount={pendingReviewCount}
        reviewing={scrapeQueue.data?.summary.running}
        onReview={() => setReviewOpen(true)}
        onRefresh={() => Promise.all([
          sources.refetch(),
          scrapeQueue.refetch(),
          ...(tab === "home" ? [home.refetch()] : [facets.refetch(), catalog.refetch()]),
        ])}
      />
      {reviewOpen && (
        <MediaScrapeReviewDialog close={() => setReviewOpen(false)} />
      )}
      <LibraryToolbar
        label={tr("媒体库视图")}
        views={[
          ["home", tr("首页")],
          ["movie", tr("电影")],
          ["show", tr("剧集")],
        ]}
        currentView={tab}
        onViewChange={(view) => {
          router.push(view === "home" ? "/media" : view === "movie" ? "/media/movies" : "/media/shows");
        }}
        search={tab !== "home" ? {
          label: tr("搜索影视"),
          placeholder: tr("搜索片名、原名或文件名"),
          value: search,
          onChange: (value) => {
            setParams({ q: value || null, page: null });
          },
        } : undefined}
      >
        {tab !== "home" && (
          <>
            <LibrarySelect
              label={tr("排序")}
              sort
              value={sort}
              onChange={(value) => {
                setParams({ sort: value === "title" ? null : value, page: null });
              }}
            >
              <option value="title">{tr("片名 A–Z")}</option>
              <option value="title_desc">{tr("片名 Z–A")}</option>
              <option value="added_desc">{tr("最近新增")}</option>
              <option value="year_desc">{tr("年份（新到旧）")}</option>
              <option value="year_asc">{tr("年份（旧到新）")}</option>
              <option value="rating_desc">{tr("评分（高到低）")}</option>
            </LibrarySelect>
            {!!facets.data?.genres.length && (
              <LibrarySelect
                label={tr("类型")}
                value={genre}
                onChange={(value) => {
                  setParams({ genre: value || null, page: null });
                }}
              >
                <option value="">{tr("全部类型")}</option>
                {facets.data.genres.map((g) => (
                  <option key={g} value={g}>{g}</option>
                ))}
              </LibrarySelect>
            )}
            {!!facets.data?.years.length && (
              <LibrarySelect
                label={tr("年份")}
                value={year}
                onChange={(value) => {
                  setParams({ year: value || null, page: null });
                }}
              >
                <option value="">{tr("全部年份")}</option>
                {facets.data.years.map((y) => (
                  <option key={y} value={y}>{y}</option>
                ))}
                <option value="unknown">{tr("未知年份")}</option>
              </LibrarySelect>
            )}
            {selected && selected.length > 1 && (
              <LibrarySelect
                label={tr("来源")}
                value={sourceId}
                onChange={(value) => {
                  setParams({ source: value || null, page: null });
                }}
              >
                <option value="">{tr("全部来源")}</option>
                {selected.map((s) => (
                  <option key={s.id} value={String(s.id)}>{s.name}</option>
                ))}
              </LibrarySelect>
            )}
            {hasFilters && <ResetLibraryFilters onClick={resetFilters} />}
          </>
        )}
      </LibraryToolbar>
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
                  item.rating && Number(item.rating) > 0
                    ? `★ ${item.rating}`
                    : "",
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
          <h3>
            {search || hasFilters
              ? tr("没有匹配的影片")
              : tr("片库中暂无条目")}
          </h3>
          {hasFilters ? (
            <button type="button" className="btn" onClick={resetFilters}>
              {tr("重置筛选")}
            </button>
          ) : (
            !search && (
              <Link className="btn" href="/settings/media">
                {tr("查看媒体来源")}
              </Link>
            )
          )}
        </div>
      )}
      {tab !== "home" && (offset > 0 || catalog.data?.more) && (
        <div className="actions media-pages">
          <button
            className="btn"
            disabled={!offset}
            onClick={() =>
              setParams(
                { page: pageNumber - 1 > 1 ? String(pageNumber - 1) : null },
                { push: true },
              )
            }
          >
            {tr("上一页")}
          </button>
          <span>{tr("第 {0} 页", pageNumber)}</span>
          <button
            className="btn"
            disabled={!catalog.data?.more}
            onClick={() =>
              setParams({ page: String(pageNumber + 1) }, { push: true })
            }
          >
            {tr("下一页")}
          </button>
        </div>
      )}
    </>
  );
}
