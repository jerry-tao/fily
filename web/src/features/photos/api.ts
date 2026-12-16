import type { Translator } from "@/i18n/translate";
import { queryOptions } from "@tanstack/react-query";
import { request } from "@/lib/api-client";

export type GPSCoordinate = { Orientation: number; Degrees: number; Minutes: number; Seconds: number };

export type Photo = {
  make?: string;
  model?: string;
  lensMake?: string;
  lensModel?: string;
  exposureTime?: string;
  exposureProgram?: string;
  fNumber?: number;
  iso?: number;
  focalLength?: number;
  focalLength35mm?: number;
  fileSize?: number;
  country?: string;
  province?: string;
  gpsInfo?: { Latitude: GPSCoordinate; Longitude: GPSCoordinate; Altitude: number } | null;
  id: number;
  fileName: string;
  bucketId: number;
  bucketName: string;
  filePath: string;
  time: string;
  city: string;
  width: number;
  height: number;
  video: boolean;
  live: boolean;
};

export type GroupKind = "date" | "city";
export type PhotoGroup = { key: string; count: number; cover: Photo };
export type Selection =
  | { kind: GroupKind; key: string }
  | { kind: "person"; key: string; name: string }
  | { kind: "folder"; key: string; bucketId: number };
export const pageSize = 48;

export const sourcesQuery = queryOptions({
  queryKey: ["photo-sources"],
  queryFn: ({ signal }) => request<number[]>("/api/photos/sources", { signal }),
  staleTime: 0,
  refetchInterval: 10_000,
});

export function setSource(id: number, enabled: boolean) {
  return request<number[]>(`/api/photos/sources/${id}`, { method: enabled ? "PUT" : "DELETE" });
}

export function groupsQuery(sources: number[], kind: GroupKind) {
  return queryOptions({
    queryKey: ["photo-library", sources, "groups", kind],
    queryFn: ({ signal }) =>
      request<PhotoGroup[]>(`/api/photos/${kind === "date" ? "dates" : "cities"}`, { signal }),
    refetchInterval: 15_000,
  });
}

export function photosQuery(sources: number[], selection: Selection | null, page: number) {
  const params = new URLSearchParams({ limit: String(pageSize), offset: String(page * pageSize) });
  let endpoint = "photos";
  if (selection?.kind === "person") {
    endpoint = `people/photos/${selection.key}`;
  } else if (selection?.kind === "folder") {
    endpoint = `folders/${selection.bucketId}`;
    params.set("path", selection.key);
  } else if (selection) {
    endpoint = `groups/${selection.kind}`;
    params.set("key", selection.key);
  }
  return queryOptions({
    queryKey: [selection?.kind === "person" ? "people" : "photo-library", sources, "photos", selection, page],
    queryFn: ({ signal }) =>
      request<{ photos: Photo[]; total: number }>(`/api/photos/${endpoint}?${params}`, { signal }),
    refetchInterval: 10_000,
  });
}

export function mediaUrl(photo: Pick<Photo, "id">, thumbnail = false, live = false) {
  return `/api/photos/${thumbnail ? "thumbnail" : "liveview"}?id=${photo.id}${live ? "&live=1" : ""}`;
}

function dateLabel(key: string, tr: Translator) {
  if (!key || key.startsWith("0001-01-01")) return tr("日期未知");
  const date = new Date(key);
  if (Number.isNaN(date.valueOf())) return tr("日期未知");
  return date.toLocaleDateString(tr.locale, { dateStyle: "long", timeZone: "UTC" });
}

export function groupLabel(selection: Selection, tr: Translator) {
  if (selection.kind === "person") return selection.name;
  if (selection.kind === "folder") return selection.key;
  const { kind, key } = selection;
  return kind === "date" ? dateLabel(key, tr) : key || tr("城市未知");
}
