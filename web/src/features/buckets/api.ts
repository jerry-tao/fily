import { queryOptions } from "@tanstack/react-query";
import { fetchResponse, jsonBody, request } from "@/lib/api-client";

export type BackupTarget = {
  location: string;
  version: number;
  encrypted: boolean;
  compressed: boolean;
};

export type Bucket = {
  id: number;
  name: string;
  location: string;
  description: string;
  size: number;
  backups: BackupTarget[] | null;
  markerStatus?: "ready" | "missing" | "mismatch" | "unavailable";
};

export const bucketsQuery = queryOptions({
  queryKey: ["buckets"],
  queryFn: ({ signal }) => request<Bucket[]>("/api/buckets", { signal }),
});

export type BucketFields = Pick<Bucket, "name" | "description" | "location" | "backups">;

export function saveBucket(fields: BucketFields, existing?: Bucket, markerConfirmation?: string) {
  const url = existing ? `/api/buckets/${existing.id}` : "/api/buckets";
  const body = existing ? { ...existing, ...fields } : { ...fields, markerConfirmation };
  return request<Bucket>(url, jsonBody(existing ? "PUT" : "POST", body));
}

export function removeBucket(id: number) {
  return request<null>(`/api/buckets/${id}`, { method: "DELETE" });
}

export function runBucketTask(id: number, task: "scan" | "sync") {
  return fetchResponse(`/api/buckets/${id}/${task}`, { method: "POST" });
}

export function unbindBucketEncryption(id: number) {
  return request<Bucket>(`/api/buckets/${id}/encryption`, { method: "DELETE" });
}


export function bindBucketMarker(bucket: Bucket) {
  return request<Bucket>(`/api/buckets/${bucket.id}/marker`, jsonBody("POST", { location: bucket.location }));
}
