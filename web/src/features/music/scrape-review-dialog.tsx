"use client";

import { useEffect, useState } from "react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArrowLeft,
  Check,
  ChevronLeft,
  ChevronRight,
  Disc3,
  ListMusic,
  RefreshCw,
  Search,
  Sparkles,
  X,
} from "lucide-react";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import "@/components/scrape-review.css";
import { useTranslation } from "@/i18n/provider";
import { scrapeArtworkPreview } from "@/lib/scrape-artwork";
import {
  confirmMusicScrapeCandidate,
  dismissMusicScrapeReview,
  musicScrapeQueueDetailQuery,
  musicScrapeQueuePageQuery,
  scrapeMusicFetch,
  time,
  triggerMusicAutoScrape,
  type MusicScrapeReviewItem,
  type MusicScrapeTab,
  type ScrapeCandidate,
  type ScrapeMusicMetadata,
} from "./api";

type Props = {
  close: () => void;
  onEditEntry?: (entry: MusicScrapeReviewItem) => void;
};

const PAGE_SIZE = 50;

function SafeMusicThumb({ src }: { src?: string }) {
  const [broken, setBroken] = useState(false);
  const preview = scrapeArtworkPreview(src);
  return (
    <div className="scrape-review-thumb">
      {preview && !broken ? (
        // eslint-disable-next-line @next/next/no-img-element
        <img src={preview} alt="" loading="lazy" onError={() => setBroken(true)} />
      ) : (
        <Disc3 size={18} />
      )}
    </div>
  );
}

function formatRetryTime(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

export function MusicScrapeReviewDialog({ close, onEditEntry }: Props) {
  const tr = useTranslation();
  const client = useQueryClient();
  const [tab, setTab] = useState<MusicScrapeTab>("ambiguous");
  const [searchInput, setSearchInput] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  const [offset, setOffset] = useState(0);
  const [selected, setSelected] = useState<MusicScrapeReviewItem | null>(null);
  const [expandedCandKey, setExpandedCandKey] = useState<string | null>(null);
  const [candMetaMap, setCandMetaMap] = useState<Record<string, ScrapeMusicMetadata>>({});
  const [candLoadingKey, setCandLoadingKey] = useState<string | null>(null);
  const [candErrorMap, setCandErrorMap] = useState<Record<string, string>>({});

  useEffect(() => {
    const id = window.setTimeout(() => {
      setDebouncedQuery(searchInput);
      setOffset(0);
    }, 250);
    return () => window.clearTimeout(id);
  }, [searchInput]);

  const queue = useQuery({
    ...musicScrapeQueuePageQuery({
      tab,
      q: debouncedQuery,
      offset,
      limit: PAGE_SIZE,
    }),
    placeholderData: keepPreviousData,
  });

  const detail = useQuery({
    ...musicScrapeQueueDetailQuery(selected?.track.id ?? ""),
    enabled: !!selected,
  });

  const invalidate = async () => {
    await Promise.all([
      client.invalidateQueries({ queryKey: ["music", "scrape-queue"] }),
      client.invalidateQueries({ queryKey: ["music-library"] }),
    ]);
  };

  const runMutation = useMutation({
    mutationFn: (mode: "missing" | "retry" | "failed") => triggerMusicAutoScrape(mode),
    onSuccess: invalidate,
  });

  const confirmMutation = useMutation({
    mutationFn: ({
      trackId,
      providerId,
      id,
      externalIds,
    }: {
      trackId: string;
      providerId: string;
      id: string;
      externalIds?: Record<string, string>;
    }) => confirmMusicScrapeCandidate(trackId, { providerId, id, externalIds }),
    onSuccess: async () => {
      setSelected(null);
      setExpandedCandKey(null);
      await invalidate();
    },
  });

  const dismissMutation = useMutation({
    mutationFn: (trackId: string) => dismissMusicScrapeReview(trackId),
    onSuccess: async () => {
      setSelected(null);
      setExpandedCandKey(null);
      await invalidate();
    },
  });

  const busy =
    runMutation.isPending ||
    confirmMutation.isPending ||
    dismissMutation.isPending;

  const summary = queue.data?.summary;
  const items = queue.data?.items ?? [];
  const total = queue.data?.total ?? 0;
  const unmatchedTotal = (summary?.unmatched ?? 0) + (summary?.failed ?? 0);
  const failedCount = summary?.failed ?? 0;
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE));
  const currentPage = Math.floor(offset / PAGE_SIZE) + 1;

  const statusMeta = (entry: MusicScrapeReviewItem) => {
    switch (entry.status) {
      case "ambiguous": {
        const n = entry.candidates?.length ?? 0;
        return {
          label: n > 0 ? tr("{0} 个候选", n) : tr("多候选待确认"),
          cls: "is-ambiguous",
        };
      }
      case "failed":
        return { label: tr("刮削失败"), cls: "is-failed" };
      case "matched":
        return { label: tr("已自动识别"), cls: "is-matched" };
      case "locked":
        return { label: tr("已确认"), cls: "is-matched" };
      default:
        return { label: tr("未找到匹配"), cls: "" };
    }
  };

  const switchTab = (next: MusicScrapeTab) => {
    setTab(next);
    setOffset(0);
    setSelected(null);
    setExpandedCandKey(null);
  };

  const openEntry = (entry: MusicScrapeReviewItem) => {
    setSelected(entry);
    setExpandedCandKey(null);
  };

  const isPendingStatus = (status: MusicScrapeReviewItem["status"]) =>
    status === "ambiguous" || status === "unmatched" || status === "failed";

  const entryTitle = (entry: MusicScrapeReviewItem) =>
    entry.kind === "album"
      ? entry.albumTitle || entry.track.album || entry.track.title
      : entry.track.title;

  const entrySub = (entry: MusicScrapeReviewItem) =>
    entry.kind === "album"
      ? entry.artist || entry.track.albumArtist || entry.track.artist
      : [entry.track.artist, entry.track.album].filter(Boolean).join(" · ");

  const entryPath = (entry: MusicScrapeReviewItem) =>
    entry.kind === "album" && entry.albumDir ? entry.albumDir : entry.track.path;

  const formatRetryNote = (entry: MusicScrapeReviewItem) => {
    if (entry.status !== "failed") return "";
    const attempts = entry.attempts ?? 1;
    const maxAttempts = entry.maxAttempts ?? 3;
    if (attempts >= maxAttempts) {
      return tr(
        "已达自动重试上限 ({0}/{1})，可点击「重试失败项」再次尝试",
        attempts,
        maxAttempts,
      );
    }
    const at = formatRetryTime(entry.retryAfter);
    return at
      ? tr("第 {0}/{1} 次失败，将于 {2} 自动重试", attempts, maxAttempts, at)
      : tr("第 {0}/{1} 次失败，稍后将自动重试", attempts, maxAttempts);
  };

  const toggleCompare = async (cand: ScrapeCandidate) => {
    const key = `${cand.providerId}:${cand.id}`;
    if (expandedCandKey === key) {
      setExpandedCandKey(null);
      return;
    }
    setExpandedCandKey(key);
    if (candMetaMap[key]) return;
    setCandLoadingKey(key);
    setCandErrorMap((prev) => {
      const next = { ...prev };
      delete next[key];
      return next;
    });
    try {
      const meta = await scrapeMusicFetch({
        providerId: cand.providerId,
        id: cand.id,
        kind: selected?.kind === "track" ? "track" : "album",
        externalIds: cand.externalIds,
      });
      setCandMetaMap((prev) => ({ ...prev, [key]: meta }));
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      setCandErrorMap((prev) => ({ ...prev, [key]: msg }));
    } finally {
      setCandLoadingKey((prev) => (prev === key ? null : prev));
    }
  };

  const localTracks = detail.data?.tracks ?? [];
  const localCoverUrl = detail.data?.coverFileId
    ? `/api/music/cover?id=${detail.data.coverFileId}`
    : undefined;

  return (
    <Dialog
      title={tr("自动刮削队列")}
      close={close}
      busy={busy}
      className="scrape-review-dialog"
    >
      <div className="scrape-review-body">
        <div className="scrape-review-notice">
          <span>
            {summary?.running
              ? tr("正在后台增量刮削缺失元数据…")
              : tr(
                  "多候选 {0} · 未找到 {1} · 已识别 {2}",
                  summary?.ambiguous ?? 0,
                  unmatchedTotal,
                  summary?.matched ?? 0,
                )}
          </span>
          <div className="inline-actions">
            <button
              type="button"
              className="btn"
              disabled={busy || summary?.running}
              onClick={() => runMutation.mutate("missing")}
            >
              <Sparkles size={14} />
              {tr("刮削缺失条目")}
            </button>
            {failedCount > 0 && (
              <button
                type="button"
                className="btn"
                disabled={busy || summary?.running}
                onClick={() => runMutation.mutate("failed")}
              >
                <RefreshCw size={14} />
                {tr("重试失败项 ({0})", failedCount)}
              </button>
            )}
            <button
              type="button"
              className="btn"
              disabled={busy || summary?.running}
              onClick={() => runMutation.mutate("retry")}
            >
              <RefreshCw size={14} />
              {tr("重试待处理")}
            </button>
          </div>
        </div>

        {(confirmMutation.isError || dismissMutation.isError || runMutation.isError) && (
          <p className="error-text" role="alert">
            {tr.message(
              (confirmMutation.error ?? dismissMutation.error ?? runMutation.error)
                ?.message ?? "",
            )}
          </p>
        )}

        <div className="scrape-review-toolbar">
          <div className="scrape-review-tabs" role="tablist" aria-label={tr("刮削状态分类")}>
            {(
              [
                ["ambiguous", tr("多候选"), summary?.ambiguous ?? 0],
                ["unmatched", tr("未找到"), unmatchedTotal],
                ["matched", tr("已识别"), summary?.matched ?? 0],
              ] as const
            ).map(([key, label, count]) => (
              <button
                key={key}
                type="button"
                role="tab"
                className="scrape-review-tab"
                aria-selected={tab === key}
                onClick={() => switchTab(key)}
              >
                <span>{label}</span>
                <span className="scrape-review-tab-count">{count}</span>
              </button>
            ))}
          </div>

          {!selected && (
            <label className="scrape-review-search">
              <Search size={14} />
              <input
                type="search"
                aria-label={tr("搜索刮削队列")}
                placeholder={tr("搜索曲名、艺术家或路径")}
                value={searchInput}
                onChange={(e) => setSearchInput(e.target.value)}
              />
            </label>
          )}
        </div>

        {selected ? (
          <div className="scrape-review-detail">
            <div className="scrape-review-detail-bar">
              <button
                type="button"
                className="btn"
                onClick={() => {
                  setSelected(null);
                  setExpandedCandKey(null);
                }}
              >
                <ArrowLeft size={14} />
                {tr("返回列表")}
              </button>
              <div className="inline-actions">
                {onEditEntry && (
                  <button
                    type="button"
                    className="btn"
                    disabled={busy}
                    onClick={() => {
                      close();
                      onEditEntry(selected);
                    }}
                  >
                    {tr("手动刮削")}
                  </button>
                )}
                {isPendingStatus(selected.status) && (
                  <button
                    type="button"
                    className="btn"
                    disabled={busy}
                    onClick={() => dismissMutation.mutate(selected.track.id)}
                  >
                    <X size={14} />
                    {tr("忽略")}
                  </button>
                )}
              </div>
            </div>

            <div className="scrape-review-detail-card">
              <div className="scrape-review-detail-row">
                <SafeMusicThumb src={localCoverUrl} />
                <div className="scrape-review-detail-info">
                  <div className="scrape-review-detail-head">
                    <strong>{detail.data?.albumTitle || entryTitle(selected)}</strong>
                    <span className={`scrape-review-badge ${statusMeta(selected).cls}`}>
                      {statusMeta(selected).label}
                    </span>
                    {detail.data && (
                      <span className="scrape-review-badge">
                        {tr("本地 {0} 首", detail.data.trackCount)}
                      </span>
                    )}
                  </div>
                  <div className="scrape-review-detail-meta">
                    {[
                      detail.data?.artist || entrySub(selected),
                      detail.data?.year,
                      detail.data?.genre,
                    ]
                      .filter(Boolean)
                      .join(" · ")}
                  </div>
                  <div className="scrape-review-detail-path">
                    {selected.track.bucket
                      ? `${selected.track.bucket}${entryPath(selected)}`
                      : entryPath(selected)}
                  </div>
                  {selected.error && (
                    <div className="error-text" style={{ fontSize: 12 }}>
                      {selected.error}
                    </div>
                  )}
                  {selected.status === "failed" && (
                    <div className="scrape-review-retry-note">
                      {formatRetryNote(selected)}
                    </div>
                  )}
                </div>
              </div>
            </div>

            {!isPendingStatus(selected.status) &&
              selected.candidates &&
              selected.candidates.length > 0 && (
                <div>
                  <p className="scrape-review-section-title">{tr("已匹配来源")}</p>
                  <div className="scrape-review-candidate-wrap">
                    <div className="scrape-review-candidate">
                      <SafeMusicThumb src={selected.candidates[0].posterUrl || localCoverUrl} />
                      <div className="scrape-review-cand-info">
                        <div className="scrape-review-cand-head">
                          <strong>{selected.candidates[0].title}</strong>
                          {selected.candidates[0].year && (
                            <span>({selected.candidates[0].year})</span>
                          )}
                          <span className="scrape-review-badge is-matched">
                            {selected.candidates[0].providerId.toUpperCase()}
                          </span>
                        </div>
                        {selected.candidates[0].subtitle && (
                          <span className="scrape-review-cand-sub">
                            {selected.candidates[0].subtitle}
                          </span>
                        )}
                      </div>
                    </div>
                  </div>
                </div>
              )}

            {isPendingStatus(selected.status) &&
              selected.candidates &&
              selected.candidates.length > 0 && (
                <div className="scrape-review-candidates-box">
                  <ul className="scrape-review-candidates-list">
                    {selected.candidates.map((cand) => {
                      const key = `${cand.providerId}:${cand.id}`;
                      const expanded = expandedCandKey === key;
                      const candMeta = candMetaMap[key];
                      const candTracks = candMeta?.tracks ?? [];
                      const rowCount = Math.max(localTracks.length, candTracks.length);
                      return (
                        <li key={key} className="scrape-review-candidate-wrap">
                          <div className="scrape-review-candidate">
                            <SafeMusicThumb src={cand.posterUrl} />
                            <div className="scrape-review-cand-info">
                              <div className="scrape-review-cand-head">
                                <strong>{cand.title}</strong>
                                {cand.year && <span>({cand.year})</span>}
                                <span className="scrape-review-badge">
                                  {cand.providerId.toUpperCase()}
                                </span>
                              </div>
                              {cand.subtitle && (
                                <span className="scrape-review-cand-sub" title={cand.subtitle}>
                                  {cand.subtitle}
                                </span>
                              )}
                            </div>
                            <div className="inline-actions">
                              <button
                                type="button"
                                className="btn"
                                disabled={busy}
                                onClick={() => toggleCompare(cand)}
                              >
                                <ListMusic size={14} />
                                {expanded ? tr("收起对比") : tr("曲目对比")}
                              </button>
                              <button
                                type="button"
                                className="btn primary"
                                disabled={busy}
                                onClick={() =>
                                  confirmMutation.mutate({
                                    trackId: selected.track.id,
                                    providerId: cand.providerId,
                                    id: cand.id,
                                    externalIds: cand.externalIds,
                                  })
                                }
                              >
                                <Check size={14} />
                                {tr("选用")}
                              </button>
                            </div>
                          </div>

                          {expanded && (
                            <div className="scrape-review-compare">
                              {candLoadingKey === key ? (
                                <span className="scrape-review-retry-note">
                                  {tr("正在加载候选曲目…")}
                                </span>
                              ) : candErrorMap[key] ? (
                                <span className="error-text" style={{ fontSize: 12 }}>
                                  {candErrorMap[key]}
                                </span>
                              ) : candTracks.length === 0 ? (
                                <span className="scrape-review-retry-note">
                                  {tr("候选源未返回曲目列表。")}
                                </span>
                              ) : (
                                <>
                                  <div className="scrape-review-compare-head">
                                    <span>
                                      {tr("本地 {0} 首", localTracks.length)} vs{" "}
                                      {tr("候选 {0} 首", candTracks.length)}
                                    </span>
                                    {candMeta?.releaseDate && <span>{candMeta.releaseDate}</span>}
                                  </div>
                                  <div className="scrape-review-tracks-wrap">
                                    <table className="scrape-review-tracks-table">
                                      <thead>
                                        <tr>
                                          <th className="scrape-review-track-num">#</th>
                                          <th>{tr("本地曲目 ({0} 首)", localTracks.length)}</th>
                                          <th>{tr("候选曲目 ({0} 首)", candTracks.length)}</th>
                                        </tr>
                                      </thead>
                                      <tbody>
                                        {Array.from({ length: rowCount }, (_, idx) => {
                                          const loc = localTracks[idx];
                                          const rem = candTracks[idx];
                                          const locDur =
                                            loc && loc.end > loc.start
                                              ? time(loc.end - loc.start)
                                              : "";
                                          const remDur =
                                            rem?.durationSec ? time(rem.durationSec) : "";
                                          return (
                                            <tr key={idx}>
                                              <td className="scrape-review-track-num">
                                                {rem?.number || loc?.number || idx + 1}
                                              </td>
                                              <td>
                                                {loc ? (
                                                  <>
                                                    {loc.title}
                                                    {locDur && (
                                                      <span style={{ color: "var(--muted)", marginLeft: 6 }}>
                                                        {locDur}
                                                      </span>
                                                    )}
                                                  </>
                                                ) : (
                                                  <span style={{ color: "var(--muted)" }}>—</span>
                                                )}
                                              </td>
                                              <td>
                                                {rem ? (
                                                  <>
                                                    {rem.title}
                                                    {remDur && (
                                                      <span style={{ color: "var(--muted)", marginLeft: 6 }}>
                                                        {remDur}
                                                      </span>
                                                    )}
                                                  </>
                                                ) : (
                                                  <span style={{ color: "var(--muted)" }}>—</span>
                                                )}
                                              </td>
                                            </tr>
                                          );
                                        })}
                                      </tbody>
                                    </table>
                                  </div>
                                </>
                              )}
                            </div>
                          )}
                        </li>
                      );
                    })}
                  </ul>
                </div>
              )}

            {detail.isPending ? (
              <Loading />
            ) : localTracks.length > 0 ? (
              <div>
                <p className="scrape-review-section-title">
                  {tr("本地曲目 ({0} 首)", localTracks.length)}
                </p>
                <div className="scrape-review-tracks-wrap">
                  <table className="scrape-review-tracks-table">
                    <thead>
                      <tr>
                        <th className="scrape-review-track-num">#</th>
                        <th>{tr("曲目")}</th>
                        <th>{tr("艺术家")}</th>
                        <th className="scrape-review-track-dur">{tr("时长")}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {localTracks.map((t, idx) => (
                        <tr key={t.id}>
                          <td className="scrape-review-track-num">
                            {t.disc > 1 ? `${t.disc}-${t.number || idx + 1}` : t.number || idx + 1}
                          </td>
                          <td>{t.title}</td>
                          <td style={{ color: "var(--muted)" }}>{t.artist || "—"}</td>
                          <td className="scrape-review-track-dur">
                            {t.end > t.start ? time(t.end - t.start) : "—"}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>
            ) : (
              <p className="scrape-review-empty">
                {isPendingStatus(selected.status)
                  ? tr("暂无候选结果，可点击「手动刮削」搜索并应用元数据。")
                  : tr("该曲目已完成刮削识别。")}
              </p>
            )}
          </div>
        ) : queue.isPending ? (
          <Loading />
        ) : queue.isError ? (
          <QueryError error={queue.error} retry={queue.refetch} />
        ) : items.length === 0 ? (
          <div className="scrape-review-table-wrap">
            <p className="scrape-review-empty">
              {debouncedQuery.trim()
                ? tr("没有匹配搜索条件的曲目。")
                : tr("当前分类下没有曲目。")}
            </p>
          </div>
        ) : (
          <>
            <div className="scrape-review-table-wrap">
              <table className="scrape-review-table">
                <thead>
                  <tr>
                    <th className="scrape-review-cell-title">{tr("曲目")}</th>
                    <th className="scrape-review-cell-path">{tr("文件路径")}</th>
                    <th className="scrape-review-cell-status">{tr("状态")}</th>
                    <th className="scrape-review-cell-arrow" aria-label={tr("详情")} />
                  </tr>
                </thead>
                <tbody>
                  {items.map((entry) => {
                    const meta = statusMeta(entry);
                    const title = entryTitle(entry);
                    const sub = entrySub(entry);
                    const displayPath = entryPath(entry);
                    return (
                      <tr
                        key={entry.track.id}
                        tabIndex={0}
                        onClick={() => openEntry(entry)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            openEntry(entry);
                          }
                        }}
                      >
                        <td className="scrape-review-cell-title">
                          <span className="scrape-review-title-main" title={title}>
                            {title}
                          </span>
                          {sub && (
                            <span className="scrape-review-title-sub" title={sub}>
                              {sub}
                            </span>
                          )}
                        </td>
                        <td className="scrape-review-cell-path">
                          <span className="scrape-review-path" title={displayPath}>
                            {displayPath}
                          </span>
                        </td>
                        <td className="scrape-review-cell-status">
                          <span className={`scrape-review-badge ${meta.cls}`}>
                            {meta.label}
                          </span>
                        </td>
                        <td className="scrape-review-cell-arrow">
                          <ChevronRight size={15} />
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>

            <div className="scrape-review-pager">
              <span>
                {tr(
                  "第 {0}–{1} 条，共 {2} 条",
                  offset + 1,
                  Math.min(offset + items.length, total),
                  total,
                )}
              </span>
              <div className="inline-actions">
                <button
                  type="button"
                  className="btn"
                  disabled={offset === 0}
                  onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
                >
                  <ChevronLeft size={14} />
                  {tr("上一页")}
                </button>
                <span>
                  {currentPage} / {pageCount}
                </span>
                <button
                  type="button"
                  className="btn"
                  disabled={offset + PAGE_SIZE >= total}
                  onClick={() => setOffset(offset + PAGE_SIZE)}
                >
                  {tr("下一页")}
                  <ChevronRight size={14} />
                </button>
              </div>
            </div>
          </>
        )}
      </div>
    </Dialog>
  );
}
