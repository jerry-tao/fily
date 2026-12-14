import { ChevronRight, Download, Eye, FileSearch, Folder, FolderOpen, Music2 } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import type { Bucket } from "@/features/buckets/api";
import { fileTrack } from "@/features/music/api";
import { usePlayer } from "@/features/music/player";
import { useTranslation } from "@/i18n/provider";
import { formatBytes, formatTime } from "@/lib/format";
import { transferUrl, type FileEntry } from "./api";
import { FilePreview } from "./file-preview";

export function directoryUrl(id: number, path: string) {
  return "/files?" + new URLSearchParams({ bucket: String(id), path });
}

export function FileTable({ entries, buckets, closeSearch }: {
  entries: FileEntry[];
  buckets: Bucket[];
  closeSearch?: () => void;
}) {
  const tr = useTranslation();
  const music = usePlayer();
  const [preview, setPreview] = useState<{ file: FileEntry; bucket: string } | null>(null);
  const byId = new Map(buckets.map((bucket) => [bucket.id, bucket]));
  function availableBucket(file: FileEntry) {
    const bucket = byId.get(file.bucketId);
    if (closeSearch && bucket?.markerStatus !== "ready") return undefined;
    return bucket;
  }
  function play(entry: FileEntry) {
    const tracks = entries.flatMap((file) => {
      const bucket = availableBucket(file);
      return bucket && file.playableAudio ? [fileTrack(file, bucket.name)] : [];
    });
    music.start(tracks, tracks.findIndex((track) => track.fileId === entry.id));
    closeSearch?.();
  }

  return (
    <>
      <div className="table-wrap">
        <table className="file-table">
          <thead>
            <tr>
              <th>{tr("名称")}</th>
              <th>{tr("大小")}</th>
              <th>{tr("修改时间")}</th>
              <th>{tr("操作")}</th>
            </tr>
          </thead>
          <tbody>
            {entries.map((entry) => {
              const bucket = availableBucket(entry);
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
                      <button className="item-link file-preview-link" aria-label={tr("播放 {0}", entry.name)}
                        onClick={() => play(entry)}>
                        {name}
                      </button>
                    ) : (
                      <button className="item-link file-preview-link"
                        title={entry.previewType ? tr("预览") : tr("尝试以纯文本预览")}
                        aria-label={tr("预览 {0}", entry.name)}
                        onClick={() => setPreview({ file: entry, bucket: bucket.name })}>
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
                  <td className="numeric">{entry.isDir ? "—" : formatBytes(entry.size)}</td>
                  <td className="numeric">{formatTime(entry.modTime, tr.locale)}</td>
                  <td>
                    {!bucket ? <small>{tr("来源离线")}</small> : entry.isDir ? "—" : (
                      <a className="icon-btn" title={tr("下载")} aria-label={tr("下载 {0}", entry.name)}
                        download={entry.name} href={transferUrl(bucket.name, entry.path)}>
                        <Download size={17} />
                      </a>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {preview && <FilePreview {...preview} close={() => setPreview(null)} />}
    </>
  );
}
