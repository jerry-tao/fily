"use client";
import { useTranslation } from "@/i18n/provider";
import Image from "next/image";
import Link from "next/link";

import { useEffect, useRef, useState, type ComponentProps, type ReactNode, type Ref } from "react";
import { useRouter } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import {
  ArrowDown,
  ArrowUp,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Disc3,
  Folder,
  FolderOpen,
  Heart,
  ImagePlus,
  ListPlus,
  Merge,
  MoreHorizontal,
  Music2,
  Pencil,
  Play,
  Shuffle,
} from "lucide-react";
import {
  LibraryHeading,
  LibrarySelect,
  LibraryToolbar,
  ResetLibraryFilters,
} from "@/components/library-controls";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import { bucketsQuery } from "@/features/buckets/api";
import { directoryUrl } from "@/features/files/file-table";
import { useBrowserPathname, useUrlParams } from "@/lib/navigation";
import { usePlayer } from "./player";
import { MetadataEditor } from "./metadata-editor";
import { LyricsDialog } from "./lyrics-dialog";
import { MusicScrapeReviewDialog } from "./scrape-review-dialog";
import { ArtistMergeDialog } from "./artist-merge-dialog";
import { ArtistRenameDialog } from "./artist-rename-dialog";
import { ArtistPhotoDialog } from "./artist-photo-dialog";
import {
  artistPhotoQuery,
  buildArtistResolver,
  isVariousArtists,
  playlistId,
  trackTitle,
  libraryQuery,
  musicScrapeSummaryQuery,
  useCollection,
  coverUrl,
  splitAlbumArtists,
  time,
  type Track,
} from "./api";
import {
  albumPath,
  artistAlbumPath,
  artistPath,
  folderPath,
  musicTabPath,
  parseMusicPath,
  playlistPath,
  reviewPath,
  type MusicLocation,
  type MusicTab,
} from "./urls";

function Artwork({ t, children }: { t: Track; children?: ReactNode }) {
  const url = coverUrl(t);
  return (
    <div className="album-art">
      {url ? (
        <Image
          unoptimized
          width={480}
          height={480}
          loading="lazy"
          src={url}
          alt=""
        />
      ) : (
        <Disc3 size={52} />
      )}
      {children}
    </div>
  );
}

function CoverWarm({ track }: { track?: Track }) {
  const url = track ? coverUrl(track, true) : undefined;
  useEffect(() => {
    if (!url) return;
    const controller = new AbortController();
    void fetch(url, { signal: controller.signal, cache: "no-store" })
      .then((response) => response.arrayBuffer())
      .catch(() => undefined);
    return () => controller.abort();
  }, [url]);
  return null;
}
type MenuAction = {
  label: string;
  icon: ReactNode;
  onSelect: () => void;
};

function ActionMenu({
  label,
  actions,
}: {
  label: string;
  actions: MenuAction[];
}) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const closeOutside = (event: PointerEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    const closeOnEscape = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    document.addEventListener("pointerdown", closeOutside);
    document.addEventListener("keydown", closeOnEscape);
    return () => {
      document.removeEventListener("pointerdown", closeOutside);
      document.removeEventListener("keydown", closeOnEscape);
    };
  }, [open]);

  return (
    <div className={"card-menu" + (open ? " is-open" : "")} ref={root}>
      <button
        type="button"
        className="icon-btn card-menu-trigger"
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        title={label}
        onClick={() => setOpen((value) => !value)}
      >
        <MoreHorizontal size={18} />
      </button>
      {open && (
        <div className="card-menu-popover" role="menu">
          {actions.map((action) => (
            <button
              key={action.label}
              type="button"
              role="menuitem"
              className="card-menu-item"
              onClick={() => {
                setOpen(false);
                action.onSelect();
              }}
            >
              {action.icon}
              <span>{action.label}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

function AlbumCard({
  cover,
  title,
  meta,
  onOpen,
  menu,
  cardRef,
  artwork,
  credit,
}: {
  cover: Track;
  title: string;
  meta: string;
  onOpen: () => void;
  menu?: MenuAction[];
  cardRef?: Ref<HTMLDivElement>;
  artwork?: ReactNode;
  credit?: ReactNode;
}) {
  const tr = useTranslation();
  return (
    <div className="album-card" ref={cardRef}>
      <button type="button" className="album-card-main" onClick={onOpen}>
        <Artwork t={cover}>{artwork}</Artwork>
        <strong>{title}</strong>
        <small>{meta}</small>
      </button>
      {credit}
      {menu && menu.length > 0 && (
        <ActionMenu label={tr("操作 ") + title} actions={menu} />
      )}
    </div>
  );
}

function ArtistCard({ mbid, ...card }: ComponentProps<typeof AlbumCard> & { mbid?: string }) {
  const tr = useTranslation();
  const ref = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(false);
  const [loadedPhoto, setLoadedPhoto] = useState<string>();
  const [failedPhoto, setFailedPhoto] = useState<string>();
  const { data: photo } = useQuery({
    ...artistPhotoQuery(card.title, mbid || undefined, mbid === ""),
    enabled: visible,
  });

  useEffect(() => {
    const element = ref.current;
    if (!element) return;
    const observer = new IntersectionObserver(([entry]) => {
      if (!entry.isIntersecting) return;
      setVisible(true);
      observer.disconnect();
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  const photoVisible = !!photo && photo.url === loadedPhoto && photo.url !== failedPhoto;
  return (
    <AlbumCard
      {...card}
      cardRef={ref}
      artwork={photo && photo.url !== failedPhoto && (
        <Image
          key={photo.url}
          className="artist-card-photo"
          style={{ opacity: photoVisible ? 1 : 0 }}
          src={photo.url}
          width={480}
          height={480}
          alt=""
          unoptimized
          referrerPolicy="no-referrer"
          onLoad={() => setLoadedPhoto(photo.url)}
          onError={() => setFailedPhoto(photo.url)}
        />
      )}
      credit={photoVisible && photo.sourceUrl && (
        <div className="artist-card-credit">
          <a href={photo.sourceUrl} target="_blank" rel="noreferrer" title={photo.credit}>
            {photo.credit || "Wikimedia Commons"}
          </a>
          {photo.licenseUrl && (
            <a className="artist-card-license" href={photo.licenseUrl} target="_blank" rel="noreferrer">
              {tr("许可")}
            </a>
          )}
        </div>
      )}
    />
  );
}

const tabs = ["专辑", "艺术家", "歌曲", "文件夹", "歌单", "待整理"] as const;
type Tab = MusicTab;
type AlbumSort =
  | "title"
  | "title_desc"
  | "artist"
  | "year_desc"
  | "year_asc"
  | "tracks_desc"
  | "path";
type ArtistSort = "name" | "name_desc" | "albums_desc" | "tracks_desc";
type SongSort =
  | "default"
  | "title"
  | "artist"
  | "album"
  | "year_desc"
  | "duration_desc";
type CoverFilter = "" | "missing_cover" | "has_cover";

function cmpText(a: string, b: string): number {
  return a.localeCompare(b, "zh-CN", { numeric: true, sensitivity: "base" });
}
function groupYear(items: Track[]): string {
  for (const t of items) {
    const y = t.year?.trim();
    if (y) return y;
  }
  return "";
}
type ArtistAlbum = {
  key: string;
  title: string;
  hasAlbum: boolean;
  cover: Track;
  tracks: Track[];
};
function albumFolderName(track: Track): string {
  const parts = track.path.split("/").filter(Boolean);
  parts.pop();
  while (parts.length > 1) {
    const last = parts[parts.length - 1].toLowerCase();
    const match = /^(?:disc|disk|cd)[\s\-_.]*(\d+)$/.exec(last);
    if (match && Number(match[1]) > 0) {
      parts.pop();
    } else {
      break;
    }
  }
  return parts[parts.length - 1] || "";
}
function albumDirOf(trackPath: string): string {
  const parts = trackPath.split("/").filter(Boolean);
  parts.pop();
  while (parts.length > 1) {
    const last = parts[parts.length - 1].trim();
    const disc = /^(?:disc|disk|cd)(?:[\s\-_.]*(\d+))?$/i.exec(last);
    if (disc && (!disc[1] || Number(disc[1]) > 0)) parts.pop();
    else break;
  }
  return parts.length ? "/" + parts.join("/") : "/";
}
function albumLocationOf(tracks: Track[]) {
  for (const track of tracks) {
    if (!track.bucket) continue;
    const dir = albumDirOf(track.path);
    return {
      bucket: track.bucket,
      dir,
      label: track.bucket + (dir === "/" ? "" : dir),
    };
  }
  return undefined;
}
type FolderNode = {
  key: string;
  bucket: string;
  path: string;
  name: string;
  children: Map<string, FolderNode>;
  tracks: Track[];
  total: number;
};
function folderNodeKey(bucket: string, dir: string) {
  return bucket + (dir === "/" ? "" : dir);
}
function buildFolderTree(tracks: Track[]) {
  const roots = new Map<string, FolderNode>();
  for (const track of tracks) {
    if (!track.bucket) continue;
    let root = roots.get(track.bucket);
    if (!root) {
      root = {
        key: track.bucket,
        bucket: track.bucket,
        path: "/",
        name: track.bucket,
        children: new Map(),
        tracks: [],
        total: 0,
      };
      roots.set(track.bucket, root);
    }
    root.total++;
    const parts = track.path.split("/").filter(Boolean);
    parts.pop();
    let node = root;
    let dir = "";
    for (const part of parts) {
      dir += "/" + part;
      let child = node.children.get(part);
      if (!child) {
        child = {
          key: folderNodeKey(track.bucket, dir),
          bucket: track.bucket,
          path: dir,
          name: part,
          children: new Map(),
          tracks: [],
          total: 0,
        };
        node.children.set(part, child);
      }
      node = child;
      node.total++;
    }
    node.tracks.push(track);
  }
  const byKey = new Map<string, FolderNode>();
  const sort = (node: FolderNode) => {
    byKey.set(node.key, node);
    node.tracks.sort((a, b) => cmpText(a.path, b.path));
    node.children = new Map(
      [...node.children.entries()].sort(([a], [b]) => cmpText(a, b)),
    );
    for (const child of node.children.values()) sort(child);
  };
  return {
    roots: [...roots.values()]
      .sort((a, b) => cmpText(a.name, b.name))
      .map((root) => {
        sort(root);
        return root;
      }),
    byKey,
  };
}
function FolderBranch({
  node,
  depth,
  selectedKey,
  expanded,
  onToggle,
  onSelect,
}: {
  node: FolderNode;
  depth: number;
  selectedKey: string | null;
  expanded: Record<string, boolean>;
  onToggle: (key: string, open: boolean) => void;
  onSelect: (key: string) => void;
}) {
  const tr = useTranslation();
  const hasChildren = node.children.size > 0;
  const open =
    expanded[node.key] ??
    (depth === 0 ||
      (selectedKey !== null &&
        (selectedKey === node.key || selectedKey.startsWith(node.key + "/"))));
  const selected = selectedKey === node.key;
  const Chevron = open ? ChevronDown : ChevronRight;
  const Icon = open && hasChildren ? FolderOpen : Folder;
  return (
    <li
      role="treeitem"
      aria-expanded={hasChildren ? open : undefined}
      aria-selected={selected}
    >
      <div
        className={"music-folder-node" + (selected ? " selected" : "")}
        style={{ paddingInlineStart: 4 + depth * 16 }}
      >
        {hasChildren ? (
          <button
            type="button"
            className="folder-chevron"
            aria-label={open ? tr("收起文件夹") : tr("展开文件夹")}
            onClick={() => onToggle(node.key, !open)}
          >
            <Chevron size={14} />
          </button>
        ) : (
          <span className="folder-chevron-spacer" aria-hidden="true" />
        )}
        <button
          type="button"
          className="folder-select"
          onClick={() => onSelect(node.key)}
        >
          <Icon size={16} />
          <span>{node.name}</span>
          <small>{tr("{0} 首", node.total)}</small>
        </button>
      </div>
      {open && hasChildren && (
        <ul role="group">
          {[...node.children.values()].map((child) => (
            <FolderBranch
              key={child.key}
              node={child}
              depth={depth + 1}
              selectedKey={selectedKey}
              expanded={expanded}
              onToggle={onToggle}
              onSelect={onSelect}
            />
          ))}
        </ul>
      )}
    </li>
  );
}
function sortTracks(tracks: Track[]) {
  return tracks
    .slice()
    .sort(
      (a, b) =>
        a.disc - b.disc ||
        a.number - b.number ||
        a.path.localeCompare(b.path),
    );
}
function groupAlbums(tracks: Track[], unknownAlbum: string): ArtistAlbum[] {
  const byAlbum = new Map<string, Track[]>();
  for (const t of tracks) {
    const list = byAlbum.get(t.group);
    if (list) list.push(t);
    else byAlbum.set(t.group, [t]);
  }
  return Array.from(byAlbum, ([key, items]) => ({
    key,
    title: items[0].album || unknownAlbum,
    hasAlbum: !!items[0].album,
    cover: items.find((t) => t.coverId || t.cover) || items[0],
    tracks: sortTracks(items),
  })).sort((a, b) => {
    if (a.hasAlbum !== b.hasAlbum) return a.hasAlbum ? -1 : 1;
    return a.title.localeCompare(b.title);
  });
}
export function MusicLibrary() {
  const pathname = useBrowserPathname();
  if (!pathname) return <Loading />;
  return (
    <MusicLibraryView
      key={pathname}
      route={parseMusicPath(pathname)}
    />
  );
}
function MusicLibraryView({ route }: { route: MusicLocation }) {
  const tr = useTranslation();
  const router = useRouter();
  const { params, pathname, setParams } = useUrlParams();
  const library = useQuery(libraryQuery);
  const scrapeQueue = useQuery(musicScrapeSummaryQuery);
  const buckets = useQuery({ ...bucketsQuery, enabled: library.isSuccess });
  const [reviewOpen, setReviewOpen] = useState(false);
  const [mergeOpen, setMergeOpen] = useState(false);
  const pendingReviewCount =
    (scrapeQueue.data?.summary.ambiguous ?? 0) +
    (scrapeQueue.data?.summary.unmatched ?? 0) +
    (scrapeQueue.data?.summary.failed ?? 0);
  const coll = useCollection();
  const p = usePlayer();
  const tab: Tab = route.tab;
  const group = route.group;
  const artistAlbum = route.artistAlbum;
  const showTrackArtists = params.get("trackArtist") === "1";
  const search = params.get("q") ?? "";
  const albumSortParam = params.get("albumSort") ?? "title";
  const albumSort: AlbumSort = [
    "title",
    "title_desc",
    "artist",
    "year_desc",
    "year_asc",
    "tracks_desc",
    "path",
  ].includes(albumSortParam)
    ? (albumSortParam as AlbumSort)
    : "title";
  const artistSortParam = params.get("artistSort") ?? "name";
  const artistSort: ArtistSort = ["name", "name_desc", "albums_desc", "tracks_desc"].includes(
    artistSortParam,
  )
    ? (artistSortParam as ArtistSort)
    : "name";
  const songSortParam = params.get("songSort") ?? "default";
  const songSort: SongSort = [
    "default",
    "title",
    "artist",
    "album",
    "year_desc",
    "duration_desc",
  ].includes(songSortParam)
    ? (songSortParam as SongSort)
    : "default";
  const genreFilter = params.get("genre") ?? "";
  const yearFilter = params.get("year") ?? "";
  const bucketFilter = params.get("bucket") ?? "";
  const coverParam = params.get("cover") ?? "";
  const coverFilter: CoverFilter = ["missing_cover", "has_cover"].includes(coverParam)
    ? (coverParam as CoverFilter)
    : "";
  const [menu, setMenu] = useState<Track | null>(null);
  const [editing, setEditing] = useState<{
    items: Track[];
    album: boolean;
  } | null>(null);
  const [lyricsTrack, setLyricsTrack] = useState<Track | null>(null);
  const original = params.get("original") === "1";
  const [saved, setSaved] = useState<string | number>("");
  const [playlistName, setPlaylistName] = useState("");
  const [naming, setNaming] = useState<"new" | "rename" | null>(null);
  const [renamingArtist, setRenamingArtist] = useState<{
    artist: string;
    tracks: Track[];
  } | null>(null);
  const [editingArtistPhoto, setEditingArtistPhoto] = useState<string | null>(null);
  const [expandedFolders, setExpandedFolders] = useState<
    Record<string, boolean>
  >({});
  const setSearch = (value: string) => setParams({ q: value || null });
  const setAlbumSort = (value: AlbumSort) =>
    setParams({ albumSort: value === "title" ? null : value });
  const setArtistSort = (value: ArtistSort) =>
    setParams({ artistSort: value === "name" ? null : value });
  const setSongSort = (value: SongSort) =>
    setParams({ songSort: value === "default" ? null : value });
  const setGenreFilter = (value: string) => setParams({ genre: value || null });
  const setYearFilter = (value: string) => setParams({ year: value || null });
  const setBucketFilter = (value: string) => setParams({ bucket: value || null });
  const setCoverFilter = (value: CoverFilter) => setParams({ cover: value || null });
  const isMusicRoot = pathname.replace(/\/+$/, "") === "/music";
  const legacyMusicType = params.get("tab");
  const legacyMusicGroup = params.get("group");
  const legacyMusicUrl =
    isMusicRoot &&
    (legacyMusicType === "artist" ||
      legacyMusicType === "album" ||
      legacyMusicGroup !== null);
  useEffect(() => {
    if (!legacyMusicUrl) return;
    let target = "/music";
    if (legacyMusicType === "artist") {
      target = legacyMusicGroup
        ? artistPath(legacyMusicGroup)
        : musicTabPath("艺术家");
    } else if (legacyMusicGroup) {
      target = albumPath(legacyMusicGroup);
    }
    const next = new URLSearchParams(params.toString());
    next.delete("tab");
    next.delete("group");
    const query = next.toString();
    router.replace(target + (query ? "?" + query : ""));
  }, [legacyMusicGroup, legacyMusicType, legacyMusicUrl, params, router]);
  function navigateWithParams(
    path: string,
    changes: Record<string, string | null>,
  ) {
    const next = new URLSearchParams(params.toString());
    for (const [key, value] of Object.entries(changes)) {
      if (value === null) next.delete(key);
      else next.set(key, value);
    }
    const query = next.toString();
    router.push(path + (query ? "?" + query : ""));
  }
  function openGroup(key: string) {
    if (tab === "专辑") router.push(albumPath(key));
    else if (tab === "待整理") router.push(reviewPath(key));
    else if (tab === "艺术家") router.push(artistPath(key));
    else if (tab === "歌单") router.push(playlistPath(key));
    else if (tab === "文件夹") router.push(folderPath(key));
  }
  function openArtistAlbum(key: string) {
    if (activeGroup) router.push(artistAlbumPath(activeGroup, key));
  }
  if (legacyMusicUrl) return <Loading />;
  if (library.isPending) return <Loading />;
  if (library.isError)
    return <QueryError error={library.error} retry={library.refetch} />;
  const data = library.data;
  const sourceCount = new Set(data.sources.map((source) => source.bucketId))
    .size;
  const hasPreferences = Object.values(coll.data.edits ?? {}).some(
    (e) => e.group || e.coverId,
  );
  const songs: Track[] = data.tracks.map((t) => {
    const pref = original ? undefined : coll.data.edits?.[t.id];
    return { ...t, group: pref?.group || t.group, coverId: pref?.coverId };
  });
  const legacy = data.tracks.filter((t) => {
    const old = coll.data.edits?.[t.id];
    return (
      old &&
      (["title", "artist", "album", "albumArtist"] as const).some(
        (k) => old[k] !== undefined && old[k] !== t[k],
      )
    );
  });
  const lists = coll.data.playlists || [];
  const favorites = coll.data.favorites || [];
  const list = lists.find((l) => l.id === group);
  const byId = new Map(songs.map((t) => [t.id, t]));
  const find = (id: string) => {
    const snapshot = coll.data.snapshots?.[id];
    return (
      byId.get(id) ||
      (snapshot && !coll.missing.includes(snapshot.fileId)
        ? snapshot
        : undefined)
    );
  };
  const artistResolver = buildArtistResolver(original ? undefined : data);
  const artistMBIDs = new Map<string, string>();
  if (tab === "艺术家" && !original) {
    for (const { canonicalName, mbid } of data.artistAliases ?? []) {
      if (!mbid) continue;
      const existing = artistMBIDs.get(canonicalName);
      artistMBIDs.set(canonicalName, existing === undefined || existing === mbid ? mbid : "");
    }
  }
  const albumCredits = new Map<string, Set<string>>();
  const compilationArtists = new Map<string, Set<string>>();
  for (const t of songs) {
    if (!t.albumArtist) continue;
    const credits = albumCredits.get(t.group) ?? new Set<string>();
    for (const name of splitAlbumArtists(t.albumArtist)) {
      credits.add(isVariousArtists(name) ? "Various Artists" : artistResolver.resolve(name));
    }
    albumCredits.set(t.group, credits);
  }
  for (const t of songs) {
    if (!t.artist.trim() || !albumCredits.get(t.group)?.has("Various Artists")) continue;
    const performers = compilationArtists.get(t.group) ?? new Set<string>();
    performers.add(artistResolver.resolve(t.artist));
    compilationArtists.set(t.group, performers);
  }
  const albumArtistLabel = (t: Track) => {
    const credits = albumCredits.get(t.group);
    if (!credits?.size) return "";
    if (credits.size > 1 || credits.has("Various Artists")) return tr("多位艺术家");
    return [...credits][0];
  };
  const artistKeys = (t: Track) => {
    if (showTrackArtists && t.artist.trim()) return [artistResolver.resolve(t.artist)];
    const credits = albumCredits.get(t.group);
    if (credits?.has("Various Artists")) {
      return [...new Set([...credits, ...(compilationArtists.get(t.group) ?? [])])];
    }
    if (credits?.size) return [...credits];
    return [artistResolver.resolve(t.artist) || "\0"];
  };
  const artistTitle = (key: string) =>
    key === "\0" ? tr("未知艺术家") : isVariousArtists(key) ? tr("多位艺术家") : key;
  const artistNameOf = (t: Track) => {
    if (showTrackArtists && t.artist) return artistResolver.resolve(t.artist);
    return albumArtistLabel(t) || artistResolver.resolve(t.artist);
  };
  const groupTitle = (t: Track) =>
    tab === "专辑"
      ? t.album || tr("未归档专辑")
      : tab === "待整理"
        ? t.album || albumFolderName(t) || tr("未归档专辑")
        : artistNameOf(t) || tr("未知艺术家");
  const availableGenres = Array.from(
    new Set(songs.map((t) => t.genre?.trim()).filter((v): v is string => !!v)),
  ).sort(cmpText);
  const availableYears = Array.from(
    new Set(songs.map((t) => t.year?.trim()).filter((v): v is string => !!v)),
  ).sort((a, b) => b.localeCompare(a));
  const availableBuckets = Array.from(
    new Set(songs.map((t) => t.bucket).filter(Boolean)),
  ).sort(cmpText);
  const hasFilters = Boolean(
    genreFilter || yearFilter || bucketFilter || coverFilter,
  );
  const resetFilters = () => {
    setParams({ genre: null, year: null, bucket: null, cover: null });
  };
  const term = search.trim().toLocaleLowerCase();
  const filtered = songs.filter((t) => {
    if (
      genreFilter &&
      (t.genre?.trim().toLowerCase() ?? "") !== genreFilter.toLowerCase()
    ) {
      return false;
    }
    if (yearFilter) {
      const y = t.year?.trim() ?? "";
      if (yearFilter === "unknown" ? y !== "" : y !== yearFilter) return false;
    }
    if (bucketFilter && t.bucket !== bucketFilter) return false;
    if (coverFilter === "missing_cover" && (t.cover || t.coverId)) return false;
    if (coverFilter === "has_cover" && !t.cover && !t.coverId) return false;
    if (!term) return true;
    const names = [...(albumCredits.get(t.group) ?? []), artistResolver.resolve(t.artist)];
    return [
      trackTitle(t, tr),
      t.artist,
      t.album,
      t.albumArtist,
      albumArtistLabel(t),
      ...names.flatMap((name) => [name, ...artistResolver.aliasesOf(name)]),
    ].some((v) => v.toLocaleLowerCase().includes(term));
  });
  const sortedFiltered =
    songSort === "default"
      ? filtered
      : filtered.slice().sort((a, b) => {
          switch (songSort) {
            case "title":
              return cmpText(trackTitle(a, tr), trackTitle(b, tr));
            case "artist":
              return (
                cmpText(artistNameOf(a), artistNameOf(b)) ||
                cmpText(trackTitle(a, tr), trackTitle(b, tr))
              );
            case "album":
              return (
                cmpText(a.album || "", b.album || "") ||
                a.disc - b.disc ||
                a.number - b.number ||
                cmpText(trackTitle(a, tr), trackTitle(b, tr))
              );
            case "year_desc": {
              const ya = a.year?.trim() ?? "";
              const yb = b.year?.trim() ?? "";
              if (!ya && !yb) return cmpText(trackTitle(a, tr), trackTitle(b, tr));
              if (!ya) return 1;
              if (!yb) return -1;
              return (
                yb.localeCompare(ya) ||
                cmpText(a.album || "", b.album || "") ||
                a.disc - b.disc ||
                a.number - b.number
              );
            }
            case "duration_desc":
              return (
                b.end - b.start - (a.end - a.start) ||
                cmpText(trackTitle(a, tr), trackTitle(b, tr))
              );
            default:
              return 0;
          }
        });
  const folders = tab === "文件夹" && !term;
  const folderTree = tab === "文件夹" ? buildFolderTree(songs) : null;
  const grouped = !term && ["专辑", "艺术家", "待整理"].includes(tab);
  const groups = new Map<string, Track[]>();
  if (grouped) {
    if (tab === "待整理") {
      const reviewGroups = new Set(
        filtered
          .filter((t) => !t.album || !(t.artist || t.albumArtist))
          .map((t) => t.group),
      );
      for (const t of filtered) {
        if (!reviewGroups.has(t.group)) continue;
        const k = t.group;
        if (!groups.has(k)) groups.set(k, []);
        groups.get(k)!.push(t);
      }
    } else {
      for (const t of filtered) {
        for (const k of tab === "艺术家" ? artistKeys(t) : [t.group]) {
          if (!groups.has(k)) groups.set(k, []);
          groups.get(k)!.push(t);
        }
      }
    }
  }
  const sortedGroups: [string, Track[]][] = Array.from(groups).sort((a, b) => {
    const [ka, itemsA] = a;
    const [kb, itemsB] = b;
    if (tab === "艺术家") {
      const unknownA = ka === "\0";
      const unknownB = kb === "\0";
      if (unknownA !== unknownB) return unknownA ? 1 : -1;
      const nameA = artistTitle(ka);
      const nameB = artistTitle(kb);
      switch (artistSort) {
        case "name_desc":
          return cmpText(nameB, nameA);
        case "albums_desc":
          return (
            new Set(itemsB.map((t) => t.group)).size -
              new Set(itemsA.map((t) => t.group)).size || cmpText(nameA, nameB)
          );
        case "tracks_desc":
          return itemsB.length - itemsA.length || cmpText(nameA, nameB);
        default:
          return cmpText(nameA, nameB);
      }
    }
    const titleA = groupTitle(itemsA[0]);
    const titleB = groupTitle(itemsB[0]);
    switch (albumSort) {
      case "title_desc":
        return cmpText(titleB, titleA);
      case "artist":
        return (
          cmpText(artistNameOf(itemsA[0]), artistNameOf(itemsB[0])) ||
          cmpText(titleA, titleB)
        );
      case "year_desc": {
        const ya = groupYear(itemsA);
        const yb = groupYear(itemsB);
        if (!ya && !yb) return cmpText(titleA, titleB);
        if (!ya) return 1;
        if (!yb) return -1;
        return yb.localeCompare(ya) || cmpText(titleA, titleB);
      }
      case "year_asc": {
        const ya = groupYear(itemsA);
        const yb = groupYear(itemsB);
        if (!ya && !yb) return cmpText(titleA, titleB);
        if (!ya) return 1;
        if (!yb) return -1;
        return ya.localeCompare(yb) || cmpText(titleA, titleB);
      }
      case "tracks_desc":
        return itemsB.length - itemsA.length || cmpText(titleA, titleB);
      case "path":
        return ka.localeCompare(kb);
      default:
        return cmpText(titleA, titleB);
    }
  });
  let activeGroup =
    tab === "待整理" && group !== null && !groups.has(group) ? null : group;
  if (
    folders &&
    folderTree &&
    (activeGroup === null || !folderTree.byKey.has(activeGroup))
  ) {
    activeGroup = folderTree.roots[0]?.key ?? null;
  }
  if (
    tab === "艺术家" &&
    activeGroup !== null &&
    !original &&
    !groups.has(activeGroup)
  ) {
    activeGroup = isVariousArtists(activeGroup) ? "Various Artists" : artistResolver.resolve(activeGroup);
  }
  const playlist = tab === "歌单" && activeGroup !== null && !term;
  const ids = playlist
    ? activeGroup === "favorites"
      ? favorites
      : list?.tracks || []
    : [];
  const artistTracks =
    tab === "艺术家" && activeGroup !== null && !term
      ? groups.get(activeGroup) || []
      : [];
  const artistAlbums =
    artistTracks.length > 0
      ? groupAlbums(artistTracks, tr("未归档专辑"))
      : [];
  const selectedArtistAlbum =
    artistAlbum !== null
      ? artistAlbums.find((a) => a.key === artistAlbum)
      : undefined;
  const inArtistDetail =
    tab === "艺术家" && activeGroup !== null && !term && !selectedArtistAlbum;
  const inArtistAlbum =
    tab === "艺术家" && activeGroup !== null && !term && !!selectedArtistAlbum;
  const selectedFolder =
    folders && activeGroup ? folderTree?.byKey.get(activeGroup) : undefined;
  const showFolderTree =
    folders && !!folderTree && folderTree.roots.length > 0;
  const prefix = activeGroup ? activeGroup + "/" : "";
  const folderTracks = folders
    ? songs.filter((t) => {
        const path = t.path.startsWith("/") ? t.path : "/" + t.path;
        return (t.bucket + path).startsWith(prefix);
      })
    : [];
  const rows: (Track | undefined)[] = folders
    ? folderTracks.slice().sort((a, b) => cmpText(a.path, b.path))
    : playlist
      ? ids.map(find)
      : inArtistAlbum
        ? selectedArtistAlbum.tracks
        : inArtistDetail
          ? artistAlbums.flatMap((a) => a.tracks)
          : grouped && activeGroup !== null
            ? sortTracks(groups.get(activeGroup) || [])
            : sortedFiltered;
  const albumDetailTracks = inArtistAlbum
    ? selectedArtistAlbum.tracks
    : (tab === "专辑" || tab === "待整理") &&
        activeGroup !== null &&
        !term &&
        rows.length > 0
      ? rows.filter((t): t is Track => !!t)
      : null;
  const albumLocation = albumDetailTracks
    ? albumLocationOf(albumDetailTracks)
    : undefined;
  const matchedAlbumBucket = albumLocation
    ? buckets.data?.find((bucket) => bucket.name === albumLocation.bucket)
    : undefined;
  const showingGroups =
    !term && activeGroup === null && (grouped || tab === "歌单");
  const playableTracks: Track[] = showingGroups
    ? tab === "专辑" || tab === "待整理"
      ? sortedGroups
          .flatMap(([, items]) => sortTracks(items))
          .filter((t) => !t.offline)
      : tab === "艺术家"
        ? [...new Map(
            sortedGroups
              .flatMap(([, items]) =>
                groupAlbums(items, tr("未归档专辑")).flatMap((a) => a.tracks),
              )
              .filter((t) => !t.offline)
              .map((t) => [t.id, t]),
          ).values()]
        : []
    : folders
      ? folderTracks.filter((t) => !t.offline)
      : rows.filter((t): t is Track => !!t && !t.offline);
  const title = inArtistAlbum
    ? selectedArtistAlbum.title
    : selectedFolder
      ? selectedFolder.name
      : folders && activeGroup
        ? activeGroup
        : playlist
          ? list?.name || tr("我的收藏")
          : activeGroup && grouped && rows[0]
            ? tab === "艺术家"
              ? artistTitle(activeGroup)
              : groupTitle(rows[0])
            : term
              ? tr("搜索结果")
              : tr(tab);
  const collectionMeta = inArtistAlbum
    ? [
        albumArtistLabel(selectedArtistAlbum.tracks[0]) || artistTitle(activeGroup ?? "\0"),
        tr("{0} 首", selectedArtistAlbum.tracks.length),
      ].join(" · ")
    : inArtistDetail && artistAlbums.length > 0
      ? [
          tr("{0} 张专辑", artistAlbums.length),
          tr("{0} 首", rows.length),
        ].join(" · ")
      : selectedFolder
        ? [
            selectedFolder.bucket +
              (selectedFolder.path === "/" ? "" : selectedFolder.path),
            tr("{0} 首", rows.length),
          ].join(" · ")
        : albumDetailTracks ? albumArtistLabel(albumDetailTracks[0]) : "";
  const canEditAlbum =
    ((tab === "专辑" || tab === "待整理") &&
      activeGroup !== null &&
      !term &&
      rows.length > 0) ||
    (inArtistAlbum &&
      selectedArtistAlbum.tracks.length ===
        filtered.filter((t) => t.group === selectedArtistAlbum.key).length);
  function favorite(id: string) {
    coll.save((c) => {
      const f = c.favorites || [];
      return {
        ...c,
        favorites: f.includes(id) ? f.filter((v) => v !== id) : [...f, id],
      };
    });
  }
  function changeList(fn: (tracks: string[]) => string[]) {
    coll.save((c) => ({
      ...c,
      playlists: (c.playlists || []).map((l) =>
        l.id === group ? { ...l, tracks: fn(l.tracks) } : l,
      ),
    }));
  }
  function edit(items: Track[], album = false) {
    setEditing({ items, album });
    setMenu(null);
    setSaved("");
  }
  function editAlbum(key: string, fallback: Track[]) {
    const albumTracks = songs.filter((t) => t.group === key);
    edit(albumTracks.length > 0 ? albumTracks : fallback, true);
  }
  function albumMenu(key: string, fallback: Track[]): MenuAction[] {
    return [
      {
        label: tr("编辑专辑信息"),
        icon: <Pencil size={15} />,
        onSelect: () => editAlbum(key, fallback),
      },
    ];
  }
  function renameArtist(name: string, fallback: Track[]) {
    const artistTracks = songs.filter(
      (track) => artistKeys(track).includes(name),
    );
    setRenamingArtist({
      artist: name,
      tracks: artistTracks.length > 0 ? artistTracks : fallback,
    });
    setSaved("");
  }
  function artistMenu(name: string, fallback: Track[]): MenuAction[] {
    return [
      {
        label: tr("更换艺术家照片"),
        icon: <ImagePlus size={15} />,
        onSelect: () => setEditingArtistPhoto(name),
      },
      {
        label: tr("重命名"),
        icon: <Pencil size={15} />,
        onSelect: () => renameArtist(name, fallback),
      },
    ];
  }
  function playRow(i: number) {
    const playable = rows.slice(0, i).filter((t) => t && !t.offline).length;
    p.start(
      rows.filter((t): t is Track => !!t && !t.offline),
      playable,
    );
  }
  return (
    <section className="music-library">
      <LibraryHeading
        title={tr("音乐库")}
        description={
          <>
            {tr("{0} 首歌曲 · {1} 个来源", songs.length, sourceCount)}
            {data.scanning && <span role="status">{tr(" · 正在后台扫描")}</span>}
          </>
        }
        sourcesHref="/settings/music"
        reviewCount={pendingReviewCount}
        reviewing={scrapeQueue.data?.summary.running}
        onReview={() => setReviewOpen(true)}
        onRefresh={() => Promise.all([library.refetch(), scrapeQueue.refetch()])}
      />
      {reviewOpen && (
        <MusicScrapeReviewDialog
          close={() => setReviewOpen(false)}
          onEditEntry={(entry) => {
            if (entry.kind === "album" && entry.albumDir) {
              const prefix = entry.albumDir + "/";
              const albumItems = songs.filter(
                (t) =>
                  t.bucket === entry.track.bucket &&
                  t.path.startsWith(prefix),
              );
              setEditing({
                items: albumItems.length > 0 ? albumItems : [entry.track],
                album: true,
              });
              return;
            }
            setEditing({ items: [entry.track], album: false });
          }}
        />
      )}
      <LibraryToolbar
        label={tr("音乐库视图")}
        views={tabs.map((view) => [view, tr(view)])}
        currentView={tab}
        onViewChange={(view) => {
          router.push(musicTabPath(view));
        }}
        search={{
          label: tr("搜索音乐库"),
          placeholder: tr("曲名、艺术家、专辑"),
          value: search,
          onChange: setSearch,
        }}
      >
        {["专辑", "艺术家", "歌曲", "待整理"].includes(tab) && activeGroup === null && (
          <>
            {tab === "艺术家" && !term ? (
              <LibrarySelect label={tr("排序")} sort value={artistSort} onChange={setArtistSort}>
                <option value="name">{tr("艺术家 A–Z")}</option>
                <option value="name_desc">{tr("艺术家 Z–A")}</option>
                <option value="albums_desc">{tr("专辑数（多到少）")}</option>
                <option value="tracks_desc">{tr("曲目数（多到少）")}</option>
              </LibrarySelect>
            ) : tab === "歌曲" || term ? (
              <LibrarySelect label={tr("排序")} sort value={songSort} onChange={setSongSort}>
                <option value="default">{tr("默认（按专辑与曲序）")}</option>
                <option value="title">{tr("曲名 A–Z")}</option>
                <option value="artist">{tr("艺术家 A–Z")}</option>
                <option value="album">{tr("专辑名 A–Z")}</option>
                <option value="year_desc">{tr("年份（新到旧）")}</option>
                <option value="duration_desc">{tr("时长（长到短）")}</option>
              </LibrarySelect>
            ) : (
              <LibrarySelect label={tr("排序")} sort value={albumSort} onChange={setAlbumSort}>
                <option value="title">{tr("专辑名 A–Z")}</option>
                <option value="title_desc">{tr("专辑名 Z–A")}</option>
                <option value="artist">{tr("艺术家 A–Z")}</option>
                <option value="year_desc">{tr("年份（新到旧）")}</option>
                <option value="year_asc">{tr("年份（旧到新）")}</option>
                <option value="tracks_desc">{tr("曲目数（多到少）")}</option>
                <option value="path">{tr("文件夹路径")}</option>
              </LibrarySelect>
            )}
            {availableGenres.length > 0 && (
              <LibrarySelect label={tr("流派")} value={genreFilter} onChange={setGenreFilter}>
                <option value="">{tr("全部流派")}</option>
                {availableGenres.map((g) => (
                  <option key={g} value={g}>{g}</option>
                ))}
              </LibrarySelect>
            )}
            {availableYears.length > 0 && (
              <LibrarySelect label={tr("年份")} value={yearFilter} onChange={setYearFilter}>
                <option value="">{tr("全部年份")}</option>
                {availableYears.map((y) => (
                  <option key={y} value={y}>{y}</option>
                ))}
                <option value="unknown">{tr("未知年份")}</option>
              </LibrarySelect>
            )}
            {availableBuckets.length > 1 && (
              <LibrarySelect label={tr("来源")} value={bucketFilter} onChange={setBucketFilter}>
                <option value="">{tr("全部来源")}</option>
                {availableBuckets.map((b) => (
                  <option key={b} value={b}>{b}</option>
                ))}
              </LibrarySelect>
            )}
            <LibrarySelect label={tr("封面")} value={coverFilter} onChange={setCoverFilter}>
              <option value="">{tr("全部")}</option>
              <option value="has_cover">{tr("有封面")}</option>
              <option value="missing_cover">{tr("无封面")}</option>
            </LibrarySelect>
            {hasFilters && <ResetLibraryFilters onClick={resetFilters} />}
          </>
        )}
      </LibraryToolbar>
      {saved && (
        <p role="status" className="notice">
          {typeof saved === "number" ? tr("已同步 {0} 个文件。", saved) : tr.message(saved)}
        </p>
      )}
      {tab === "艺术家" && !term && (
        <div className="inline-actions" style={{ justifyContent: "space-between", flexWrap: "wrap" }}>
          <label className="metadata-option">
            <input
              type="checkbox"
              checked={showTrackArtists}
              onChange={(e) => {
                navigateWithParams(musicTabPath("艺术家"), {
                  trackArtist: e.target.checked ? "1" : null,
                });
              }}
            />{" "}
            {tr("显示歌曲艺术家")}
          </label>
          <button
            type="button"
            className="btn"
            onClick={() => setMergeOpen(true)}
          >
            <Merge size={15} />
            {tr("合并艺术家")}
          </button>
        </div>
      )}
      {mergeOpen && (
        <ArtistMergeDialog tracks={songs} close={() => setMergeOpen(false)} />
      )}
      {hasPreferences && (
        <label className="metadata-option">
          <input
            type="checkbox"
            checked={original}
            onChange={(e) => {
              navigateWithParams(musicTabPath(tab), {
                original: e.target.checked ? "1" : null,
              });
            }}
          />{" "}
          {tr("仅看文件原始分组和封面")}
        </label>
      )}
      {legacy.length > 0 && (
        <details className="notice">
          <summary>{tr("旧版整理记录（{0} 首）", legacy.length)}</summary>
          <p>{tr("曲库已使用文件信息。旧值仍保留，可逐首核对并选择要写入的字段。")}</p>
          <div className="legacy-edits">
            {legacy.map((t) => (
              <button className="btn" key={t.id} onClick={() => edit([t])}>
                {trackTitle(t, tr)} · {t.bucket}
                {t.path}
              </button>
            ))}
          </div>
        </details>
      )}
      {data.warnings.length > 0 && (
        <details className="notice">
          <summary>{tr("来源提示（{0}）", data.warnings.length)}</summary>
          {data.warnings.map((w, i) => (
            <p key={i}>{tr.warning(w)}</p>
          ))}
        </details>
      )}
      {coll.error && (
        <p className="error-box" role="alert">
          {tr.message(coll.error.message)}
        </p>
      )}
      <header className="collection-heading">
        {albumDetailTracks && (
          <CoverWarm
            track={
              albumDetailTracks.find((t) => t.coverId || t.cover) ||
              albumDetailTracks[0]
            }
          />
        )}
        {activeGroup !== null && !term && !folders && (
          <button
            className="icon-btn"
            aria-label={tr("返回列表")}
            onClick={() => {
              if (selectedArtistAlbum) {
                if (activeGroup) router.push(artistPath(activeGroup));
                return;
              }
              router.push(musicTabPath(tab));
            }}
          >
            <ChevronLeft />
          </button>
        )}
        <div className="collection-title">
          <div className="collection-title-row">
            <h2>{title}</h2>
            {inArtistDetail && activeGroup && activeGroup !== "\0" && !isVariousArtists(activeGroup) && (
              <ActionMenu
                label={tr("操作 ") + title}
                actions={artistMenu(
                  activeGroup,
                  rows.filter((track): track is Track => !!track),
                )}
              />
            )}
          </div>
          {collectionMeta && <small>{collectionMeta}</small>}
          {albumLocation && (
            <small className="collection-location">
              <FolderOpen size={13} />
              <span>{tr("专辑位置")}</span>
              {matchedAlbumBucket ? (
                <Link
                  href={directoryUrl(matchedAlbumBucket.id, albumLocation.dir)}
                  title={albumLocation.label}
                >
                  <code>{albumLocation.label}</code>
                </Link>
              ) : (
                <code title={albumLocation.label}>{albumLocation.label}</code>
              )}
            </small>
          )}
        </div>
        {tab === "歌单" && (
          <button
            className="btn"
            onClick={() => {
              setPlaylistName("");
              setNaming("new");
            }}
          >
            {tr("新建歌单")}
          </button>
        )}
        {list && playlist && (
          <button
            className="btn"
            onClick={() => {
              setPlaylistName(list.name);
              setNaming("rename");
            }}
          >
            {tr("重命名")}
          </button>
        )}
        {canEditAlbum && (
          <button
            className="btn"
            onClick={() =>
              edit(
                rows.filter((t): t is Track => !!t),
                true,
              )
            }
          >
            {tr("编辑专辑信息")}
          </button>
        )}
        {playableTracks.length > 0 && (
          <>
            <button
              className="btn primary"
              onClick={() => p.start(playableTracks, 0, true, "顺序")}
            >
              <Play size={14} />
              {tr("播放全部")}
            </button>
            <button
              className="btn"
              onClick={() => p.shuffle(playableTracks)}
            >
              <Shuffle size={14} />
              {tr("随机播放")}
            </button>
          </>
        )}
      </header>
      <div className={showFolderTree ? "music-folder-browser" : undefined}>
        {showFolderTree && folderTree && (
          <aside className="music-folder-tree" aria-label={tr("文件夹")}>
            <ul className="folder-tree" role="tree">
              {folderTree.roots.map((node) => (
                <FolderBranch
                  key={node.key}
                  node={node}
                  depth={0}
                  selectedKey={activeGroup}
                  expanded={expandedFolders}
                  onToggle={(key, open) =>
                    setExpandedFolders((old) => ({ ...old, [key]: open }))
                  }
                  onSelect={(key) => {
                    setExpandedFolders((old) => ({ ...old, [key]: true }));
                    router.push(folderPath(key));
                  }}
                />
              ))}
            </ul>
          </aside>
        )}
        <div className={showFolderTree ? "music-folder-content" : undefined}>
      {showingGroups && tab === "歌单" ? (
        <div className="album-grid">
          {[
            { id: "favorites", name: tr("我的收藏"), tracks: favorites },
            ...lists,
          ].map((l) => (
            <button
              className="album-card"
              key={l.id}
              onClick={() => router.push(playlistPath(l.id))}
            >
              <div className="album-art">
                {l.id === "favorites" ? <Heart /> : <ListPlus />}
              </div>
              <strong>{l.name}</strong>
              <small>{tr("{0} 首", l.tracks.length)}</small>
            </button>
          ))}
        </div>
      ) : showingGroups && sortedGroups.length > 0 ? (
        <div className="album-grid">
          {sortedGroups.map(([k, items]) => {
            const isArtist = tab === "艺术家" && k !== "\0" && !isVariousArtists(k);
            const mbid = artistMBIDs.get(k);
            const Card = isArtist ? ArtistCard : AlbumCard;
            return (
              <Card
                key={k}
                mbid={mbid}
                cover={items.find((t) => t.coverId || t.cover) || items[0]}
                title={tab === "艺术家" ? artistTitle(k) : groupTitle(items[0])}
                meta={[
                  tab === "专辑"
                    ? [albumArtistLabel(items[0]), groupYear(items)]
                        .filter(Boolean)
                        .join(" · ")
                    : tab === "待整理"
                      ? [
                          items.some((t) => !t.album) &&
                          (items[0].album || albumFolderName(items[0]))
                            ? tr("未归档专辑")
                            : "",
                          items.some((t) => !(t.artist || t.albumArtist))
                            ? tr("未知艺术家")
                            : albumArtistLabel(items[0]),
                        ]
                          .filter(Boolean)
                          .join(" · ")
                      : "",
                  tab === "艺术家"
                    ? tr("{0} 张专辑", new Set(items.map((t) => t.group)).size)
                    : "",
                  tr("{0} 首", items.length),
                ]
                  .filter(Boolean)
                  .join(" · ")}
                onOpen={() => {
                  openGroup(k);
                }}
                menu={
                  tab === "专辑" || tab === "待整理"
                    ? albumMenu(k, items)
                    : tab === "艺术家" && k !== "\0" && !isVariousArtists(k)
                      ? artistMenu(k, items)
                      : undefined
                }
              />
            );
          })}
        </div>
      ) : rows.length > 0 ? (
        <>
          {inArtistDetail && artistAlbums.length > 0 && (
            <section className="artist-section">
              <h3 className="music-section-title">{tr("专辑")}</h3>
              <div className="album-grid">
                {artistAlbums.map((a) => (
                  <AlbumCard
                    key={a.key}
                    cover={a.cover}
                    title={a.title}
                    meta={[albumArtistLabel(a.tracks[0]), tr("{0} 首", a.tracks.length)]
                      .filter(Boolean)
                      .join(" · ")}
                    onOpen={() => openArtistAlbum(a.key)}
                    menu={albumMenu(a.key, a.tracks)}
                  />
                ))}
              </div>
              <h3 className="music-section-title">{tr("歌曲")}</h3>
            </section>
          )}
          <ol className="track-list">
            {rows.map((t, i) => (
              <li key={(t?.id || ids[i]) + ":" + i}>
                {inArtistDetail && t && t.group !== rows[i - 1]?.group ? (
                  <h4 className="album-group-header">
                    <button
                      type="button"
                      onClick={() => openArtistAlbum(t.group)}
                    >
                      {t.album || tr("未归档专辑")}
                    </button>
                    <ActionMenu
                      label={
                        tr("操作 ") + (t.album || tr("未归档专辑"))
                      }
                      actions={albumMenu(t.group, [t])}
                    />
                  </h4>
                ) : null}
                {(((tab === "专辑" || tab === "待整理") &&
                  activeGroup &&
                  !term) ||
                  inArtistAlbum) &&
                t?.disc &&
                t.disc !== rows[i - 1]?.disc ? (
                  <h3 className="disc-header">{tr("第 {0} 张碟", t.disc)}</h3>
                ) : null}
                <div className="music-row">
                  <button
                    className="track-link"
                    disabled={!t || t.offline}
                    onClick={() => playRow(i)}
                  >
                    <span className="track-number">{t?.number || i + 1}</span>
                    <span>
                      <strong>{t ? trackTitle(t, tr) : tr("已失效的曲目")}</strong>
                      <small>
                        {t?.offline
                          ? tr("来源离线")
                          : inArtistDetail
                            ? t?.album || tr("未归档专辑")
                            : tab === "专辑" || tab === "待整理" || inArtistAlbum
                              ? t?.artist || t?.albumArtist || t?.bucket
                              : [t?.artist || t?.albumArtist, t?.album]
                                  .filter(Boolean)
                                  .join(" · ") || t?.bucket}
                      </small>
                    </span>
                  </button>
                {t && (
                  <>
                    <time>{time(t.end - t.start)}</time>
                    <button
                      className="icon-btn"
                      aria-pressed={favorites.includes(t.id)}
                      aria-label={tr("收藏歌曲")}
                      onClick={() => favorite(t.id)}
                    >
                      <Heart
                        size={16}
                        fill={
                          favorites.includes(t.id) ? "currentColor" : "none"
                        }
                      />
                    </button>
                    <button
                      className="icon-btn"
                      aria-label={tr("操作 ") + trackTitle(t, tr)}
                      onClick={() => setMenu(t)}
                    >
                      <MoreHorizontal size={18} />
                    </button>
                  </>
                )}
                {playlist && group === "favorites" && !t && (
                  <button className="btn" onClick={() => favorite(ids[i])}>
                    {tr("移除")}
                  </button>
                )}
                {playlist && list && (
                  <>
                    <button
                      className="icon-btn"
                      disabled={!i}
                      aria-label={tr("歌单上移")}
                      onClick={() =>
                        changeList((old) => {
                          const v = [...old];
                          v.splice(i - 1, 0, ...v.splice(i, 1));
                          return v;
                        })
                      }
                    >
                      <ArrowUp size={14} />
                    </button>
                    <button
                      className="icon-btn"
                      disabled={i === rows.length - 1}
                      aria-label={tr("歌单下移")}
                      onClick={() =>
                        changeList((old) => {
                          const v = [...old];
                          v.splice(i + 1, 0, ...v.splice(i, 1));
                          return v;
                        })
                      }
                    >
                      <ArrowDown size={14} />
                    </button>
                    <button
                      className="btn"
                      onClick={() =>
                        changeList((old) => old.filter((_, j) => j !== i))
                      }
                    >
                      {tr("移除")}
                    </button>
                  </>
                )}
              </div>
            </li>
          ))}
        </ol>
        </>
      ) : (
        <div className="empty">
          <Music2 size={38} />
          <h3>
            {!sourceCount
              ? tr("添加第一个音乐来源")
              : data.scanning && !songs.length
                ? tr("正在扫描音乐，歌曲会陆续显示在这里")
                : tr("暂无符合条件的音乐")}
          </h3>
          {!sourceCount && (
            <Link className="btn primary" href="/settings/music">
              {tr("选择存储桶")}
            </Link>
          )}
        </div>
      )}
        </div>
      </div>
      {naming && (
        <Dialog
          title={naming === "new" ? tr("新建歌单") : tr("重命名歌单")}
          close={() => setNaming(null)}
          busy={coll.busy}
        >
          <form
            className="form"
            onSubmit={(e) => {
              e.preventDefault();
              if (!playlistName.trim()) return;
              const id = playlistId();
              coll.save(
                (c) => ({
                  ...c,
                  playlists:
                    naming === "new"
                      ? [
                          ...(c.playlists || []),
                          { id, name: playlistName.trim(), tracks: [] },
                        ]
                      : c.playlists?.map((l) =>
                          l.id === group
                            ? { ...l, name: playlistName.trim() }
                            : l,
                        ),
                }),
                { onSuccess: () => setNaming(null) },
              );
            }}
          >
            <label>
              {tr("歌单名称")}
              <input
                autoFocus
                required
                value={playlistName}
                onChange={(e) => setPlaylistName(e.target.value)}
              />
            </label>
            <button className="btn primary">{tr("保存")}</button>
          </form>
        </Dialog>
      )}
      {menu && (
        <Dialog title={trackTitle(menu, tr)} busy={coll.busy} close={() => setMenu(null)}>
          <div className="music-menu">
            <button
              className="btn"
              disabled={menu.offline}
              onClick={() => {
                p.enqueue(menu, true);
                setMenu(null);
              }}
            >
              {tr("下一首播放")}
            </button>
            <button
              className="btn"
              disabled={menu.offline}
              onClick={() => {
                p.enqueue(menu);
                setMenu(null);
              }}
            >
              {tr("添加到队尾")}
            </button>
            <button className="btn" onClick={() => edit([menu])}>
              {tr("编辑信息")}
            </button>
            <button
              className="btn"
              onClick={() => {
                setLyricsTrack(menu);
                setMenu(null);
                setSaved("");
              }}
            >
              {tr("获取歌词")}
            </button>
            <label>
              {tr("加入歌单")}
              <select
                value=""
                onChange={(e) => {
                  const id = e.target.value;
                  coll.save(
                    (c) => ({
                      ...c,
                      playlists: c.playlists?.map((l) =>
                        l.id === id
                          ? { ...l, tracks: [...l.tracks, menu.id] }
                          : l,
                      ),
                    }),
                    { onSuccess: () => setMenu(null) },
                  );
                }}
              >
                <option value="">{tr("选择歌单")}</option>
                {lists.map((l) => (
                  <option key={l.id} value={l.id}>
                    {l.name}
                  </option>
                ))}
              </select>
            </label>
          </div>
        </Dialog>
      )}
      {editing && (
        <MetadataEditor
          items={editing.items}
          album={editing.album}
          close={(message, nextGroup) => {
            setEditing(null);
            if (message) {
              setSaved(message);
              if (nextGroup) {
                if (inArtistAlbum && activeGroup)
                  router.replace(artistAlbumPath(activeGroup, nextGroup));
                else if (activeGroup && (tab === "专辑" || tab === "待整理"))
                  router.replace(
                    tab === "待整理" ? reviewPath(nextGroup) : albumPath(nextGroup),
                  );
              }
            }
          }}
        />
      )}
      {renamingArtist && (
        <ArtistRenameDialog
          artist={renamingArtist.artist}
          tracks={renamingArtist.tracks}
          close={(message, nextArtist) => {
            setRenamingArtist(null);
            if (message) {
              setSaved(message);
              if (nextArtist && tab === "艺术家" && activeGroup) {
                router.replace(artistPath(nextArtist));
              }
            }
          }}
        />
      )}
      {editingArtistPhoto && (
        <ArtistPhotoDialog
          artist={editingArtistPhoto}
          close={(message) => {
            setEditingArtistPhoto(null);
            if (message) setSaved(message);
          }}
        />
      )}
      {lyricsTrack && (
        <LyricsDialog
          track={lyricsTrack}
          close={(message) => {
            setLyricsTrack(null);
            if (message) setSaved(message);
          }}
        />
      )}
    </section>
  );
}
