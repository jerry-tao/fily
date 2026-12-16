import { queryOptions } from "@tanstack/react-query";
import { fetchResponse, request } from "@/lib/api-client";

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

export function transferUrl(bucket: string, path: string) {
  const parts = [bucket, ...path.split("/").filter(Boolean)].map(encodeURIComponent).join("/");
  return (process.env.NEXT_PUBLIC_FILY_DESKTOP === "1" ? "/file/" : "/transfers/") + parts;
}

export async function deleteFile(bucket: string, path: string) {
  if (!path.split("/").filter(Boolean).length) {
    throw new Error("文件路径无效");
  }
  await fetchResponse(transferUrl(bucket, path), { method: "DELETE" });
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
  if (process.env.NEXT_PUBLIC_FILY_DESKTOP === "1") {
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
