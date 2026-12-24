"use client";

import { useEffect, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Dialog, Loading } from "@/components/workspace";
import { useTranslation } from "@/i18n/provider";
import {
  fetchTrackLyrics,
  libraryQuery,
  trackTitle,
  type LyricsFetchResult,
  type Track,
} from "./api";

type Props = {
  track: Track;
  close: (message?: string) => void;
};

export function LyricsDialog({ track, close }: Props) {
  const tr = useTranslation();
  const client = useQueryClient();
  const [title, setTitle] = useState(track.generatedTitle ? "" : track.title);
  const [artist, setArtist] = useState(track.artist);
  const [album, setAlbum] = useState(track.album);
  const [result, setResult] = useState<LyricsFetchResult | null>(null);

  const search = useMutation({
    mutationFn: fetchTrackLyrics,
    retry: false,
    onSuccess: (data) => setResult(data),
  });

  const save = useMutation({
    mutationFn: fetchTrackLyrics,
    retry: false,
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: libraryQuery.queryKey });
      close("已保存歌词文件。");
    },
  });

  useEffect(() => {
    search.mutate({ trackId: track.id, save: false });
    // Run once when opening the dialog for this track.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [track.id]);

  const busy = search.isPending || save.isPending;
  const lyrics = result?.lyrics;
  const content = lyrics?.synced || lyrics?.plain || "";
  const canSave = !!content && !busy;

  return (
    <Dialog
      title={tr("获取歌词")}
      busy={busy}
      className="metadata-dialog"
      close={() => close()}
    >
      <div className="form">
        <div>
          <strong>{trackTitle(track, tr)}</strong>
          <small>{track.bucket + track.path}</small>
        </div>

        <div className="scrape-inputs">
          <input
            value={title}
            disabled={busy}
            placeholder={tr("曲名")}
            onChange={(e) => setTitle(e.target.value)}
          />
          <input
            value={artist}
            disabled={busy}
            placeholder={tr("曲目艺术家")}
            onChange={(e) => setArtist(e.target.value)}
          />
          <input
            value={album}
            disabled={busy}
            placeholder={tr("专辑名")}
            onChange={(e) => setAlbum(e.target.value)}
          />
        </div>

        <div className="inline-actions">
          <button
            type="button"
            className="btn"
            disabled={busy}
            onClick={() =>
              search.mutate({
                trackId: track.id,
                title: title.trim() || undefined,
                artist: artist.trim() || undefined,
                album: album.trim() || undefined,
                save: false,
              })
            }
          >
            {search.isPending ? tr("正在搜索…") : tr("重新搜索")}
          </button>
        </div>

        {search.isPending && !result ? (
          <Loading />
        ) : search.error ? (
          <p role="alert" className="error-text">
            {tr.message(search.error.message)}
          </p>
        ) : lyrics ? (
          lyrics.instrumental && !content ? (
            <p className="empty-state">{tr("该曲目为纯音乐，无歌词内容。")}</p>
          ) : (
            <>
              <small>
                {lyrics.synced
                  ? tr("已匹配同步歌词（.lrc）")
                  : tr("已匹配纯文本歌词")}
                {result?.path ? " · " + result.path : ""}
              </small>
              <pre className="lyrics-preview">{content}</pre>
            </>
          )
        ) : null}

        {save.error && (
          <p role="alert" className="error-text">
            {tr.message(save.error.message)}
          </p>
        )}

        <div className="metadata-footer">
          <button
            type="button"
            className="btn"
            disabled={busy}
            onClick={() => close()}
          >
            {tr("取消")}
          </button>
          <button
            type="button"
            className="btn primary"
            disabled={!canSave}
            onClick={() =>
              save.mutate({
                trackId: track.id,
                title: title.trim() || undefined,
                artist: artist.trim() || undefined,
                album: album.trim() || undefined,
                save: true,
              })
            }
          >
            {save.isPending ? tr("正在保存…") : tr("保存为 .lrc")}
          </button>
        </div>
      </div>
    </Dialog>
  );
}
