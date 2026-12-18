"use client";

import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { ArrowUp, ChevronRight, Database, Folder, FolderOpen, FolderPlus } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import { bucketsQuery, type Bucket } from "@/features/buckets/api";
import { useTranslation } from "@/i18n/provider";
import { RequestError } from "@/lib/api-client";
import {
  createBucketFolder,
  directoryQuery,
  fileTransfersQuery,
  moveFile,
  parentBucketPath,
  renameFile,
  validateEntryName,
  type FileEntry,
  type FileTransferTask,
} from "./api";

export function invalidateFileQueries(client: QueryClient) {
  return Promise.all([
    client.invalidateQueries({ queryKey: ["directory"] }),
    client.invalidateQueries({ queryKey: ["file-search"] }),
    client.invalidateQueries({ queryKey: bucketsQuery.queryKey }),
    client.invalidateQueries({ queryKey: ["photo-library"] }),
    client.invalidateQueries({ queryKey: ["people"] }),
    client.invalidateQueries({ queryKey: ["media"] }),
    client.invalidateQueries({ queryKey: ["music-library"] }),
  ]);
}

export function CreateFolderDialog({
  bucket,
  path,
  entries,
  close,
}: {
  bucket: Bucket;
  path: string;
  entries: FileEntry[];
  close: () => void;
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const input = useRef<HTMLInputElement>(null);
  const [name, setName] = useState("");
  const [localError, setLocalError] = useState<string | null>(null);

  useEffect(() => {
    input.current?.focus();
  }, []);

  const trimmed = name.trim();
  const validationError = trimmed ? validateEntryName(trimmed) : null;

  const create = useMutation({
    mutationFn: (folderName: string) => createBucketFolder(bucket.name, path, folderName),
    onSuccess: async () => {
      await invalidateFileQueries(client);
      close();
    },
    onError: (error) => {
      if (error instanceof RequestError && (error.status === 404 || error.status === 409)) {
        void invalidateFileQueries(client);
      }
    },
  });

  const canSubmit = !create.isPending && Boolean(trimmed) && !validationError;

  return (
    <Dialog title={tr("新建文件夹")} close={close} busy={create.isPending}>
      <form
        className="form"
        onSubmit={(event) => {
          event.preventDefault();
          if (!canSubmit) return;
          if (entries.some((entry) => entry.name === trimmed)) {
            setLocalError("当前目录已存在同名文件或文件夹");
            return;
          }
          setLocalError(null);
          create.mutate(trimmed);
        }}
      >
        <p className="directory-parent">
          {tr("创建位置 ")}<code>{bucket.name}{path}</code>
        </p>
        <label>
          {tr("文件夹名称")}
          <input
            ref={input}
            required
            value={name}
            disabled={create.isPending}
            onChange={(event) => {
              setName(event.target.value);
              setLocalError(null);
              if (create.isError) create.reset();
            }}
          />
          {validationError && (
            <small role="alert" className="error-text">
              {tr.message(validationError)}
            </small>
          )}
        </label>
        {Boolean(bucket.backups?.length) && (
          <p>{tr("下次同步时，此更改也会同步到已配置的备份目标。")}</p>
        )}
        {(localError || create.error) && (
          <p role="alert" className="error-text">
            {tr.message(localError || create.error?.message || "")}
          </p>
        )}
        <div className="actions">
          <button type="button" className="btn" onClick={close} disabled={create.isPending}>
            {tr("取消")}
          </button>
          <button className="btn primary" disabled={!canSubmit}>
            {create.isPending ? tr("创建中…") : tr("创建文件夹")}
          </button>
        </div>
      </form>
    </Dialog>
  );
}

export function RenameFileDialog({
  file,
  bucket,
  close,
  onRenamed,
}: {
  file: FileEntry;
  bucket: Bucket;
  close: () => void;
  onRenamed: (next: { name: string; path: string }) => void;
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const input = useRef<HTMLInputElement>(null);
  const [name, setName] = useState(file.name);

  useEffect(() => {
    const el = input.current;
    if (!el) return;
    el.focus();
    if (!file.isDir) {
      const dot = file.name.lastIndexOf(".");
      if (dot > 0) {
        el.setSelectionRange(0, dot);
        return;
      }
    }
    el.select();
  }, [file.isDir, file.name]);

  const trimmed = name.trim();
  const unchanged = trimmed === file.name;
  const validationError = trimmed ? validateEntryName(trimmed) : null;

  const rename = useMutation({
    mutationFn: (nextName: string) => renameFile(bucket.name, file.path, nextName),
    onSuccess: async (nextPath, nextName) => {
      await invalidateFileQueries(client);
      onRenamed({ name: nextName, path: nextPath });
      close();
    },
    onError: (error) => {
      if (error instanceof RequestError && (error.status === 404 || error.status === 409)) {
        void invalidateFileQueries(client);
      }
    },
  });

  const canSubmit = !rename.isPending && Boolean(trimmed) && !unchanged && !validationError;

  return (
    <Dialog
      title={file.isDir ? tr("重命名文件夹") : tr("重命名文件")}
      close={close}
      busy={rename.isPending}
    >
      <form
        className="form"
        onSubmit={(event) => {
          event.preventDefault();
          if (canSubmit) rename.mutate(trimmed);
        }}
      >
        <p className="path-cell">{bucket.name}{file.path}</p>
        <label>
          {file.isDir ? tr("新文件夹名") : tr("新文件名")}
          <input
            ref={input}
            required
            value={name}
            disabled={rename.isPending}
            onChange={(event) => {
              setName(event.target.value);
              if (rename.isError) rename.reset();
            }}
          />
          {validationError && (
            <small role="alert" className="error-text">
              {tr.message(validationError)}
            </small>
          )}
        </label>
        {Boolean(bucket.backups?.length) && (
          <p>{tr("下次同步时，此更改也会同步到已配置的备份目标。")}</p>
        )}
        {rename.error && (
          <p role="alert" className="error-text">
            {tr.message(rename.error.message)}
          </p>
        )}
        <div className="actions">
          <button type="button" className="btn" onClick={close} disabled={rename.isPending}>
            {tr("取消")}
          </button>
          <button className="btn primary" disabled={!canSubmit}>
            {rename.isPending ? tr("正在重命名…") : tr("确认重命名")}
          </button>
        </div>
      </form>
    </Dialog>
  );
}

export function MoveFileDialog({
  file,
  bucket,
  buckets,
  close,
  onMoved,
}: {
  file: FileEntry;
  bucket: Bucket;
  buckets: Bucket[];
  close: () => void;
  onMoved: () => void;
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const allBucketsQuery = useQuery(bucketsQuery);
  const availableBuckets = allBucketsQuery.data ?? buckets;

  const [targetBucketId, setTargetBucketId] = useState(bucket.id);
  const [targetPath, setTargetPath] = useState(file.directory || "/");
  const [mode, setMode] = useState<"browse" | "create">("browse");
  const [folderName, setFolderName] = useState("");
  const [createLocalError, setCreateLocalError] = useState<string | null>(null);

  const targetBucket = availableBuckets.find((b) => b.id === targetBucketId) ?? bucket;
  const targetOffline = Boolean(targetBucket.markerStatus && targetBucket.markerStatus !== "ready");
  const sourceDirectory = file.directory || "/";
  const sameLocation = targetBucket.id === bucket.id && targetPath === sourceDirectory;

  const listing = useQuery({
    ...directoryQuery(targetBucket.id, targetPath),
    enabled: mode === "browse" && !targetOffline,
    refetchInterval: false,
  });

  const allEntries = listing.data?.files ?? [];
  const folders = allEntries.filter((entry) => entry.isDir);
  const ready = listing.isSuccess && !listing.isFetching && !targetOffline && Boolean(listing.data?.isDir);

  const createFolder = useMutation({
    mutationFn: (name: string) => createBucketFolder(targetBucket.name, targetPath, name),
    onSuccess: async (createdPath) => {
      await client.invalidateQueries({ queryKey: ["directory", targetBucket.id] });
      setTargetPath(createdPath);
      setFolderName("");
      setCreateLocalError(null);
      setMode("browse");
    },
  });

  const move = useMutation({
    mutationFn: () => moveFile(bucket.name, file.path, targetBucket.name, targetPath),
    onSuccess: async (result) => {
      if (result.async) {
        client.setQueryData<{ tasks: FileTransferTask[] }>(fileTransfersQuery.queryKey, (prev) => ({
          tasks: [result.task, ...(prev?.tasks ?? []).filter((t) => t.id !== result.task.id)],
        }));
        void client.invalidateQueries({ queryKey: fileTransfersQuery.queryKey });
        close();
        return;
      }
      await invalidateFileQueries(client);
      onMoved();
      close();
    },
    onError: (error) => {
      if (error instanceof RequestError && (error.status === 404 || error.status === 409)) {
        void invalidateFileQueries(client);
      }
    },
  });

  const busy = move.isPending || createFolder.isPending;
  const trimmedFolder = folderName.trim();
  const folderValidationError = trimmedFolder ? validateEntryName(trimmedFolder) : null;
  const canCreateFolder = !createFolder.isPending && Boolean(trimmedFolder) && !folderValidationError;
  const canMove = !busy && ready && !sameLocation;

  return (
    <Dialog
      title={mode === "create" ? tr("新建文件夹") : tr("移动到")}
      close={close}
      busy={busy}
      className="directory-dialog"
    >
      {mode === "create" ? (
        <form
          className="form"
          onSubmit={(event) => {
            event.preventDefault();
            if (!canCreateFolder) return;
            if (allEntries.some((entry) => entry.name === trimmedFolder)) {
              setCreateLocalError("当前目录已存在同名文件或文件夹");
              return;
            }
            setCreateLocalError(null);
            createFolder.mutate(trimmedFolder);
          }}
        >
          <p className="directory-parent">
            {tr("创建位置 ")}<code>{targetBucket.name}{targetPath}</code>
          </p>
          <label>
            {tr("文件夹名称")}
            <input
              required
              autoFocus
              value={folderName}
              disabled={createFolder.isPending}
              onChange={(event) => {
                setFolderName(event.target.value);
                setCreateLocalError(null);
                if (createFolder.isError) createFolder.reset();
              }}
            />
            {folderValidationError && (
              <small role="alert" className="error-text">
                {tr.message(folderValidationError)}
              </small>
            )}
          </label>
          {(createLocalError || createFolder.error) && (
            <p role="alert" className="error-text">
              {tr.message(createLocalError || createFolder.error?.message || "")}
            </p>
          )}
          <div className="actions">
            <button
              type="button"
              className="btn"
              disabled={createFolder.isPending}
              onClick={() => {
                setCreateLocalError(null);
                setMode("browse");
              }}
            >
              {tr("返回浏览")}
            </button>
            <button className="btn primary" disabled={!canCreateFolder}>
              {createFolder.isPending ? tr("创建中…") : tr("创建并进入")}
            </button>
          </div>
        </form>
      ) : (
        <>
          <div className="move-summary">
            <p>
              {file.isDir
                ? tr("选择文件夹「{0}」的新位置：", file.name)
                : tr("选择「{0}」的新位置：", file.name)}
            </p>
            <p className="path-cell">{bucket.name}{file.path}</p>
          </div>
          {availableBuckets.length > 1 && (
            <div className="move-bucket-bar">
              <label className="bucket-picker">
                <Database size={16} />
                <select
                  aria-label={tr("目标存储桶")}
                  value={targetBucket.id}
                  disabled={move.isPending}
                  onChange={(event) => {
                    setTargetBucketId(Number(event.target.value));
                    setTargetPath("/");
                    if (move.isError) move.reset();
                  }}
                >
                  {availableBuckets.map((b) => {
                    const bOffline = Boolean(b.markerStatus && b.markerStatus !== "ready");
                    return (
                      <option key={b.id} value={b.id} disabled={bOffline}>
                        {bOffline ? tr("{0}（离线）", b.name) : b.name}
                      </option>
                    );
                  })}
                </select>
              </label>
            </div>
          )}
          <div className="directory-toolbar">
            <button
              type="button"
              className="icon-btn"
              aria-label={tr("返回根目录")}
              title={tr("根目录")}
              disabled={targetPath === "/" || move.isPending}
              onClick={() => {
                setTargetPath("/");
                if (move.isError) move.reset();
              }}
            >
              <FolderOpen size={17} />
            </button>
            <button
              type="button"
              className="icon-btn"
              aria-label={tr("上一级目录")}
              title={tr("上一级目录")}
              disabled={targetPath === "/" || move.isPending}
              onClick={() => {
                setTargetPath(parentBucketPath(targetPath));
                if (move.isError) move.reset();
              }}
            >
              <ArrowUp size={17} />
            </button>
            <span aria-live="polite" className="directory-current">
              {targetPath === "/" ? `${targetBucket.name} /` : `${targetBucket.name}${targetPath}`}
            </span>
            <button
              type="button"
              className="btn directory-create"
              disabled={!ready || move.isPending}
              onClick={() => {
                setFolderName("");
                setCreateLocalError(null);
                createFolder.reset();
                setMode("create");
              }}
            >
              <FolderPlus size={15} />
              {tr("新建文件夹")}
            </button>
          </div>
          <div key={`${targetBucket.id}:${targetPath}`} className="directory-list">
            {targetOffline ? (
              <p>{tr("目标存储桶当前离线，请先连接后再操作。")}</p>
            ) : listing.isPending ? (
              <Loading />
            ) : listing.isError ? (
              <QueryError error={listing.error} retry={listing.refetch} />
            ) : folders.length ? (
              <ul aria-label={tr("子文件夹")}>
                {folders.map((entry) => {
                  const isSelf = file.isDir && targetBucket.id === bucket.id && entry.path === file.path;
                  return (
                    <li key={entry.id}>
                      <button
                        type="button"
                        disabled={isSelf || move.isPending}
                        onClick={() => {
                          setTargetPath(entry.path);
                          if (move.isError) move.reset();
                        }}
                      >
                        <Folder size={17} />
                        <span>{entry.name}</span>
                        {isSelf ? (
                          <small className="move-self-tag">{tr("当前移动项")}</small>
                        ) : (
                          <ChevronRight size={15} />
                        )}
                      </button>
                    </li>
                  );
                })}
              </ul>
            ) : (
              <p>{tr("此文件夹没有子文件夹。")}</p>
            )}
          </div>
          {Boolean(bucket.backups?.length || targetBucket.backups?.length) && (
            <p className="move-note">{tr("下次同步时，此更改也会同步到已配置的备份目标。")}</p>
          )}
          {sameLocation && !move.error && (
            <p className="move-note">{tr("已在当前目录中，请选择其他文件夹或存储桶。")}</p>
          )}
          {move.error && (
            <p role="alert" className="error-text move-note">
              {tr.message(move.error.message)}
            </p>
          )}
          <div className="actions directory-actions">
            <button type="button" className="btn" onClick={close} disabled={move.isPending}>
              {tr("取消")}
            </button>
            <button
              type="button"
              className="btn primary"
              disabled={!canMove}
              onClick={() => move.mutate()}
            >
              {move.isPending ? tr("正在移动…") : tr("移动到此处")}
            </button>
          </div>
        </>
      )}
    </Dialog>
  );
}
