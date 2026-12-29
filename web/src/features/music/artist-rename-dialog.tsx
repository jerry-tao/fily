"use client";

import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Dialog } from "@/components/workspace";
import { useTranslation } from "@/i18n/provider";
import { invalidateMusicQueries, mergeArtists, type Track } from "./api";

type Props = {
  artist: string;
  tracks?: Track[];
  albumCount?: number;
  trackCount?: number;
  close: (message?: string, nextArtist?: string) => void;
};

export function ArtistRenameDialog({
  artist,
  tracks,
  albumCount: albumCountProp,
  trackCount: trackCountProp,
  close,
}: Props) {
  const tr = useTranslation();
  const client = useQueryClient();
  const [name, setName] = useState(artist);
  const albumCount = albumCountProp ?? new Set((tracks ?? []).map((track) => track.group)).size;
  const trackCount = trackCountProp ?? (tracks?.length ?? 0);
  const nextName = name.trim();
  const unchanged = nextName === artist.trim();

  const rename = useMutation({
    mutationFn: () =>
      mergeArtists({
        canonicalName: nextName,
        aliases: [artist],
        syncNfo: true,
      }),
    onSuccess: async (result) => {
      await Promise.all([
        invalidateMusicQueries(client),
        client.invalidateQueries({ queryKey: ["music", "artist-aliases"] }),
        client.invalidateQueries({ queryKey: ["music", "artist-suggestions"] }),
      ]);
      close(
        result.syncedAlbums > 0
          ? tr(
              "已重命名为「{0}」，并同步 {1} 个专辑。",
              result.canonicalName,
              result.syncedAlbums,
            )
          : tr("已重命名为「{0}」。", result.canonicalName),
        result.canonicalName,
      );
    },
  });

  const busy = rename.isPending;

  return (
    <Dialog
      title={tr("重命名艺术家")}
      close={() => {
        if (!busy) close();
      }}
      busy={busy}
    >
      <form
        className="form"
        onSubmit={(event) => {
          event.preventDefault();
          if (!nextName || unchanged || busy) return;
          rename.mutate();
        }}
      >
        <div>
          <strong>{artist}</strong>
          <small>
            {tr(
              "将批量更新该艺术家的 {0} 张专辑、{1} 首歌曲的专辑艺术家信息。",
              albumCount,
              trackCount,
            )}
          </small>
        </div>
        <label>
          {tr("新的艺术家名称")}
          <input
            autoFocus
            required
            value={name}
            disabled={busy}
            onChange={(event) => setName(event.target.value)}
          />
        </label>
        {rename.error && (
          <p className="error-text" role="alert">
            {tr.message(rename.error.message)}
          </p>
        )}
        <div className="inline-actions" style={{ justifyContent: "flex-end" }}>
          <button
            type="button"
            className="btn"
            disabled={busy}
            onClick={() => close()}
          >
            {tr("取消")}
          </button>
          <button
            type="submit"
            className="btn primary"
            disabled={busy || !nextName || unchanged}
          >
            {busy ? tr("正在重命名…") : tr("重命名")}
          </button>
        </div>
      </form>
    </Dialog>
  );
}
