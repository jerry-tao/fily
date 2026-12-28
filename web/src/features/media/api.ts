import { queryOptions } from "@tanstack/react-query";
import { jsonBody, request } from "@/lib/api-client";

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
export type MediaActor = {
  name: string;
  role?: string;
  thumbUrl?: string;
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
  actors?: MediaActor[];
  externalIds?: Record<string, string>;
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
export type ParsedMedia = {
  title?: string;
  alternateTitle?: string;
  year?: number;
  season: number;
  episode: number;
  endEpisode?: number;
  externalIds?: Record<string, string>;
};
export type Detail = {
  item: MediaItem;
  source: Source;
  show?: MediaItem;
  children?: MediaItem[];
  history?: PlaybackProgress;
  parsed?: ParsedMedia;
};
export type ScraperProvider = {
  id: string;
  name: string;
  description?: string;
  website?: string;
  disabled?: boolean;
  kinds: string[];
  capabilities: string[];
  authRequired?: boolean;
  configured: boolean;
  hasBuiltinKey?: boolean;
  keySource?: "custom" | "builtin" | "none";
};
export type ScrapeCandidate = {
  providerId: string;
  id: string;
  kind: string;
  title: string;
  originalTitle?: string;
  subtitle?: string;
  year?: string;
  overview?: string;
  posterUrl?: string;
  externalIds?: Record<string, string>;
  score?: number;
};
export type ScrapeSearchRequest = {
  itemId?: string;
  kind?: string;
  providerIds?: string[];
  title?: string;
  year?: number;
  language?: string;
  externalIds?: Record<string, string>;
};
export type ScrapeSearchResult = {
  query: {
    kind: string;
    title?: string;
    year?: number;
    language?: string;
  };
  candidates: ScrapeCandidate[];
  errors?: Record<string, string>;
};
export type ScrapeFetchRequest = {
  providerId: string;
  id: string;
  kind?: string;
  language?: string;
  season?: number;
  episode?: number;
  externalIds?: Record<string, string>;
};
export type VideoArtwork = {
  providerId: string;
  type: string;
  url: string;
};
export type VideoMetadata = {
  providerId: string;
  kind: string;
  title: string;
  originalTitle?: string;
  year?: string;
  plot?: string;
  rating?: string;
  aired?: string;
  genres?: string[];
  directors?: string[];
  actors?: MediaActor[];
  season?: number;
  episode?: number;
  externalIds?: Record<string, string>;
  artworks?: VideoArtwork[];
};
export type ApplyScrapeRequest = {
  title: string;
  original?: string;
  year?: string;
  plot?: string;
  rating?: string;
  aired?: string;
  genres?: string[];
  directors?: string[];
  actors?: { name: string; role?: string }[];
  externalIds?: Record<string, string>;
  posterUrl?: string;
  backdropUrl?: string;
  downloadArtwork?: boolean;
  season?: number;
  episode?: number;
  scrapeEpisodes?: boolean;
  providerId?: string;
  providerItemId?: string;
  language?: string;
};
export type ApplyScrapeResult = {
  detail: Detail;
  nfoPath?: string;
  posterPath?: string;
  backdropPath?: string;
  updatedSeasons?: number;
  updatedEpisodes?: number;
  warnings?: string[];
};
export type MediaScrapeTab = "ambiguous" | "unmatched" | "matched";

export type MediaScrapeQueueSummary = {
  ambiguous: number;
  unmatched: number;
  failed: number;
  matched: number;
  running: boolean;
  enabled: boolean;
};
export type MediaScrapeReviewItem = {
  item: MediaItem;
  show?: MediaItem;
  status: "ambiguous" | "unmatched" | "failed" | "matched" | "locked";
  error?: string;
  attempts?: number;
  maxAttempts?: number;
  retryAfter?: string;
  candidates?: ScrapeCandidate[];
  updatedAt?: string;
};
export type MediaScrapeQueue = {
  summary: MediaScrapeQueueSummary;
  items: MediaScrapeReviewItem[];
  total: number;
  offset: number;
  limit: number;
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

export const mediaScrapeProvidersQuery = queryOptions({
  queryKey: ["media", "scrape-providers"],
  queryFn: ({ signal }) =>
    request<ScraperProvider[]>(base + "/scrape/providers", { signal }),
  staleTime: 30_000,
});

export function scrapeMediaSearch(req: ScrapeSearchRequest) {
  return request<ScrapeSearchResult>(
    base + "/scrape/search",
    jsonBody("POST", req),
  );
}

export function scrapeMediaFetch(req: ScrapeFetchRequest) {
  return request<VideoMetadata>(
    base + "/scrape/fetch",
    jsonBody("POST", req),
  );
}

export function applyMediaScrape(itemId: string, req: ApplyScrapeRequest) {
  return request<ApplyScrapeResult>(
    base + "/items/" + encodeURIComponent(itemId) + "/scrape",
    jsonBody("POST", req),
  );
}

export const mediaScrapeSummaryQuery = queryOptions({
  queryKey: ["media", "scrape-queue", "summary"],
  queryFn: ({ signal }) =>
    request<MediaScrapeQueue>(base + "/scrape/queue?summary=1", { signal }),
  staleTime: 0,
  refetchInterval: (query) => (query.state.data?.summary.running ? 5000 : 30000),
});

export function mediaScrapeQueuePageQuery(params: {
  tab: MediaScrapeTab;
  q: string;
  offset: number;
  limit: number;
}) {
  const qs = new URLSearchParams({
    tab: params.tab,
    offset: String(params.offset),
    limit: String(params.limit),
  });
  if (params.q.trim()) qs.set("q", params.q.trim());
  return queryOptions({
    queryKey: ["media", "scrape-queue", "page", params.tab, params.q.trim(), params.offset, params.limit],
    queryFn: ({ signal }) =>
      request<MediaScrapeQueue>(base + "/scrape/queue?" + qs.toString(), { signal }),
    staleTime: 0,
    refetchInterval: (query) => (query.state.data?.summary.running ? 5000 : 15000),
  });
}

export function triggerMediaAutoScrape(mode: "missing" | "retry" | "failed" = "missing") {
  return request<{ ok: boolean }>(
    base + "/scrape/run",
    jsonBody("POST", { mode }),
  );
}

export function confirmMediaScrapeCandidate(
  itemId: string,
  body: { providerId: string; id: string; language?: string },
) {
  return request<ApplyScrapeResult>(
    base + "/scrape/queue/" + encodeURIComponent(itemId) + "/confirm",
    jsonBody("POST", body),
  );
}

export function dismissMediaScrapeReview(itemId: string) {
  return request<{ ok: boolean }>(
    base + "/scrape/queue/" + encodeURIComponent(itemId) + "/dismiss",
    { method: "POST" },
  );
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

export function asset(
  id: string,
  role: string,
  rev?: number,
  refresh = false,
) {
  const url = base + "/items/" + encodeURIComponent(id) + "/" + role;
  const params = new URLSearchParams();
  if (rev) params.set("v", String(rev));
  if (refresh) params.set("refresh", "1");
  const query = params.toString();
  return query ? url + "?" + query : url;
}
export function detailUrl(id: string, season?: number) {
  return (
    "/media/detail/" +
    encodeURIComponent(id) +
    (season === undefined ? "" : "/season/" + encodeURIComponent(String(season)))
  );
}
export function playUrl(id: string) {
  return "/media/play/" + encodeURIComponent(id);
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
