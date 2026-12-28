"use client";

import { useTranslation } from "@/i18n/provider";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArrowDown,
  ArrowUp,
  ChevronRight,
  FolderOpen,
  FolderPlus,
  LoaderCircle,
  RotateCw,
  Upload,
} from "lucide-react";
import Link from "next/link";
import { useEffect, Fragment, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { BucketWorkspace } from "@/features/buckets/bucket-workspace";
import { bucketsQuery, type Bucket } from "@/features/buckets/api";
import { formatBytes } from "@/lib/format";
import { directoryQuery, uploadFile } from "./api";
import { CreateFolderDialog } from "./file-dialogs";
import { planUpload } from "./upload-plan";
import { FileSearchButton } from "./file-search";
import {
  defaultDirectionForSortKey,
  defaultFileSort,
  toggleFileSort,
  type FileSort,
  type FileSortKey,
} from "./file-sort";
import { directoryUrl, FileTable } from "./file-table";
import { pathSegments, useBrowserPathname, useUrlParams } from "@/lib/navigation";

type UploadProgress = {
  file: File;
  position: number;
  total: number;
  percent: number | undefined;
};

function Directory({
  bucket,
  path,
  sort,
  onSortChange,
}: {
  bucket: Bucket;
  path: string;
  sort: FileSort;
  onSortChange: (next: FileSort) => void;
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const query = useQuery(directoryQuery(bucket.id, path));
  const input = useRef<HTMLInputElement>(null);
  const [dragging, setDragging] = useState(false);
  const [progress, setProgress] = useState<UploadProgress | null>(null);
  const [creatingFolder, setCreatingFolder] = useState(false);
  const offline = Boolean(bucket.markerStatus && bucket.markerStatus !== "ready");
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
        client.invalidateQueries({ queryKey: ["file-search"] }),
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
        <div className="toolbar">
          <button
            type="button"
            className="btn"
            aria-haspopup="dialog"
            title={offline ? tr("请先连接并核对存储桶目录") : tr("新建文件夹")}
            disabled={!query.data?.isDir || offline}
            onClick={() => setCreatingFolder(true)}
          >
            <FolderPlus size={15} />
            {tr("新建文件夹")}
          </button>
          <FileSearchButton directory={{ bucket, path }} />
          <button
            className="btn square"
            aria-label={tr("刷新目录")}
            disabled={query.isFetching}
            onClick={() => query.refetch()}
          >
            <RotateCw size={15} />
          </button>
        </div>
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
          <div className="file-list-bar">
            <div className="file-count">
              {tr("目录内容 ")}<span>{entries.length}</span>
            </div>
            {entries.length > 0 && (
              <div className="file-sort-mobile">
                <select
                  aria-label={tr("排序方式")}
                  value={sort.key}
                  onChange={(e) => {
                    const key = e.target.value as FileSortKey;
                    onSortChange({ key, direction: defaultDirectionForSortKey(key) });
                  }}
                >
                  <option value="name">{tr("名称")}</option>
                  <option value="size">{tr("大小")}</option>
                  <option value="modTime">{tr("修改时间")}</option>
                </select>
                <button
                  type="button"
                  className="btn square"
                  aria-label={
                    sort.direction === "asc"
                      ? tr("当前为升序，点击切换为降序")
                      : tr("当前为降序，点击切换为升序")
                  }
                  title={sort.direction === "asc" ? tr("升序") : tr("降序")}
                  onClick={() => onSortChange(toggleFileSort(sort, sort.key))}
                >
                  {sort.direction === "asc" ? <ArrowUp size={15} /> : <ArrowDown size={15} />}
                </button>
              </div>
            )}
          </div>
          {entries.length === 0 ? (
            <div className="empty compact">
              <FolderOpen size={30} />
              <h3>{tr("此目录为空")}</h3>
            </div>
          ) : (
            <FileTable
              entries={entries}
              buckets={[bucket]}
              sort={sort}
              onSortChange={onSortChange}
              showDirSize
            />
          )}
        </>
      )}
      {creatingFolder && (
        <CreateFolderDialog
          bucket={bucket}
          path={path}
          entries={entries}
          close={() => setCreatingFolder(false)}
        />
      )}
    </section>
  );
}

export function FilesPage() {
  const tr = useTranslation();
  const router = useRouter();
  const pathname = useBrowserPathname();
  const { params, setParams } = useUrlParams();
  const relative = pathSegments("/files", pathname);
  const bucketId = relative.length && /^\d+$/.test(relative[0]) ? Number(relative[0]) : null;
  const path = relative.length > 1 ? "/" + relative.slice(1).join("/") : "/";
  const legacyBucket = params.get("bucket");
  const legacyPath = params.get("path") || "/";
  useEffect(() => {
    if (!relative.length && legacyBucket) {
      router.replace(directoryUrl(Number(legacyBucket), legacyPath));
    }
  }, [legacyBucket, legacyPath, relative.length, router]);
  const sortValue = params.get("sort");
  const [sortKey, sortDirection] = (sortValue || "").split(":");
  const sort: FileSort =
    ["name", "size", "modTime"].includes(sortKey) &&
    ["asc", "desc"].includes(sortDirection)
      ? { key: sortKey as FileSort["key"], direction: sortDirection as FileSort["direction"] }
      : defaultFileSort;
  return (
    <>
      <PageHeading title={tr("文件浏览")} description={tr("浏览存储桶目录，新建文件夹，预览、上传、下载、重命名、移动或删除文件。")} />
      <BucketWorkspace
        bucketId={bucketId}
        bucketHref={(id) => directoryUrl(id, "/")}
      >
        {(bucket) => (
          <Directory
            key={bucket.id + ":" + path}
            bucket={bucket}
            path={path}
            sort={sort}
            onSortChange={(next) =>
              setParams({ sort: `${next.key}:${next.direction}` })
            }
          />
        )}
      </BucketWorkspace>
    </>
  );
}
