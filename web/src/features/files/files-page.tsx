"use client";

import { useTranslation } from "@/i18n/provider";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ChevronRight,
  Download,
  Eye,
  File,
  Folder,
  FolderOpen,
  Music2,
  LoaderCircle,
  RotateCw,
  Upload,
} from "lucide-react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { Fragment, useRef, useState } from "react";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { BucketWorkspace } from "@/features/buckets/bucket-workspace";
import { bucketsQuery, type Bucket } from "@/features/buckets/api";
import { formatBytes, formatTime } from "@/lib/format";
import { directoryQuery, transferUrl, uploadFile, type FileEntry } from "./api";
import { usePlayer } from "@/features/music/player";
import { fileTrack } from "@/features/music/api";
import { planUpload } from "./upload-plan";
import { FilePreview } from "./file-preview";

function directoryUrl(id: number, path: string) {
  return "/files?" + new URLSearchParams({ bucket: String(id), path });
}

type UploadProgress = {
  file: File;
  position: number;
  total: number;
  percent: number | undefined;
};

function Directory({ bucket, path }: { bucket: Bucket; path: string }) {
  const tr = useTranslation();
  const client = useQueryClient();
  const query = useQuery(directoryQuery(bucket.id, path));
  const input = useRef<HTMLInputElement>(null);
  const [dragging, setDragging] = useState(false);
  const [progress, setProgress] = useState<UploadProgress | null>(null);
  const [preview, setPreview] = useState<FileEntry | null>(null);
  const music = usePlayer();
  const entries = query.data?.files ?? [];
  const upload = useMutation({
    mutationFn: async ({ files, overwrite }: { files: File[]; overwrite: Set<string> }) => {
      const failures: { name: string; reason: string }[] = [];
      for (const [i, file] of files.entries()) {
        const current = { file, position: i + 1, total: files.length };
        setProgress({ ...current, percent: 0 });
        try {
          await uploadFile(bucket.name, path, file, overwrite.has(file.name), (percent) => {
            setProgress({ ...current, percent });
          });
        } catch (error) {
          failures.push({ name: file.name, reason: error instanceof Error ? error.message : "上传失败" });
        }
      }
      setProgress(null);
      return { count: files.length - failures.length, failures };
    },
    onSettled: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: ["directory", bucket.id] }),
        client.invalidateQueries({ queryKey: bucketsQuery.queryKey }),
      ]);
    },
  });
  function start(files: File[]) {
    if (!files.length || upload.isPending || !query.data?.isDir) return;
    const plan = planUpload(files, entries);
    if ("duplicate" in plan) {
      window.alert(tr("所选文件中有重名文件「{0}」，请分别上传或先重命名。", plan.duplicate));
      return;
    }
    if (
      plan.overwrite.size > 0 &&
      !window.confirm(tr("所选文件与当前目录中的文件同名，继续上传会覆盖同名文件。是否继续？"))
    )
      return;
    upload.mutate({ files, overwrite: plan.overwrite });
  }

  const segments = path.split("/").filter(Boolean);
  return (
    <section className="panel">
      <div className="panel-bar">
        <nav className="crumbs" aria-label={tr("文件目录")}>
          <FolderOpen size={18} />
          <Link href={directoryUrl(bucket.id, "/")}>{tr("根目录")}</Link>
          {segments.map((name, index) => (
            <Fragment key={index}>
              <ChevronRight size={13} />
              <Link href={directoryUrl(bucket.id, "/" + segments.slice(0, index + 1).join("/"))}>
                {name}
              </Link>
            </Fragment>
          ))}
        </nav>
        <button
          className="btn square"
          aria-label={tr("刷新目录")}
          disabled={query.isFetching}
          onClick={() => query.refetch()}
        >
          <RotateCw size={15} />
        </button>
      </div>
      {query.isPending ? (
        <Loading />
      ) : query.isError ? (
        <QueryError error={query.error} retry={query.refetch} />
      ) : !query.data.isDir ? (
        <div className="error-box">
          {tr("请选择一个目录。")}<Link href={directoryUrl(bucket.id, "/")}>{tr("返回根目录")}</Link>
        </div>
      ) : (
        <>
          <div
            className={`dropzone${dragging ? " dragging" : ""}`}
            onDragOver={(e) => {
              e.preventDefault();
              setDragging(true);
            }}
            onDragLeave={() => setDragging(false)}
            onDrop={(e) => {
              e.preventDefault();
              setDragging(false);
              start(Array.from(e.dataTransfer.files));
            }}
          >
            <span className="upload-icon">
              <Upload size={23} />
            </span>
            <div>
              <strong>{tr("上传到当前目录")}</strong>
              <p>{tr("将文件拖到这里，或从设备中选择多个文件。")}</p>
            </div>
            <input
              aria-label={tr("待上传文件")}
              ref={input}
              type="file"
              hidden
              multiple
              onChange={(e) => {
                start(Array.from(e.target.files ?? []));
                e.target.value = "";
              }}
            />
            <button
              className="btn primary"
              disabled={upload.isPending}
              onClick={() => input.current?.click()}
            >
              {upload.isPending ? <LoaderCircle size={15} className="spin" /> : <Upload size={15} />}
              {tr("选择文件")}
            </button>
          </div>
          {upload.isPending && progress && (
            <div className="notice upload-progress">
              <span role="status">
                {progress.percent === 100 ? tr("等待服务器确认") : tr("正在上传")} {progress.position} / {progress.total}
                {" · "}{progress.file.name}（{formatBytes(progress.file.size)}）
              </span>
              {progress.percent !== undefined && <strong>{progress.percent}%</strong>}
              <progress
                aria-label={tr("{0} 上传进度", progress.file.name)}
                max={100}
                value={progress.percent}
              />
            </div>
          )}
          {upload.isSuccess && (
            <div className="notice" role="status">
              {tr("已上传 {0} 个文件。", upload.data.count)}
              {upload.data.failures.map(({ name, reason }, i) => (
                <p className="error-text" key={i}>
                  {name} · {tr.message(reason)}
                </p>
              ))}
            </div>
          )}
          <div className="file-count">
            {tr("目录内容 ")}<span>{entries.length}</span>
          </div>
          {entries.length === 0 ? (
            <div className="empty compact">
              <FolderOpen size={30} />
              <h3>{tr("此目录为空")}</h3>
            </div>
          ) : (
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
                  {entries.map((entry) => (
                    <tr key={entry.id}>
                      <td>
                        {entry.isDir ? (
                          <Link className="item-link" href={directoryUrl(bucket.id, entry.path)}>
                            <span className="file-icon">
                              <Folder size={17} />
                            </span>
                            {entry.name}
                            <ChevronRight size={13} />
                          </Link>
                        ) : entry.playableAudio ? (
                          <button
                            className="item-link file-preview-link"
                            aria-label={tr("播放 {0}", entry.name)}
                            onClick={() => {
                              const tracks = entries.filter((file) => file.playableAudio)
                                .map((file) => fileTrack(file, bucket.name));
                              music.start(tracks, tracks.findIndex((track) => track.fileId === entry.id));
                            }}
                          >
                            <span className="file-icon"><Music2 size={17} /></span>
                            {entry.name}
                          </button>
                        ) : entry.previewType ? (
                          <button
                            className="item-link file-preview-link"
                            title={tr("预览")}
                            aria-label={tr("预览 {0}", entry.name)}
                            onClick={() => setPreview(entry)}
                          >
                            <span className="file-icon"><Eye size={17} /></span>
                            {entry.name}
                          </button>
                        ) : (
                          <span className="item-link">
                            <span className="file-icon neutral">
                              <File size={17} />
                            </span>
                            {entry.name}
                          </span>
                        )}
                      </td>
                      <td className="numeric">{entry.isDir ? "—" : formatBytes(entry.size)}</td>
                      <td className="numeric">{formatTime(entry.modTime, tr.locale)}</td>
                      <td>
                        {entry.isDir ? (
                          "—"
                        ) : (
                          <a
                            className="icon-btn"
                            title={tr("下载")}
                            aria-label={tr("下载 {0}", entry.name)}
                            download={entry.name}
                            href={transferUrl(bucket.name, entry.path)}
                          >
                            <Download size={17} />
                          </a>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
      {preview && <FilePreview file={preview} bucket={bucket.name} close={() => setPreview(null)} />}
    </section>
  );
}

export function FilesPage() {
  const tr = useTranslation();
  const path = useSearchParams().get("path") || "/";
  return (
    <>
      <PageHeading title={tr("文件浏览")} description={tr("浏览存储桶目录，预览、上传或下载文件。")} />
      <BucketWorkspace>
        {(bucket) => <Directory key={bucket.id + ":" + path} bucket={bucket} path={path} />}
      </BucketWorkspace>
    </>
  );
}
