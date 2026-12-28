"use client";

import { useTranslation } from "@/i18n/provider";
import { useQuery } from "@tanstack/react-query";
import { ArrowLeft, ChevronLeft, ChevronRight, CirclePlay, Images, RotateCw, Video } from "lucide-react";
import { type ReactNode } from "react";
import { Loading, QueryError } from "@/components/workspace";
import { groupLabel, pageSize, photosQuery, type Selection } from "./api";
import { PhotoPreview, Thumbnail } from "./photo-preview";
import { useUrlParams } from "@/lib/navigation";

export function LibraryBar({
  title,
  count,
  back,
  refresh,
  fetching,
  action,
}: {
  title: string;
  count?: string;
  back?: () => void;
  refresh: () => void;
  fetching: boolean;
  action?: ReactNode;
}) {
  const tr = useTranslation();
  return (
    <div className="panel-bar">
      <div className="photo-panel-title">
        {back && (
          <button className="icon-btn" aria-label={tr("返回分组")} onClick={back}>
            <ArrowLeft size={18} />
          </button>
        )}
        <h2>{title}</h2>
        {count && <span>{count}</span>}
      </div>
      <div className="people-row">
        {action}
        <button className="btn square" aria-label={tr("刷新照片")} disabled={fetching} onClick={refresh}>
          <RotateCw size={15} className={fetching ? "spin" : ""} />
        </button>
      </div>
    </div>
  );
}

export function Gallery({
  sources,
  selection,
  back,
  action,
}: {
  sources: number[];
  selection: Selection | null;
  back?: () => void;
  action?: ReactNode;
}) {
  const tr = useTranslation();
  const { params, setParams } = useUrlParams();
  const page = Math.max(0, (Number(params.get("page")) || 1) - 1);
  const openId = params.get("photo") ? Number(params.get("photo")) : null;
  const setPage = (next: number) =>
    setParams(
      { page: next > 0 ? String(next + 1) : null, photo: null },
      { push: next !== page },
    );
  const query = useQuery(photosQuery(sources, selection, page));
  const photos = query.data?.photos ?? [];
  const total = query.data?.total;
  const pages = Math.ceil((total ?? 0) / pageSize);
  const index = photos.findIndex((photo) => photo.id === openId);
  const current = photos[index];
  const inFolder = selection?.kind === "folder";
  return (
    <section className={inFolder ? "folder-media" : "panel photo-panel"} aria-label={inFolder ? tr("目录照片 {0}", selection.key) : undefined}>
      {!inFolder && <LibraryBar
        title={selection ? groupLabel(selection, tr) : tr("全部照片")}
        count={total === undefined ? undefined : selection?.kind === "person" ? tr("{0} 张照片", total) : tr("{0} 项", total)}
        back={selection ? back : undefined}
        action={action}
        refresh={query.refetch}
        fetching={query.isFetching}
      />}
      {query.isPending ? (
        <Loading />
      ) : query.isError ? (
        <QueryError error={query.error} retry={query.refetch} />
      ) : photos.length === 0 ? (
        <div className="empty compact">
          <Images size={30} />
          <h3>{page > 0 ? tr("此页已没有照片") : tr("暂无照片")}</h3>
          {page > 0 ? (
            <button className="btn" onClick={() => setPage(0)}>
              {tr("返回第一页")}
            </button>
          ) : (
            <p>{selection ? tr("这个分组中已没有照片。") : tr("来源中已索引的照片和视频会显示在这里。")}</p>
          )}
        </div>
      ) : (
        <div className="photo-grid">
          {photos.map((photo) => (
            <button
              className="photo-tile"
              key={photo.id}
              aria-label={tr("预览 {0} / {1}", photo.bucketName, photo.fileName)}
              onClick={() => setParams({ photo: String(photo.id) }, { push: true })}
            >
              <span className="photo-frame">
                <Thumbnail photo={photo} />
                {(photo.live || photo.video) && (
                  <span className="media-type">
                    {photo.video ? <Video size={12} /> : <CirclePlay size={12} />}
                    {photo.video ? tr("视频") : tr("实况")}
                  </span>
                )}
              </span>
              <span className="photo-name" title={photo.fileName}>
                {photo.fileName}
              </span>
              <span className="photo-bucket" title={photo.bucketName}>{photo.bucketName}</span>
            </button>
          ))}
        </div>
      )}
      {pages > 1 && photos.length > 0 && (
        <nav className="photo-pages" aria-label={tr("照片分页")}>
          <button className="btn" disabled={page === 0} onClick={() => setPage(page - 1)}>
            <ChevronLeft size={16} />
            {tr("上一页")}
          </button>
          <span>
            {page + 1} / {pages}
          </span>
          <button className="btn" disabled={page + 1 >= pages} onClick={() => setPage(page + 1)}>
            {tr("下一页")}
            <ChevronRight size={16} />
          </button>
        </nav>
      )}
      {current && (
        <PhotoPreview
          photo={current}
          close={() => setParams({ photo: null })}
          previous={
            index > 0
              ? () => setParams({ photo: String(photos[index - 1].id) })
              : undefined
          }
          next={
            index + 1 < photos.length
              ? () => setParams({ photo: String(photos[index + 1].id) })
              : undefined
          }
        />
      )}
    </section>
  );
}
