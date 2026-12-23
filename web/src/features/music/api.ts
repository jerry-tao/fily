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
  group: string;
  disc: number;
  number: number;
  start: number;
  end: number;
  cover: boolean;
  offline?: boolean;
  coverId?: number;
};
export type Source = { bucketId: number; path: string };
export type Library = {
  tracks: Track[];
  sources: Source[];
  scanning: boolean;
  warnings: string[];
};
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
    "title" | "artist" | "album" | "albumArtist" | "group" | "coverId"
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
export function coverUrl(track: Track) {
  return track.coverId || track.cover
    ? "/api/music/cover?id=" + (track.coverId || track.fileId)
    : undefined;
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
