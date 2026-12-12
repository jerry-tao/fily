"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowUp, ChevronRight, FileLock2, Folder, FolderOpen, FolderPlus, HardDrive } from "lucide-react";
import { useId, useState } from "react";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import { jsonBody, request } from "@/lib/api-client";

type Entry = { name: string; path: string };
type DirectoryListing = { files: Entry[] | null; objects?: Entry[] | null };

function absolutePath(path: string) {
  return path.startsWith("/") || /^[a-z]:[\\/]/i.test(path) || /^\\\\[^\\]+\\[^\\]+/.test(path);
}

function parentDirectory(path: string) {
  if (path.startsWith("/")) {
    const clean = path.replace(/\/+$/, "");
    return clean.slice(0, Math.max(0, clean.lastIndexOf("/"))) || "/";
  }
  const clean = path.replaceAll("/", "\\").replace(/\\+$/, "");
  if (/^[a-z]:$/i.test(clean) || /^\\\\[^\\]+\\[^\\]+$/.test(clean)) return "/";
  const parent = clean.slice(0, clean.lastIndexOf("\\"));
  return /^[a-z]:$/i.test(parent) ? parent + "\\" : parent || "/";
}

export function DirectoryField({
  label,
  value,
  browse,
}: {
  label: string;
  value: string;
  browse: () => void;
}) {
  const id = useId();
  return (
    <div className="directory-field">
      <label htmlFor={id}>{label}</label>
      <button
        id={id}
        type="button"
        className="directory-trigger"
        aria-haspopup="dialog"
        aria-label={`${label}，${value || "选择文件夹"}`}
        title={value || undefined}
        onClick={browse}
      >
        <FolderOpen size={17} />
        <span className={value ? undefined : "placeholder"}>{value || "选择文件夹"}</span>
        <ChevronRight size={15} />
      </button>
    </div>
  );
}

export function DirectoryPicker({
  label,
  initialPath,
  allowNewPath,
  includeEncryptedFiles = false,
  select,
  close,
}: {
  label: string;
  initialPath: string;
  allowNewPath: boolean;
  includeEncryptedFiles?: boolean;
  select: (path: string) => void;
  close: () => void;
}) {
  const [path, setPath] = useState(() => {
    if (!absolutePath(initialPath)) return "/";
    return includeEncryptedFiles && /\.bin$/i.test(initialPath)
      ? parentDirectory(initialPath)
      : initialPath;
  });
  const [mode, setMode] = useState<"browse" | "manual" | "create">("browse");
  const [folderName, setFolderName] = useState("");
  const client = useQueryClient();
  const [draft, setDraft] = useState(initialPath);
  const selectDirectly = allowNewPath || (includeEncryptedFiles && /\.bin$/i.test(draft.trim()));
  const listing = useQuery({
    queryKey: ["server-directories", path, includeEncryptedFiles],
    queryFn: ({ signal }) => {
      const params = new URLSearchParams({ path });
      if (includeEncryptedFiles) params.set("include", "bin");
      return request<DirectoryListing>(`/api/system/dirs?${params}`, { signal });
    },
    enabled: mode === "browse",
    staleTime: 0,
    retry: false,
  });
  const create = useMutation({
    mutationFn: (name: string) =>
      request<{ path: string }>("/api/system/dirs", jsonBody("POST", { parent: path, name })),
    onSuccess: (folder) => {
      void client.invalidateQueries({ queryKey: ["server-directories", path] });
      select(folder.path);
    },
  });
  const entries = listing.data?.files ?? [];
  const objects = listing.data?.objects ?? [];
  // The Unix listing includes the root itself. On Windows "/" lists drives.
  const driveList = path === "/" && !entries.some((entry) => entry.path === "/");
  const folders = entries.filter((entry) => entry.path !== path);
  const ready = listing.isSuccess && !listing.isFetching && !driveList;

  return (
    <Dialog
      title={mode === "create" ? "新建文件夹" : `选择${label}`}
      close={close}
      busy={create.isPending}
      className="directory-dialog"
    >
      {mode === "create" ? (
        <form
          className="form"
          onSubmit={(event) => {
            event.preventDefault();
            if (!create.isPending && folderName.trim()) create.mutate(folderName.trim());
          }}
        >
          <p className="directory-parent">
            创建位置 <code>{path}</code>
          </p>
          <label>
            文件夹名称
            <input
              required
              autoFocus
              value={folderName}
              disabled={create.isPending}
              onChange={(event) => {
                setFolderName(event.target.value);
                if (create.isError) create.reset();
              }}
            />
            <small>确认后会立即在服务器上创建此文件夹。</small>
          </label>
          {create.isError && (
            <p role="alert" className="error-text">
              {create.error.message}
            </p>
          )}
          <div className="actions">
            <button
              type="button"
              className="btn"
              disabled={create.isPending}
              onClick={() => setMode("browse")}
            >
              返回浏览
            </button>
            <button className="btn primary" disabled={create.isPending || !folderName.trim()}>
              {create.isPending ? "创建中…" : "创建并选中"}
            </button>
          </div>
        </form>
      ) : mode === "manual" ? (
        <form
          className="form"
          onSubmit={(event) => {
            event.preventDefault();
            const value = draft.trim();
            if (!absolutePath(value)) return;
            if (selectDirectly) select(value);
            else {
              setPath(value);
              setMode("browse");
            }
          }}
        >
          <label>
            服务器绝对路径
            <input autoFocus required value={draft} onChange={(e) => setDraft(e.target.value)} />
          </label>
          <div className="actions">
            <button type="button" className="btn" onClick={() => setMode("browse")}>
              返回浏览
            </button>
            <button className="btn primary" disabled={!absolutePath(draft.trim())}>
              {selectDirectly ? "使用此路径" : "浏览此目录"}
            </button>
          </div>
        </form>
      ) : (
        <>
          <div className="directory-toolbar">
            <button
              type="button"
              className="icon-btn"
              aria-label="返回服务器根目录"
              title="服务器根目录"
              disabled={path === "/"}
              onClick={() => setPath("/")}
            >
              <HardDrive size={17} />
            </button>
            <button
              type="button"
              className="icon-btn"
              aria-label="上一级目录"
              title="上一级目录"
              disabled={path === "/"}
              onClick={() => setPath(parentDirectory(path))}
            >
              <ArrowUp size={17} />
            </button>
            <span aria-live="polite" className="directory-current">
              {driveList && listing.isSuccess ? "服务器磁盘" : path}
            </span>
            {!includeEncryptedFiles && (
              <button
                type="button"
                className="btn directory-create"
                disabled={!ready}
                onClick={() => {
                  setFolderName("");
                  create.reset();
                  setMode("create");
                }}
              >
                <FolderPlus size={15} />
                新建文件夹
              </button>
            )}
          </div>
          <div key={path} className="directory-list">
            {listing.isPending ? (
              <Loading />
            ) : listing.isError ? (
              <QueryError error={listing.error} retry={listing.refetch} />
            ) : folders.length || objects.length ? (
              <ul aria-label={includeEncryptedFiles ? "子文件夹和加密文件" : "子文件夹"}>
                {folders.map((entry) => (
                  <li key={entry.path}>
                    <button type="button" onClick={() => setPath(entry.path)}>
                      <Folder size={17} />
                      <span>{entry.name}</span>
                      <ChevronRight size={15} />
                    </button>
                  </li>
                ))}
                {objects.map((entry) => (
                  <li key={entry.path}>
                    <button type="button" onClick={() => select(entry.path)}>
                      <FileLock2 size={17} />
                      <span>{entry.name}</span>
                    </button>
                  </li>
                ))}
              </ul>
            ) : (
              <p>
                {driveList
                  ? "未找到可浏览的磁盘。"
                  : includeEncryptedFiles
                    ? "此处没有子文件夹或 .bin 文件。"
                    : "此文件夹没有子文件夹。"}
              </p>
            )}
          </div>
          <div className="actions directory-actions">
            <button
              className="directory-manual"
              type="button"
              onClick={() => {
                setDraft(path === "/" ? "" : path);
                setMode("manual");
              }}
            >
              输入路径
            </button>
            <button className="btn" type="button" onClick={close}>
              取消
            </button>
            <button
              className="btn primary"
              type="button"
              disabled={!ready}
              onClick={() => select(path)}
            >
              选择此文件夹
            </button>
          </div>
        </>
      )}
    </Dialog>
  );
}
