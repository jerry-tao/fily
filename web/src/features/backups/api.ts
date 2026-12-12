import { fetchResponse, jsonBody, request } from "@/lib/api-client";

export type Snapshot = { location: string; time: string };

export function createBackup(id: number, destination: string) {
  return request<Snapshot>(`/api/buckets/${id}/backup`, jsonBody("POST", { destination }));
}

export type DecryptResult = {
  token: string;
  name: string;
  files: number;
  size: number;
  expiresIn: number;
};

export function decryptBackup(source: string, key?: string) {
  return request<DecryptResult>("/api/system/decrypt", jsonBody("POST", { source, key }));
}

export type CatalogPage = {
  expiresIn: number;
  token: string;
  time: string;
  total: number;
  pageSize: number;
  entries: { path: string; isDir: boolean; size: number; modTime: string }[];
};

const indexUrl = "/api/system/decrypt/index";

export function readBackupIndex(
  input:
    | { source: string; key?: string }
    | { token: string; folder: string; query: string; offset: number },
) {
  return request<CatalogPage>(indexUrl, jsonBody("POST", input));
}

export function closeBackupIndex(token: string) {
  return fetchResponse(`${indexUrl}?token=${encodeURIComponent(token)}`, { method: "DELETE" });
}

export function decryptEntry(indexToken: string, path: string, key?: string) {
  return request<DecryptResult>("/api/system/decrypt", jsonBody("POST", { indexToken, path, key }));
}

export function decryptUpload(
  file: File,
  key: string | undefined,
  progress: (percent: number) => void,
) {
  const body = new FormData();
  if (key !== undefined) body.append("key", key);
  body.append("file", file);
  return new Promise<DecryptResult>((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", "/api/system/decrypt/upload");
    xhr.responseType = "json";
    xhr.upload.onprogress = ({ lengthComputable, loaded, total }) => {
      if (lengthComputable && total) progress(Math.floor((loaded / total) * 100));
    };
    xhr.upload.onload = () => progress(100);
    xhr.onload = () => {
      if (xhr.status === 201 && xhr.response?.token) {
        resolve(xhr.response);
        return;
      }
      if (xhr.status === 401) window.location.reload();
      reject(new Error(xhr.response?.error || `上传解密失败（HTTP ${xhr.status}）`));
    };
    xhr.onerror = () => reject(new Error("上传时网络连接失败"));
    xhr.onabort = () => reject(new Error("上传已中断"));
    xhr.send(body);
  });
}

export function generateRecoveryKey(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(32));
  return btoa(String.fromCharCode(...bytes));
}

export function downloadRecoveryKey(key: string) {
  const blob = new Blob([key], { type: "text/plain;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = `fily-sync-key-${Date.now()}.txt`;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export async function readRecoveryFile(file: File): Promise<string> {
  const text = (await file.text()).trim();
  const key = text.startsWith("{") ? JSON.parse(text)?.encrypt?.key : text;
  if (typeof key !== "string") throw new Error("密钥无效");
  const bytes = atob(key);
  if (![32, 48].includes(bytes.length)) throw new Error("密钥无效");
  return btoa(bytes);
}
