import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  ChevronRight,
  Download,
  Eye,
  FileSearch,
  Folder,
  FolderInput,
  FolderOpen,
  Music2,
  Pencil,
  Trash2,
} from "lucide-react";
import Link from "next/link";
import { useMemo, useState } from "react";
import { Dialog } from "@/components/workspace";
import type { Bucket } from "@/features/buckets/api";
import { fileTrack } from "@/features/music/api";
import { usePlayer } from "@/features/music/player";
import { useTranslation } from "@/i18n/provider";
import { RequestError } from "@/lib/api-client";
import { formatBytes, formatTime } from "@/lib/format";
import { deleteFile, transferUrl, type FileEntry } from "./api";
import { invalidateFileQueries, MoveFileDialog, RenameFileDialog } from "./file-dialogs";
import { FilePreview } from "./file-preview";
import { sortFileEntries, toggleFileSort, type FileSort, type FileSortKey } from "./file-sort";

export function directoryUrl(id: number, path: string) {
  const segments = path
    .split("/")
    .filter(Boolean)
    .map((segment) => "/" + encodeURIComponent(segment))
    .join("");
  return `/files/${id}${segments}`;
}

function DeleteFileDialog({
  file,
  bucket,
  close,
  onDeleted,
}: {
  file: FileEntry;
  bucket: Bucket;
  close: () => void;
  onDeleted: () => void;
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const invalidate = () => invalidateFileQueries(client);
  const remove = useMutation({
    mutationFn: () => deleteFile(bucket.name, file.path),
    onSuccess: async () => {
      await invalidate();
      onDeleted();
      close();
    },
    onError: (error) => {
      if (error instanceof RequestError && error.status === 404) {
        void invalidate();
      }
    },
  });
  return (
    <Dialog title={file.isDir ? tr("删除文件夹") : tr("删除文件")} close={close} busy={remove.isPending}>
      <p>
        {file.isDir
          ? tr("将从磁盘和 Fily 索引中永久删除文件夹「{0}」及其中的所有内容，此操作无法恢复。", file.name)
          : tr("将从磁盘和 Fily 索引中永久删除「{0}」，此操作无法恢复。", file.name)}
      </p>
      <p className="path-cell">{bucket.name}{file.path}</p>
      {Boolean(bucket.backups?.length) && (
        <p>{tr("下次同步时，此更改也会同步到已配置的备份目标。")}</p>
      )}
      {remove.error && (
        <p role="alert" className="error-text">
          {tr.message(remove.error.message)}
        </p>
      )}
      <div className="actions">
        <button type="button" className="btn" onClick={close} disabled={remove.isPending}>
          {tr("取消")}
        </button>
        <button type="button" className="btn danger" disabled={remove.isPending} onClick={() => remove.mutate()}>
          {remove.isPending ? tr("正在删除…") : tr("永久删除")}
        </button>
      </div>
    </Dialog>
  );
}

export function FileTable({
  entries,
  buckets,
  closeSearch,
  sort,
  onSortChange,
  showDirSize = false,
}: {
  entries: FileEntry[];
  buckets: Bucket[];
  closeSearch?: () => void;
  sort?: FileSort;
  onSortChange?: (next: FileSort) => void;
  showDirSize?: boolean;
}) {
  const tr = useTranslation();
  const music = usePlayer();
  const [preview, setPreview] = useState<{ file: FileEntry; bucket: Bucket } | null>(null);
  const [renaming, setRenaming] = useState<{ file: FileEntry; bucket: Bucket } | null>(null);
  const [moving, setMoving] = useState<{ file: FileEntry; bucket: Bucket } | null>(null);
  const [deleting, setDeleting] = useState<{ file: FileEntry; bucket: Bucket } | null>(null);
  const rows = useMemo(
    () => (sort ? sortFileEntries(entries, sort, tr.locale) : entries),
    [entries, sort, tr.locale],
  );
  const byId = new Map(buckets.map((bucket) => [bucket.id, bucket]));
  function availableBucket(file: FileEntry) {
    const bucket = byId.get(file.bucketId);
    if (closeSearch && bucket?.markerStatus && bucket.markerStatus !== "ready") return undefined;
    return bucket;
  }
  function play(entry: FileEntry) {
    const tracks = rows.flatMap((file) => {
      const bucket = availableBucket(file);
      return bucket && file.playableAudio ? [fileTrack(file, bucket.name)] : [];
    });
    music.start(tracks, tracks.findIndex((track) => track.fileId === entry.id));
    closeSearch?.();
  }

  function renderHeader(key: FileSortKey, label: string) {
    if (!sort || !onSortChange) {
      return <th>{label}</th>;
    }
    const active = sort.key === key;
    const ariaSort = active ? (sort.direction === "asc" ? "ascending" : "descending") : "none";
    const SortIcon = !active ? ArrowUpDown : sort.direction === "asc" ? ArrowUp : ArrowDown;
    return (
      <th aria-sort={ariaSort}>
        <button
          type="button"
          className={`sort-header${active ? " active" : ""}`}
          aria-label={tr("按{0}排序", label)}
          onClick={() => onSortChange(toggleFileSort(sort, key))}
        >
          <span>{label}</span>
          <SortIcon size={13} aria-hidden="true" />
        </button>
      </th>
    );
  }

  return (
    <>
      <div className="table-wrap">
        <table className="file-table">
          <thead>
            <tr>
              {renderHeader("name", tr("名称"))}
              {renderHeader("size", tr("大小"))}
              {renderHeader("modTime", tr("修改时间"))}
              <th>{tr("操作")}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((entry) => {
              const bucket = availableBucket(entry);
              const offline = Boolean(bucket?.markerStatus && bucket.markerStatus !== "ready");
              const Icon = entry.isDir ? Folder : entry.playableAudio ? Music2 : entry.previewType ? Eye : FileSearch;
              const name = (
                <>
                  <span className={Icon === FileSearch ? "file-icon neutral" : "file-icon"}><Icon size={17} /></span>
                  {entry.name}
                </>
              );
              const location = (byId.get(entry.bucketId)?.name ?? "—") + " · " + entry.directory;
              return (
                <tr key={entry.id}>
                  <td>
                    {!bucket ? (
                      <span className="item-link">{name}</span>
                    ) : entry.isDir ? (
                      <Link className="item-link" href={directoryUrl(bucket.id, entry.path)} onNavigate={closeSearch}>
                        {name}<ChevronRight size={13} />
                      </Link>
                    ) : entry.playableAudio ? (
                      <button type="button" className="item-link file-preview-link" aria-label={tr("播放 {0}", entry.name)}
                        onClick={() => play(entry)}>
                        {name}
                      </button>
                    ) : (
                      <button type="button" className="item-link file-preview-link"
                        title={entry.previewType ? tr("预览") : tr("尝试以纯文本预览")}
                        aria-label={tr("预览 {0}", entry.name)}
                        onClick={() => setPreview({ file: entry, bucket })}>
                        {name}
                      </button>
                    )}
                    {closeSearch && (bucket ? (
                      <Link className="hit-location" title={tr("打开所在目录")}
                        href={directoryUrl(bucket.id, entry.directory)} onNavigate={closeSearch}>
                        <FolderOpen size={13} />{location}
                      </Link>
                    ) : <span className="hit-location">{location}</span>)}
                  </td>
                  <td className="numeric">{entry.isDir && !showDirSize ? "—" : formatBytes(entry.size)}</td>
                  <td className="numeric">{formatTime(entry.modTime, tr.locale)}</td>
                  <td>
                    {!bucket ? <small>{tr("来源离线")}</small> : (
                      <div className="row-actions">
                        {!entry.isDir && (
                          <a className="icon-btn" title={tr("下载")} aria-label={tr("下载 {0}", entry.name)}
                            download={entry.name} href={transferUrl(bucket.name, entry.path)}>
                            <Download size={17} />
                          </a>
                        )}
                        <button
                          type="button"
                          className="icon-btn"
                          title={offline ? tr("请先连接并核对存储桶目录") : tr("重命名")}
                          aria-label={tr("重命名 {0}", entry.name)}
                          disabled={offline}
                          onClick={() => setRenaming({ file: entry, bucket })}
                        >
                          <Pencil size={16} />
                        </button>
                        <button
                          type="button"
                          className="icon-btn"
                          title={offline ? tr("请先连接并核对存储桶目录") : tr("移动到")}
                          aria-label={tr("移动 {0}", entry.name)}
                          disabled={offline}
                          onClick={() => setMoving({ file: entry, bucket })}
                        >
                          <FolderInput size={16} />
                        </button>
                        <button
                          type="button"
                          className="icon-btn"
                          title={offline ? tr("请先连接并核对存储桶目录") : tr("删除")}
                          aria-label={tr("删除 {0}", entry.name)}
                          disabled={offline}
                          onClick={() => setDeleting({ file: entry, bucket })}
                        >
                          <Trash2 size={16} />
                        </button>
                      </div>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {preview && (
        <FilePreview
          file={preview.file}
          bucket={preview.bucket.name}
          close={() => setPreview(null)}
          onRename={
            preview.bucket.markerStatus && preview.bucket.markerStatus !== "ready"
              ? undefined
              : () => setRenaming(preview)
          }
          onMove={
            preview.bucket.markerStatus && preview.bucket.markerStatus !== "ready"
              ? undefined
              : () => setMoving(preview)
          }
          onDelete={
            preview.bucket.markerStatus && preview.bucket.markerStatus !== "ready"
              ? undefined
              : () => setDeleting(preview)
          }
        />
      )}
      {renaming && (
        <RenameFileDialog
          {...renaming}
          close={() => setRenaming(null)}
          onRenamed={({ name, path }) => {
            if (preview?.file.id !== renaming.file.id) return;
            const prevExt = preview.file.name.includes(".") ? preview.file.name.slice(preview.file.name.lastIndexOf(".")).toLowerCase() : "";
            const nextExt = name.includes(".") ? name.slice(name.lastIndexOf(".")).toLowerCase() : "";
            if (prevExt === nextExt) {
              setPreview({ ...preview, file: { ...preview.file, name, path } });
            } else {
              setPreview(null);
            }
          }}
        />
      )}
      {moving && (
        <MoveFileDialog
          {...moving}
          buckets={buckets}
          close={() => setMoving(null)}
          onMoved={() => {
            if (preview?.file.id === moving.file.id) setPreview(null);
          }}
        />
      )}
      {deleting && (
        <DeleteFileDialog
          {...deleting}
          close={() => setDeleting(null)}
          onDeleted={() => {
            if (preview?.file.id === deleting.file.id) setPreview(null);
          }}
        />
      )}
    </>
  );
}
