"use client";

import { useState } from "react";
import Image from "next/image";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Dialog } from "@/components/workspace";
import { useTranslation } from "@/i18n/provider";
import { artistPhotoQuery, setArtistPhoto } from "./api";

export function ArtistPhotoDialog({ artist, close }: { artist: string; close: (message?: string) => void }) {
  const tr = useTranslation();
  const client = useQueryClient();
  const [file, setFile] = useState<File | null>(null);
  const current = useQuery(artistPhotoQuery(artist, undefined, true));
  const save = useMutation({
    mutationFn: (image: File | null) => setArtistPhoto(artist, image),
    onSuccess: async (photo) => {
      const queryKey = ["music", "artist-photo", artist];
      await client.cancelQueries({ queryKey });
      client.setQueriesData({ queryKey }, photo);
      if (!photo) void client.invalidateQueries({ queryKey });
      close(tr(photo ? "已保存艺术家照片" : "已移除自定义照片"));
    },
  });
  const tooLarge = file !== null && file.size > 10 * 1024 * 1024;

  return (
    <Dialog title={tr("更换艺术家照片")} close={() => { if (!save.isPending) close(); }} busy={save.isPending}>
      <form className="form" onSubmit={(event) => {
        event.preventDefault();
        if (file && !tooLarge && !save.isPending) save.mutate(file);
      }}>
        <strong>{artist}</strong>
        {current.data && (
          <Image className="artist-photo-preview" src={current.data.url} width={120} height={120} alt="" unoptimized />
        )}
        <label>
          {tr("选择本地图片")}
          <input
            type="file"
            accept="image/jpeg,image/png,image/webp"
            disabled={save.isPending}
            onChange={(event) => { save.reset(); setFile(event.target.files?.[0] ?? null); }}
          />
        </label>
        <small>{tr("支持 JPG、PNG、WebP，最大 10 MB。")}</small>
        {tooLarge && <p className="error-text" role="alert">{tr("图片为空或超过 10 MB")}</p>}
        {(save.error || current.error) && (
          <p className="error-text" role="alert">{tr.message((save.error ?? current.error)?.message ?? "")}</p>
        )}
        <div className="inline-actions">
          {current.data && (
            <button type="button" className="btn" disabled={save.isPending} onClick={() => save.mutate(null)}>
              {tr("移除自定义照片")}
            </button>
          )}
          <button type="button" className="btn" disabled={save.isPending} onClick={() => close()}>
            {tr("取消")}
          </button>
          <button type="submit" className="btn primary" disabled={!file || tooLarge || save.isPending}>
            {tr("保存")}
          </button>
        </div>
      </form>
    </Dialog>
  );
}
