import { jsonBody, request } from "@/lib/api-client";

export type Snapshot = { location: string; time: string };

export function createBackup(id: number, destination: string) {
  return request<Snapshot>(`/api/buckets/${id}/backup`, jsonBody("POST", { destination }));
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
