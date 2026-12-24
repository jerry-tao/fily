import { queryOptions } from "@tanstack/react-query";
import { request } from "@/lib/api-client";

export type Source = {
  id: number;
  name: string;
  kind: string;
  bucketId: number;
  path: string;
  lastScan: string;
  state: string;
  message?: string;
  count: number;
};
export type MediaItem = {
  id: string;
  sourceId: number;
  kind: string;
  title: string;
  generatedTitle?: boolean;
  nfo?: string;
  original?: string;
  year?: string;
  plot?: string;
  genres?: string[];
  rating?: string;
  directors?: string[];
  actors?: { name: string; role?: string }[];
  path: string;
  showId?: string;
  season: number;
  episode: number;
  endEpisode?: number;
  poster?: string;
  backdrop?: string;
  aired?: string;
  addedAt?: number;
};
export type PlaybackProgress = {
  position: number;
  duration: number;
  playedAt: string;
};
export type HistoryEntry = {
  item: MediaItem;
  show?: MediaItem;
  position: number;
  duration: number;
  playedAt: string;
};
export type MediaHome = {
  history: HistoryEntry[];
  recent: MediaItem[];
};
export type Detail = {
  item: MediaItem;
  source: Source;
  show?: MediaItem;
  children?: MediaItem[];
  history?: PlaybackProgress;
};
export const base = "/api/media";
export function isScanning(source: Source) {
  return ["pending", "indexing", "scanning"].includes(source.state);
}

export const sourcesQuery = queryOptions({
  queryKey: ["media", "sources"],
  queryFn: ({ signal }) => request<Source[]>(base + "/sources", { signal }),
  staleTime: 0,
  refetchInterval: (query) => query.state.data?.some(isScanning) ? 2000 : 15000,
});
export function asset(id: string, role: string) {
  return base + "/items/" + encodeURIComponent(id) + "/" + role;
}
export function detailUrl(id: string, season?: number) {
  return (
    "/media/detail?" +
    new URLSearchParams({
      id,
      ...(season === undefined ? {} : { season: String(season) }),
    })
  );
}
export function playUrl(id: string) {
  return "/media/play?id=" + encodeURIComponent(id);
}
export function recordPlayback(
  id: string,
  position: number,
  duration: number,
  keepalive = false,
) {
  const safePos = Number.isFinite(position) && position > 0 ? position : 0;
  const safeDur = Number.isFinite(duration) && duration > 0 ? duration : 0;
  return fetch(base + "/items/" + encodeURIComponent(id) + "/history", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ position: safePos, duration: safeDur }),
    cache: "no-store",
    keepalive,
  }).catch(() => undefined);
}
export function numberLabel(item: MediaItem) {
  if (item.kind !== "episode" || item.season < 0 || item.episode < 0) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return (
    "S" +
    pad(item.season) +
    "E" +
    pad(item.episode) +
    (item.endEpisode ? "–E" + pad(item.endEpisode) : "")
  );
}
