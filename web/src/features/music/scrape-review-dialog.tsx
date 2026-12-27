"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Disc3, RefreshCw, Sparkles, X } from "lucide-react";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import { useTranslation } from "@/i18n/provider";
import {
  confirmMusicScrapeCandidate,
  dismissMusicScrapeReview,
  musicScrapeQueueQuery,
  triggerMusicAutoScrape,
  type Track,
} from "./api";

type Props = {
  close: () => void;
  onEditTrack?: (track: Track) => void;
};

export function MusicScrapeReviewDialog({ close, onEditTrack }: Props) {
  const tr = useTranslation();
  const client = useQueryClient();
  const queue = useQuery(musicScrapeQueueQuery);

  const invalidate = async () => {
    await Promise.all([
      client.invalidateQueries({ queryKey: ["music", "scrape-queue"] }),
      client.invalidateQueries({ queryKey: ["music", "library"] }),
    ]);
  };

  const runMutation = useMutation({
    mutationFn: (mode: "missing" | "retry") => triggerMusicAutoScrape(mode),
    onSuccess: invalidate,
  });

  const confirmMutation = useMutation({
    mutationFn: ({
      trackId,
      providerId,
      id,
    }: {
      trackId: string;
      providerId: string;
      id: string;
    }) => confirmMusicScrapeCandidate(trackId, { providerId, id }),
    onSuccess: invalidate,
  });

  const dismissMutation = useMutation({
    mutationFn: (trackId: string) => dismissMusicScrapeReview(trackId),
    onSuccess: invalidate,
  });

  const busy =
    runMutation.isPending ||
    confirmMutation.isPending ||
    dismissMutation.isPending;

  const summary = queue.data?.summary;
  const items = queue.data?.items ?? [];

  return (
    <Dialog
      title={tr("自动刮削队列")}
      close={close}
      busy={busy}
      className="media-scrape-dialog"
    >
      <div className="media-scrape-body">
        <div className="media-scrape-notice">
          <span>
            {summary?.running
              ? tr("正在后台增量刮削缺失元数据…")
              : tr(
                  "待确认 {0} · 未匹配 {1} · 失败 {2}",
                  summary?.ambiguous ?? 0,
                  summary?.unmatched ?? 0,
                  summary?.failed ?? 0,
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

        {queue.isPending ? (
          <Loading />
        ) : queue.isError ? (
          <QueryError error={queue.error} retry={queue.refetch} />
        ) : items.length === 0 ? (
          <p className="media-scrape-empty">
            {tr("当前没有待确认或未匹配的音乐曲目。")}
          </p>
        ) : (
          <div className="media-scrape-candidates" style={{ maxHeight: 420 }}>
            <ul className="media-scrape-list">
              {items.map((entry) => {
                const statusLabel =
                  entry.status === "ambiguous"
                    ? tr("多候选待确认")
                    : entry.status === "failed"
                      ? tr("刮削失败")
                      : tr("未找到匹配");
                return (
                  <li
                    key={entry.track.id}
                    className="media-scrape-candidate"
                    style={{ flexDirection: "column", alignItems: "stretch", gap: 8 }}
                  >
                    <div
                      style={{
                        display: "flex",
                        alignItems: "center",
                        justifyContent: "space-between",
                        gap: 8,
                        flexWrap: "wrap",
                      }}
                    >
                      <div style={{ minWidth: 0 }}>
                        <strong>{entry.track.title}</strong>{" "}
                        <span className="media-scrape-badge">{statusLabel}</span>
                        <div style={{ fontSize: 12, color: "var(--muted)" }}>
                          <code>{entry.track.path}</code>
                        </div>
                        {entry.error && (
                          <div className="error-text" style={{ fontSize: 12 }}>
                            {entry.error}
                          </div>
                        )}
                      </div>
                      <div className="inline-actions">
                        {onEditTrack && (
                          <button
                            type="button"
                            className="btn"
                            disabled={busy}
                            onClick={() => {
                              close();
                              onEditTrack(entry.track);
                            }}
                          >
                            {tr("手动刮削")}
                          </button>
                        )}
                        <button
                          type="button"
                          className="btn"
                          disabled={busy}
                          onClick={() => dismissMutation.mutate(entry.track.id)}
                        >
                          <X size={14} />
                          {tr("忽略")}
                        </button>
                      </div>
                    </div>

                    {entry.candidates && entry.candidates.length > 0 && (
                      <ul className="media-scrape-list" style={{ paddingLeft: 4 }}>
                        {entry.candidates.map((cand) => (
                          <li
                            key={`${cand.providerId}:${cand.id}`}
                            className="media-scrape-candidate"
                          >
                            <div className="media-scrape-thumb">
                              {cand.posterUrl ? (
                                // eslint-disable-next-line @next/next/no-img-element
                                <img src={cand.posterUrl} alt="" />
                              ) : (
                                <Disc3 size={18} />
                              )}
                            </div>
                            <div className="media-scrape-cand-info">
                              <div className="media-scrape-cand-head">
                                <strong>{cand.title}</strong>
                                {cand.year && <span>({cand.year})</span>}
                                <span className="media-scrape-badge">
                                  {cand.providerId.toUpperCase()}
                                </span>
                              </div>
                              {cand.subtitle && <small>{cand.subtitle}</small>}
                            </div>
                            <button
                              type="button"
                              className="btn primary"
                              disabled={busy}
                              onClick={() =>
                                confirmMutation.mutate({
                                  trackId: entry.track.id,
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
                    )}
                  </li>
                );
              })}
            </ul>
          </div>
        )}
      </div>
    </Dialog>
  );
}
