"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArrowLeft,
  Check,
  ChevronLeft,
  ChevronRight,
  ExternalLink,
  Film,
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
  asset,
  confirmMediaScrapeCandidate,
  detailUrl,
  dismissMediaScrapeReview,
  mediaScrapeQueuePageQuery,
  triggerMediaAutoScrape,
  type MediaScrapeReviewItem,
  type MediaScrapeTab,
} from "./api";

type Props = {
  close: () => void;
};

const PAGE_SIZE = 50;

function SafeMediaThumb({ src }: { src?: string }) {
  const [broken, setBroken] = useState(false);
  const preview = scrapeArtworkPreview(src);
  return (
    <div className="scrape-review-thumb is-poster">
      {preview && !broken ? (
        // eslint-disable-next-line @next/next/no-img-element
        <img src={preview} alt="" loading="lazy" onError={() => setBroken(true)} />
      ) : (
        <Film size={18} />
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

export function MediaScrapeReviewDialog({ close }: Props) {
  const tr = useTranslation();
  const client = useQueryClient();
  const [tab, setTab] = useState<MediaScrapeTab>("ambiguous");
  const [searchInput, setSearchInput] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  const [offset, setOffset] = useState(0);
  const [selected, setSelected] = useState<MediaScrapeReviewItem | null>(null);

  useEffect(() => {
    const id = window.setTimeout(() => {
      setDebouncedQuery(searchInput);
      setOffset(0);
    }, 250);
    return () => window.clearTimeout(id);
  }, [searchInput]);

  const queue = useQuery({
    ...mediaScrapeQueuePageQuery({
      tab,
      q: debouncedQuery,
      offset,
      limit: PAGE_SIZE,
    }),
    placeholderData: keepPreviousData,
  });

  const invalidate = async () => {
    await Promise.all([
      client.invalidateQueries({ queryKey: ["media", "scrape-queue"] }),
      client.invalidateQueries({ queryKey: ["media", "home"] }),
      client.invalidateQueries({ queryKey: ["media", "catalog"] }),
    ]);
  };

  const runMutation = useMutation({
    mutationFn: (mode: "missing" | "retry" | "failed") => triggerMediaAutoScrape(mode),
    onSuccess: invalidate,
  });

  const confirmMutation = useMutation({
    mutationFn: ({
      itemId,
      providerId,
      id,
    }: {
      itemId: string;
      providerId: string;
      id: string;
    }) => confirmMediaScrapeCandidate(itemId, { providerId, id }),
    onSuccess: async () => {
      setSelected(null);
      await invalidate();
    },
  });

  const dismissMutation = useMutation({
    mutationFn: (itemId: string) => dismissMediaScrapeReview(itemId),
    onSuccess: async () => {
      setSelected(null);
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

  const statusMeta = (entry: MediaScrapeReviewItem) => {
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

  const kindLabel = (entry: MediaScrapeReviewItem) => {
    const k =
      entry.item.kind === "movie"
        ? tr("电影")
        : entry.item.kind === "show"
          ? tr("剧集")
          : tr("分集");
    return [k, entry.show?.title, entry.item.year, entry.item.rating]
      .filter(Boolean)
      .join(" · ");
  };

  const switchTab = (next: MediaScrapeTab) => {
    setTab(next);
    setOffset(0);
    setSelected(null);
  };

  const isPendingStatus = (status: MediaScrapeReviewItem["status"]) =>
    status === "ambiguous" || status === "unmatched" || status === "failed";

  const formatRetryNote = (entry: MediaScrapeReviewItem) => {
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
                placeholder={tr("搜索标题或路径")}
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
                onClick={() => setSelected(null)}
              >
                <ArrowLeft size={14} />
                {tr("返回列表")}
              </button>
              <div className="inline-actions">
                <Link
                  className="btn"
                  href={detailUrl(selected.show?.id ?? selected.item.id)}
                  onClick={close}
                >
                  <ExternalLink size={14} />
                  {isPendingStatus(selected.status) ? tr("手动刮削") : tr("查看详情")}
                </Link>
                {isPendingStatus(selected.status) && (
                  <button
                    type="button"
                    className="btn"
                    disabled={busy}
                    onClick={() => dismissMutation.mutate(selected.item.id)}
                  >
                    <X size={14} />
                    {tr("忽略")}
                  </button>
                )}
              </div>
            </div>

            <div className="scrape-review-detail-card">
              <div className="scrape-review-detail-row">
                <SafeMediaThumb
                  src={selected.item.poster ? asset(selected.item.id, "poster") : undefined}
                />
                <div className="scrape-review-detail-info">
                  <div className="scrape-review-detail-head">
                    <strong>{selected.item.title}</strong>
                    {selected.item.original && selected.item.original !== selected.item.title && (
                      <span style={{ color: "var(--muted)", fontSize: 13 }}>
                        {selected.item.original}
                      </span>
                    )}
                    <span className={`scrape-review-badge ${statusMeta(selected).cls}`}>
                      {statusMeta(selected).label}
                    </span>
                  </div>
                  <div className="scrape-review-detail-meta">
                    {[
                      kindLabel(selected),
                      selected.item.genres?.join(" / "),
                    ]
                      .filter(Boolean)
                      .join(" · ")}
                  </div>
                  <div className="scrape-review-detail-path">{selected.item.path}</div>
                  {selected.item.plot && (
                    <p className="scrape-review-plot">{selected.item.plot}</p>
                  )}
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

            {selected.candidates && selected.candidates.length > 0 ? (
              <div className="scrape-review-candidates-box">
                <ul className="scrape-review-candidates-list">
                  {selected.candidates.map((cand) => (
                    <li
                      key={`${cand.providerId}:${cand.id}`}
                      className="scrape-review-candidate"
                    >
                      <SafeMediaThumb src={cand.posterUrl} />
                      <div className="scrape-review-cand-info">
                        <div className="scrape-review-cand-head">
                          <strong>{cand.title}</strong>
                          {cand.year && <span>({cand.year})</span>}
                          <span className="scrape-review-badge">
                            {cand.providerId.toUpperCase()}
                          </span>
                        </div>
                        {cand.originalTitle && cand.originalTitle !== cand.title && (
                          <span
                            className="scrape-review-cand-sub"
                            title={cand.originalTitle}
                          >
                            {cand.originalTitle}
                          </span>
                        )}
                      </div>
                      <button
                        type="button"
                        className="btn primary"
                        disabled={busy}
                        onClick={() =>
                          confirmMutation.mutate({
                            itemId: selected.item.id,
                            providerId: cand.providerId,
                            id: cand.id,
                          })
                        }
                      >
                        <Check size={14} />
                        {tr("选用")}
                      </button>
                    </li>
                  ))}
                </ul>
              </div>
            ) : (
              <p className="scrape-review-empty">
                {isPendingStatus(selected.status)
                  ? tr("暂无候选结果，可点击「手动刮削」搜索并应用元数据。")
                  : tr("该条目已完成刮削识别。")}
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
                ? tr("没有匹配搜索条件的影视条目。")
                : tr("当前分类下没有影视条目。")}
            </p>
          </div>
        ) : (
          <>
            <div className="scrape-review-table-wrap">
              <table className="scrape-review-table">
                <thead>
                  <tr>
                    <th className="scrape-review-cell-title">{tr("条目")}</th>
                    <th className="scrape-review-cell-path">{tr("文件路径")}</th>
                    <th className="scrape-review-cell-status">{tr("状态")}</th>
                    <th className="scrape-review-cell-arrow" aria-label={tr("详情")} />
                  </tr>
                </thead>
                <tbody>
                  {items.map((entry) => {
                    const meta = statusMeta(entry);
                    const sub = kindLabel(entry);
                    return (
                      <tr
                        key={entry.item.id}
                        tabIndex={0}
                        onClick={() => setSelected(entry)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            setSelected(entry);
                          }
                        }}
                      >
                        <td className="scrape-review-cell-title">
                          <span className="scrape-review-title-main" title={entry.item.title}>
                            {entry.item.title}
                          </span>
                          {sub && (
                            <span className="scrape-review-title-sub" title={sub}>
                              {sub}
                            </span>
                          )}
                        </td>
                        <td className="scrape-review-cell-path">
                          <span className="scrape-review-path" title={entry.item.path}>
                            {entry.item.path}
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
