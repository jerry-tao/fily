import { queryOptions } from "@tanstack/react-query";
import { fetchResponse, request } from "@/lib/api-client";
import { joinDirectoryPath, parentBucketPath, validateEntryName, virtualPath } from "./file-paths";

export { joinDirectoryPath, parentBucketPath, validateEntryName, virtualPath };

export type FileEntry = {
  id: number;
  bucketId: number;
  directory: string;
  name: string;
  path: string;
  isDir: boolean;
  modTime: string;
  size: number;
  previewType?: string;
  playableAudio?: boolean;
  files: FileEntry[] | null;
};

export function directoryQuery(bucketId: number, path: string) {
  return queryOptions({
    queryKey: ["directory", bucketId, path],
    queryFn: ({ signal }) =>
      request<FileEntry>(`/api/buckets/${bucketId}/file?${new URLSearchParams({ file: path })}`, {
        signal,
      }),
    retry: 2,
    refetchInterval: 10_000,
  });
}

const directTransfer =
  process.env.NEXT_PUBLIC_FILY_STATIC === "1" || process.env.NEXT_PUBLIC_FILY_DESKTOP === "1";

export function transferUrl(bucket: string, path: string) {
  const parts = [bucket, ...path.split("/").filter(Boolean)].map(encodeURIComponent).join("/");
  return (directTransfer ? "/file/" : "/transfers/") + parts;
}

export async function deleteFile(bucket: string, path: string) {
  if (!path.split("/").filter(Boolean).length) {
    throw new Error("文件路径无效");
  }
  await fetchResponse(transferUrl(bucket, path), { method: "DELETE" });
}

export async function renameFile(bucket: string, sourcePath: string, newName: string) {
  const segments = sourcePath.split("/").filter(Boolean);
  if (!segments.length) {
    throw new Error("文件路径无效");
  }
  const trimmed = newName.trim();
  const invalid = validateEntryName(trimmed);
  if (invalid) {
    throw new Error(invalid);
  }
  const directory = parentBucketPath(sourcePath);
  const nextPath = joinDirectoryPath(directory, trimmed);
  const target = virtualPath(bucket, nextPath);
  const url = directTransfer
    ? "/file/?" + new URLSearchParams({ rename: "1", source: virtualPath(bucket, sourcePath), file: target })
    : transferUrl(bucket, sourcePath) + "?" + new URLSearchParams({ rename: "1", file: target });
  await fetchResponse(url, { method: "POST" });
  return nextPath;
}

export type FileTransferStatus = "copying" | "committing" | "completed" | "cancelled" | "failed";

export type FileTransferTask = {
  id: string;
  kind: "move";
  name: string;
  isDir: boolean;
  source: string;
  targetDir: string;
  target: string;
  status: FileTransferStatus;
  bytesCopied: number;
  bytesTotal: number;
  filesCopied: number;
  filesTotal: number;
  error?: string;
  createdAt: string;
  updatedAt: string;
  finishedAt?: string;
};

export type MoveResult =
  | { async: false; path: string }
  | { async: true; path: string; task: FileTransferTask };

export function isActiveTransfer(task: FileTransferTask) {
  return task.status === "copying" || task.status === "committing";
}

export const fileTransfersQuery = queryOptions({
  queryKey: ["file-transfers"] as const,
  queryFn: ({ signal }) => request<{ tasks: FileTransferTask[] }>("/api/system/file-transfers", { signal }),
  retry: false,
});

export async function cancelFileTransfer(id: string) {
  return request<FileTransferTask>(`/api/system/file-transfers/${encodeURIComponent(id)}/cancel`, {
    method: "POST",
  });
}

export async function dismissFileTransfer(id: string) {
  await fetchResponse(`/api/system/file-transfers/${encodeURIComponent(id)}`, {
    method: "DELETE",
  });
}

export async function moveFile(
  sourceBucket: string,
  sourcePath: string,
  targetBucket: string,
  targetDirectory: string,
): Promise<MoveResult> {
  const segments = sourcePath.split("/").filter(Boolean);
  if (!segments.length) {
    throw new Error("文件路径无效");
  }
  const target = virtualPath(targetBucket, targetDirectory);
  const url = directTransfer
    ? "/file/?" + new URLSearchParams({ move: "1", async: "1", source: virtualPath(sourceBucket, sourcePath), file: target })
    : transferUrl(sourceBucket, sourcePath) + "?" + new URLSearchParams({ move: "1", async: "1", file: target });
  const response = await fetchResponse(url, { method: "POST" });
  const nextPath = joinDirectoryPath(targetDirectory, segments[segments.length - 1]);
  if (response.status === 202) {
    const data = (await response.json()) as { task: FileTransferTask };
    return { async: true, path: nextPath, task: data.task };
  }
  return { async: false, path: nextPath };
}

export async function createBucketFolder(bucket: string, parentDirectory: string, name: string) {
  const trimmed = name.trim();
  const invalid = validateEntryName(trimmed);
  if (invalid) {
    throw new Error(invalid);
  }
  const nextPath = joinDirectoryPath(parentDirectory, trimmed);
  const url = directTransfer
    ? "/file/?" + new URLSearchParams({ dir: "1", file: virtualPath(bucket, nextPath) })
    : transferUrl(bucket, nextPath) + "?dir=1";
  await fetchResponse(url, { method: "POST" });
  return nextPath;
}

export function uploadFile(
  bucket: string,
  directory: string,
  file: File,
  overwrite: boolean,
  onProgress: (percent: number | undefined) => void,
) {
  const body = new FormData();
  body.append("file", file);
  const url = new URL(transferUrl(bucket, directory + "/" + file.name), window.location.origin);
  if (overwrite) url.searchParams.set("overwrite", "1");
  if (directTransfer) {
    url.searchParams.set("file", decodeURIComponent(url.pathname.slice("/file".length)));
  }
  return new Promise<void>((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.upload.onprogress = ({ lengthComputable, loaded, total }) => {
      onProgress(lengthComputable && total > 0 ? Math.floor((loaded / total) * 100) : undefined);
    };
    xhr.upload.onload = () => onProgress(100);
    xhr.open("POST", url.pathname + url.search);
    xhr.responseType = "json";
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve();
        return;
      }
      if (xhr.status === 409) {
        reject(new Error("目标文件已存在，请刷新目录后确认是否覆盖。"));
        return;
      }
      if (xhr.status === 401) window.location.reload();
      reject(new Error(xhr.response?.error || `请求失败（HTTP ${xhr.status}）`));
    };
    xhr.onerror = () => reject(new Error("上传时网络连接失败"));
    xhr.onabort = () => reject(new Error("上传已中断"));
    xhr.send(body);
  });
}
