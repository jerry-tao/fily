import type { Translator } from "@/i18n/translate";
import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { request, jsonBody } from "@/lib/api-client";
import type { FileEntry } from "@/features/files/api";

export type Track = {
  id: string;
  fileId: number;
  bucket: string;
  path: string;
  title: string;
  generatedTitle?: boolean;
  artist: string;
  album: string;
  albumArtist: string;
  year?: string;
  genre?: string;
  group: string;
  disc: number;
  number: number;
  start: number;
  end: number;
  cover: boolean;
  offline?: boolean;
  coverId?: number;
};

export function splitAlbumArtists(value: string): string[] {
  const names = new Map<string, string>();
  for (const part of value.split(/[;；]/)) {
    const name = part.trim();
    const key = name.toLowerCase();
    if (name && !names.has(key)) names.set(key, name);
  }
  return [...names.values()];
}

export function isVariousArtists(name: string): boolean {
  return /^(various artists|多位艺术家)$/i.test(name.trim());
}
export type Source = { bucketId: number; path: string };
export type ArtistAlias = {
  aliasKey: string;
  aliasName: string;
  canonicalName: string;
  mbid?: string;
  source?: string;
  updatedAt?: string;
};
export type ArtistAliasGroup = {
  canonicalName: string;
  mbid?: string;
  source: string;
  aliases: ArtistAlias[];
};
export type ArtistStat = {
  name: string;
  trackCount: number;
  albumCount: number;
};
export type ArtistMergeSuggestion = {
  suggestedCanonical: string;
  reason: "variant" | "folder" | "mbid";
  reasonLabel: string;
  mbid?: string;
  artists: ArtistStat[];
};
export type MergeArtistsResult = {
  canonicalName: string;
  merged: number;
  syncedAlbums: number;
};
export type EnrichArtistsMBResult = {
  queried: number;
  matched: number;
  groups: ArtistAliasGroup[];
  errors?: Record<string, string>;
};
export type Library = {
  tracks: Track[];
  sources: Source[];
  artistAliases?: ArtistAlias[];
  resolvedArtistNames?: Record<string, string>;
  scanning: boolean;
  warnings: string[];
};

export type MusicSummary = {
  sources: Source[];
  scanning: boolean;
  warnings: string[];
  totalTracks: number;
  totalAlbums: number;
  genres: string[];
  years: string[];
  buckets: string[];
  artistAliases?: ArtistAlias[];
};

export type AlbumCard = {
  group: string;
  title: string;
  album: string;
  artist: string;
  rawArtist?: string;
  year?: string;
  bucket: string;
  samplePath: string;
  trackCount: number;
  coverFileId: number;
  hasCover: boolean;
  hasMissingAlbum?: boolean;
  hasMissingArtist?: boolean;
  offline?: boolean;
};

export type AlbumPage = {
  items: AlbumCard[];
  total: number;
  offset: number;
  limit: number;
  more: boolean;
};

export type ArtistCard = {
  key: string;
  name: string;
  mbid?: string;
  albumCount: number;
  trackCount: number;
  coverFileId: number;
  hasCover: boolean;
  offline?: boolean;
};

export type ArtistPage = {
  items: ArtistCard[];
  total: number;
  offset: number;
  limit: number;
  more: boolean;
};

export type ArtistDetail = {
  key: string;
  name: string;
  mbid?: string;
  albums: AlbumCard[];
  tracks: Track[];
};

export type TrackPage = {
  items: Track[];
  total: number;
  offset: number;
  limit: number;
  more: boolean;
};

export type FolderEntry = {
  key: string;
  bucket: string;
  dir: string;
  trackCount: number;
  coverFileId: number;
  hasCover: boolean;
  offline?: boolean;
};

export type CatalogParams = {
  q?: string;
  sort?: string;
  genre?: string;
  year?: string;
  bucket?: string;
  cover?: string;
  group?: string;
  dir?: string;
  review?: boolean;
  trackArtist?: boolean;
  original?: boolean;
  limit?: number;
  offset?: number;
};

function catalogSearchParams(p: CatalogParams): string {
  const qs = new URLSearchParams();
  if (p.q?.trim()) qs.set("q", p.q.trim());
  if (p.sort) qs.set("sort", p.sort);
  if (p.genre) qs.set("genre", p.genre);
  if (p.year) qs.set("year", p.year);
  if (p.bucket) qs.set("bucket", p.bucket);
  if (p.cover) qs.set("cover", p.cover);
  if (p.group) qs.set("group", p.group);
  if (p.dir) qs.set("dir", p.dir);
  if (p.review) qs.set("review", "1");
  if (p.trackArtist) qs.set("trackArtist", "1");
  if (p.original) qs.set("original", "1");
  if (p.limit !== undefined) qs.set("limit", String(p.limit));
  if (p.offset !== undefined) qs.set("offset", String(p.offset));
  const str = qs.toString();
  return str ? "?" + str : "";
}

export const musicSummaryQuery = queryOptions({
  queryKey: ["music", "summary"],
  queryFn: ({ signal }) => request<MusicSummary>("/api/music/summary", { signal }),
  staleTime: 10_000,
  refetchInterval: ({ state }) => (state.data?.scanning ? 3000 : false),
});

export function albumsPageQuery(params: CatalogParams) {
  return queryOptions({
    queryKey: ["music", "albums", params],
    queryFn: ({ signal }) =>
      request<AlbumPage>("/api/music/albums" + catalogSearchParams(params), { signal }),
    staleTime: 10_000,
  });
}

export function artistsPageQuery(params: CatalogParams) {
  return queryOptions({
    queryKey: ["music", "artists", params],
    queryFn: ({ signal }) =>
      request<ArtistPage>("/api/music/artists" + catalogSearchParams(params), { signal }),
    staleTime: 10_000,
  });
}

export function artistDetailQuery(name: string, params: Omit<CatalogParams, "limit" | "offset"> = {}) {
  const qs = new URLSearchParams();
  qs.set("name", name);
  if (params.genre) qs.set("genre", params.genre);
  if (params.year) qs.set("year", params.year);
  if (params.bucket) qs.set("bucket", params.bucket);
  if (params.cover) qs.set("cover", params.cover);
  if (params.trackArtist) qs.set("trackArtist", "1");
  if (params.original) qs.set("original", "1");
  return queryOptions({
    queryKey: ["music", "artist-detail", name, params],
    queryFn: ({ signal }) =>
      request<ArtistDetail>("/api/music/artists/detail?" + qs.toString(), { signal }),
    staleTime: 10_000,
  });
}

export function tracksPageQuery(params: CatalogParams) {
  return queryOptions({
    queryKey: ["music", "tracks", params],
    queryFn: ({ signal }) =>
      request<TrackPage>("/api/music/tracks" + catalogSearchParams(params), { signal }),
    staleTime: 10_000,
  });
}

export function fetchTracksPage(params: CatalogParams, signal?: AbortSignal) {
  return request<TrackPage>("/api/music/tracks" + catalogSearchParams(params), { signal });
}

export function lookupTracksByIds(ids: string[], signal?: AbortSignal) {
  return request<{ tracks: Track[] }>(
    "/api/music/tracks/lookup",
    { ...jsonBody("POST", { ids }), signal },
  );
}

export const musicFoldersQuery = queryOptions({
  queryKey: ["music", "folders"],
  queryFn: ({ signal }) =>
    request<{ items: FolderEntry[] }>("/api/music/folders", { signal }),
  staleTime: 10_000,
});

export function invalidateMusicQueries(client: ReturnType<typeof useQueryClient>) {
  return Promise.all([
    client.invalidateQueries({ queryKey: ["music-library"] }),
    client.invalidateQueries({ queryKey: ["music", "summary"] }),
    client.invalidateQueries({ queryKey: ["music", "albums"] }),
    client.invalidateQueries({ queryKey: ["music", "artists"] }),
    client.invalidateQueries({ queryKey: ["music", "artist-detail"] }),
    client.invalidateQueries({ queryKey: ["music", "tracks"] }),
    client.invalidateQueries({ queryKey: ["music", "folders"] }),
  ]);
}
export type Spec = {
  codec: string;
  rate: number;
  bits?: number;
  channels: number;
  layout?: string;
  mime: string;
};
export type Option = Spec & { mode: string; cached?: boolean };
export type Playback = {
  track: Track;
  audio: Spec;
  options: Option[];
  version: string;
  lyrics: string;
  trackLyrics: boolean;
};
export type Playlist = { id: string; name: string; tracks: string[] };
export type Edit = Partial<
  Pick<
    Track,
    "title" | "artist" | "album" | "albumArtist" | "year" | "genre" | "group" | "coverId"
  >
>;
export type Contents = {
  metadataWriteAcknowledged?: boolean;
  favorites?: string[];
  snapshots?: Record<string, Track>;
  playlists?: Playlist[];
  edits?: Record<string, Edit>;
};
type Collection = { missing?: number[]; revision: number; contents: Contents };

export const sourcesQuery = queryOptions({
  queryKey: ["music-sources"],
  queryFn: ({ signal }) => request<Source[]>("/api/music/sources", { signal }),
  staleTime: 0,
  refetchInterval: 10_000,
});

export function setSource(id: number, enabled: boolean) {
  return request<Source[]>(`/api/music/sources/${id}`, { method: enabled ? "PUT" : "DELETE" });
}

export const libraryQuery = queryOptions({
  queryKey: ["music-library"],
  queryFn: ({ signal }) =>
    request<Library>("/api/music/library", { signal }),
  staleTime: 0,
  refetchInterval: ({ state }) => {
    if (!state.data?.scanning) return 30_000;
    return state.data.tracks.length ? 10_000 : 2000;
  },
});
const collectionQuery = {
  queryKey: ["music-collection"],
  queryFn: () => request<Collection>("/api/music/collection"),
};
export function useCollection() {
  const client = useQueryClient();
  const query = useQuery(collectionQuery);
  const mutation = useMutation({
    mutationFn: async (change: (old: Contents) => Contents) => {
      const old = await client.ensureQueryData(collectionQuery);
      return request<Collection>(
        "/api/music/collection",
        jsonBody("PUT", {
          revision: old.revision,
          contents: change(old.contents),
        }),
      );
    },
    scope: { id: "music-collection" },
    onSuccess: async (data) => {
      client.setQueryData(collectionQuery.queryKey, data);
      await client.invalidateQueries({ queryKey: collectionQuery.queryKey });
    },
    onError: () =>
      client.invalidateQueries({ queryKey: collectionQuery.queryKey }),
  });
  return {
    data: query.data?.contents ?? {},
    loading: query.isPending,
    missing: query.data?.missing || [],
    save: mutation.mutate,
    error: mutation.error || query.error,
    busy: mutation.isPending,
  };
}
export function fileTrack(entry: FileEntry, bucket: string): Track {
  return {
    id: String(entry.id),
    fileId: entry.id,
    title: entry.name,
    bucket,
    path: entry.path,
    artist: "",
    album: "",
    albumArtist: "",
    group: "",
    disc: 0,
    number: 0,
    start: 0,
    end: 0,
    cover: false,
  };
}
export function time(seconds: number) {
  const value = Math.max(0, Math.floor(seconds) || 0);
  return Math.floor(value / 60) + ":" + String(value % 60).padStart(2, "0");
}
export function trackTitle(track: Track, tr: Translator) {
  return track.generatedTitle ? tr("第 {0} 首", track.number) : track.title;
}

export function quality(s: Spec, tr: Translator) {
  return [
    s.codec.toUpperCase(),
    s.rate ? s.rate / 1000 + " kHz" : "",
    s.bits ? s.bits + " bit" : "",
    s.channels === 2 ? tr("双声道") : tr("{0} 声道", s.channels),
  ]
    .filter(Boolean)
    .join(" · ");
}
export function coverUrl(track: Track, refresh = false) {
  if (!track.coverId && !track.cover) return undefined;
  const id = track.coverId || track.fileId;
  return "/api/music/cover?id=" + id + (refresh ? "&refresh=1" : "");
}

type ArtistPhoto = { url: string; manual: boolean; sourceUrl?: string; credit?: string; licenseUrl?: string };

export function artistPhotoQuery(name: string, mbid?: string, manualOnly = false) {
  const params = new URLSearchParams({ name });
  if (mbid) params.set("mbid", mbid);
  if (manualOnly) params.set("manual", "1");
  return queryOptions({
    queryKey: ["music", "artist-photo", name, mbid, manualOnly],
    queryFn: ({ signal }) => request<ArtistPhoto | null>("/api/music/artist-photo?" + params, { signal }),
    staleTime: manualOnly ? 0 : 5 * 60_000,
    gcTime: 30 * 60_000,
    retry: false,
  });
}

export async function setArtistPhoto(name: string, file: File | null): Promise<ArtistPhoto | null> {
  const url = "/api/music/artist-photo?" + new URLSearchParams({ name });
  if (file) return request<ArtistPhoto>(url, { method: "PUT", body: file });
  await request(url, { method: "DELETE" });
  return null;
}

export function playlistId() {
  return Array.from(crypto.getRandomValues(new Uint32Array(4)), (n) =>
    n.toString(16).padStart(8, "0"),
  ).join("");
}

export const tagLabels = {
  title: "曲名",
  artist: "曲目艺术家",
  album: "专辑名",
  albumArtist: "专辑艺术家",
  year: "年份",
  genre: "流派",
  trackNumber: "轨号",
} as const;
export type TagKey = keyof typeof tagLabels;
export type Changes = Partial<Record<TagKey, string | null>>;
export type Preview = {
  trackId: string;
  path: string;
  base: string;
  values?: Partial<Record<TagKey, string>>;
  fallback?: Partial<Record<TagKey, string>>;
  affected?: number;
  cue?: boolean;
  error?: string;
};
export type EditResult = {
  trackId: string;
  tracks?: Track[];
  error?: string;
  conflicts?: TagKey[];
  current?: Preview;
};
export function previewMetadata(trackIds: string[], album: boolean, signal: AbortSignal) {
  return request<Preview[]>("/api/music/metadata/preview", {
    ...jsonBody("POST", { trackIds, album }), signal,
  });
}
export function applyMetadata(
  items: { trackId: string; base: string; changes: Changes; writeSource?: boolean }[],
) {
  return request<EditResult[]>("/api/music/metadata/apply", jsonBody("POST", { items }));
}

export type ScrapeCandidate = {
  providerId: string;
  id: string;
  kind: "track" | "album" | "artist";
  title: string;
  originalTitle?: string;
  subtitle?: string;
  year?: string;
  posterUrl?: string;
  externalIds?: Record<string, string>;
  score?: number;
};

export type ScrapeSearchResult = {
  candidates: ScrapeCandidate[];
  errors?: Record<string, string>;
};

export type ScrapeMusicMetadata = {
  providerId: string;
  kind: "track" | "album" | "artist";
  title?: string;
  artist?: string;
  album?: string;
  albumArtist?: string;
  year?: string;
  releaseDate?: string;
  genres?: string[];
  tracks?: {
    disc?: number;
    number: number;
    title: string;
    artist?: string;
    durationSec?: number;
  }[];
  trackMatches?: Record<string, number>;
  externalIds?: Record<string, string>;
  artworks?: { providerId: string; type: string; url: string }[];
};

export type LyricsFetchResult = {
  trackId: string;
  path?: string;
  saved: boolean;
  lyrics?: {
    providerId: string;
    synced?: string;
    plain?: string;
    instrumental?: boolean;
  };
};

export function scrapeMusicSearch(body: {
  trackId?: string;
  kind?: "track" | "album";
  title?: string;
  artist?: string;
  album?: string;
  albumArtist?: string;
}) {
  return request<ScrapeSearchResult>(
    "/api/music/scrape/search",
    jsonBody("POST", body),
  );
}

export function scrapeMusicFetch(body: {
  providerId: string;
  id: string;
  kind: "track" | "album";
  externalIds?: Record<string, string>;
  localTracks?: { trackId: string; title?: string; fileName?: string }[];
}) {
  return request<ScrapeMusicMetadata>(
    "/api/music/scrape/fetch",
    jsonBody("POST", body),
  );
}

export function fetchTrackLyrics(body: {
  trackId: string;
  title?: string;
  artist?: string;
  album?: string;
  save?: boolean;
  saveIfMissing?: boolean;
}) {
  return request<LyricsFetchResult>(
    "/api/music/lyrics/fetch",
    jsonBody("POST", body),
  );
}

export function saveAlbumCover(body: {
  trackId: string;
  url?: string;
  dataUrl?: string;
}) {
  return request<{ path: string; cover: string }>(
    "/api/music/album/cover",
    jsonBody("POST", body),
  );
}

export type MusicScrapeTab = "ambiguous" | "unmatched" | "matched";

export type MusicScrapeQueueSummary = {
  ambiguous: number;
  unmatched: number;
  failed: number;
  matched: number;
  running: boolean;
  enabled: boolean;
};

export type MusicScrapeReviewItem = {
  track: Track;
  kind?: "album" | "track";
  albumDir?: string;
  albumTitle?: string;
  artist?: string;
  trackCount?: number;
  status: "ambiguous" | "unmatched" | "failed" | "matched" | "locked";
  error?: string;
  attempts?: number;
  maxAttempts?: number;
  retryAfter?: string;
  candidates?: ScrapeCandidate[];
  updatedAt?: string;
};

export type MusicScrapeQueueDetail = {
  trackId: string;
  kind: "album" | "track";
  albumDir: string;
  albumTitle: string;
  artist: string;
  year?: string;
  genre?: string;
  coverFileId?: number;
  trackCount: number;
  tracks: Track[];
};

export type MusicScrapeQueue = {
  summary: MusicScrapeQueueSummary;
  items: MusicScrapeReviewItem[];
  total: number;
  offset: number;
  limit: number;
};

export const musicScrapeSummaryQuery = queryOptions({
  queryKey: ["music", "scrape-queue", "summary"],
  queryFn: ({ signal }) =>
    request<MusicScrapeQueue>("/api/music/scrape/queue?summary=1", { signal }),
  staleTime: 0,
  refetchInterval: (query) => (query.state.data?.summary.running ? 5000 : 30000),
});

export function musicScrapeQueuePageQuery(params: {
  tab: MusicScrapeTab;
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
    queryKey: ["music", "scrape-queue", "page", params.tab, params.q.trim(), params.offset, params.limit],
    queryFn: ({ signal }) =>
      request<MusicScrapeQueue>("/api/music/scrape/queue?" + qs.toString(), { signal }),
    staleTime: 0,
    refetchInterval: (query) => (query.state.data?.summary.running ? 5000 : 15000),
  });
}

export function musicScrapeQueueDetailQuery(trackId: string) {
  return queryOptions({
    queryKey: ["music", "scrape-queue", "detail", trackId],
    queryFn: ({ signal }) =>
      request<MusicScrapeQueueDetail>(
        "/api/music/scrape/queue/" + encodeURIComponent(trackId) + "/detail",
        { signal },
      ),
    staleTime: 10_000,
  });
}

export function triggerMusicAutoScrape(mode: "missing" | "retry" | "failed" = "missing") {
  return request<{ ok: boolean }>(
    "/api/music/scrape/run",
    jsonBody("POST", { mode }),
  );
}

export function confirmMusicScrapeCandidate(
  trackId: string,
  body: { providerId: string; id: string; externalIds?: Record<string, string> },
) {
  return request<{ ok: boolean }>(
    "/api/music/scrape/queue/" + encodeURIComponent(trackId) + "/confirm",
    jsonBody("POST", body),
  );
}

export function dismissMusicScrapeReview(trackId: string) {
  return request<{ ok: boolean }>(
    "/api/music/scrape/queue/" + encodeURIComponent(trackId) + "/dismiss",
    { method: "POST" },
  );
}

export function buildArtistResolver(
  library?: Pick<Library, "artistAliases" | "resolvedArtistNames">,
) {
  const resolved = new Map(Object.entries(library?.resolvedArtistNames ?? {}));
  const aliasesByCanonical = new Map<string, Set<string>>();
  const addAlias = (name: string, canonical: string) => {
    let aliases = aliasesByCanonical.get(canonical);
    if (!aliases) {
      aliases = new Set();
      aliasesByCanonical.set(canonical, aliases);
    }
    aliases.add(name);
  };
  for (const { aliasName, canonicalName } of library?.artistAliases ?? []) {
    addAlias(aliasName, canonicalName);
  }
  for (const [name, canonical] of resolved) {
    addAlias(name, canonical);
  }
  return {
    resolve(raw: string): string {
      const trimmed = raw.trim();
      return resolved.get(trimmed) ?? trimmed;
    },
    aliasesOf(canonical: string): Iterable<string> {
      return aliasesByCanonical.get(canonical) ?? [];
    },
  };
}

export const artistAliasesQuery = queryOptions({
  queryKey: ["music", "artist-aliases"],
  queryFn: ({ signal }) => request<ArtistAliasGroup[]>("/api/music/artists/aliases", { signal }),
  staleTime: 0,
});

export const artistMergeSuggestionsQuery = queryOptions({
  queryKey: ["music", "artist-suggestions"],
  queryFn: ({ signal }) =>
    request<ArtistMergeSuggestion[]>("/api/music/artists/suggestions", { signal }),
  staleTime: 0,
});

export function mergeArtists(body: {
  canonicalName: string;
  aliases: string[];
  mbid?: string;
  syncNfo?: boolean;
}) {
  return request<MergeArtistsResult>("/api/music/artists/merge", jsonBody("POST", body));
}

export function unmergeArtist(body: { canonicalName?: string; aliasKey?: string }) {
  return request<{ ok: boolean }>("/api/music/artists/unmerge", jsonBody("POST", body));
}

export function enrichArtistsMusicBrainz(body: { artists?: string[]; limit?: number } = {}) {
  return request<EnrichArtistsMBResult>("/api/music/artists/enrich-mb", jsonBody("POST", body));
}
