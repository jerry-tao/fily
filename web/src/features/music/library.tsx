"use client";
import { useTranslation } from "@/i18n/provider";
import Image from "next/image";
import Link from "next/link";

import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type ComponentProps,
  type ReactNode,
  type Ref,
} from "react";
import { useRouter } from "next/navigation";
import { useQuery, useQueryClient } from "@tanstack/react-query";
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
  albumsPageQuery,
  artistDetailQuery,
  artistPhotoQuery,
  artistsPageQuery,
  coverUrl,
  fetchTracksPage,
  invalidateMusicQueries,
  isVariousArtists,
  lookupTracksByIds,
  musicFoldersQuery,
  musicScrapeSummaryQuery,
  musicSummaryQuery,
  playlistId,
  time,
  tracksPageQuery,
  trackTitle,
  useCollection,
  type AlbumCard as AlbumCardData,
  type FolderEntry,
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

const PAGE_SIZE = 60;

function coverUrlFromId(fileId?: number, hasCover?: boolean) {
  if (!hasCover || !fileId) return undefined;
  return "/api/music/cover?id=" + fileId;
}

function Artwork({ url, children }: { url?: string; children?: ReactNode }) {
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
  coverSrc,
  title,
  meta,
  onOpen,
  menu,
  cardRef,
  artwork,
  credit,
}: {
  coverSrc?: string;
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
        <Artwork url={coverSrc}>{artwork}</Artwork>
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

function ArtistCard({
  mbid,
  ...card
}: ComponentProps<typeof AlbumCard> & { mbid?: string }) {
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

  const photoVisible =
    !!photo && photo.url === loadedPhoto && photo.url !== failedPhoto;
  return (
    <AlbumCard
      {...card}
      cardRef={ref}
      artwork={
        photo &&
        photo.url !== failedPhoto && (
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
        )
      }
      credit={
        photoVisible &&
        photo.sourceUrl && (
          <div className="artist-card-credit">
            <a
              href={photo.sourceUrl}
              target="_blank"
              rel="noreferrer"
              title={photo.credit}
            >
              {photo.credit || tr("来源")}
            </a>
            {photo.licenseUrl && (
              <a
                className="artist-card-license"
                href={photo.licenseUrl}
                target="_blank"
                rel="noreferrer"
              >
                {tr("许可")}
              </a>
            )}
          </div>
        )
      }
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
  total: number;
};

function folderNodeKey(bucket: string, dir: string) {
  return bucket + (dir === "/" ? "" : dir);
}

function buildFolderTree(entries: FolderEntry[]) {
  const roots = new Map<string, FolderNode>();
  for (const entry of entries) {
    if (!entry.bucket) continue;
    let root = roots.get(entry.bucket);
    if (!root) {
      root = {
        key: entry.bucket,
        bucket: entry.bucket,
        path: "/",
        name: entry.bucket,
        children: new Map(),
        total: 0,
      };
      roots.set(entry.bucket, root);
    }
    root.total += entry.trackCount;
    const parts = entry.dir.split("/").filter(Boolean);
    let node = root;
    let dir = "";
    for (const part of parts) {
      dir += "/" + part;
      let child = node.children.get(part);
      if (!child) {
        child = {
          key: folderNodeKey(entry.bucket, dir),
          bucket: entry.bucket,
          path: dir,
          name: part,
          children: new Map(),
          total: 0,
        };
        node.children.set(part, child);
      }
      node = child;
      node.total += entry.trackCount;
    }
  }
  const byKey = new Map<string, FolderNode>();
  const sort = (node: FolderNode) => {
    byKey.set(node.key, node);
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

export function MusicLibrary() {
  const pathname = useBrowserPathname();
  if (!pathname) return <Loading />;
  return <MusicLibraryView key={pathname} route={parseMusicPath(pathname)} />;
}

function MusicLibraryView({ route }: { route: MusicLocation }) {
  const tr = useTranslation();
  const router = useRouter();
  const client = useQueryClient();
  const { params, pathname, setParams } = useUrlParams();

  const summary = useQuery(musicSummaryQuery);
  const scrapeQueue = useQuery(musicScrapeSummaryQuery);
  const buckets = useQuery({ ...bucketsQuery, enabled: summary.isSuccess });

  const [reviewOpen, setReviewOpen] = useState(false);
  const [mergeOpen, setMergeOpen] = useState(false);
  const [queueBusy, setQueueBusy] = useState(false);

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
  const original = params.get("original") === "1";
  const search = params.get("q") ?? "";
  const term = search.trim();
  const pageNumber = Math.max(1, Number(params.get("page")) || 1);
  const offset = (pageNumber - 1) * PAGE_SIZE;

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
  const artistSort: ArtistSort = [
    "name",
    "name_desc",
    "albums_desc",
    "tracks_desc",
  ].includes(artistSortParam)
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
  const coverFilter: CoverFilter = ["missing_cover", "has_cover"].includes(
    coverParam,
  )
    ? (coverParam as CoverFilter)
    : "";

  const [menu, setMenu] = useState<Track | null>(null);
  const [editing, setEditing] = useState<{
    items: Track[];
    album: boolean;
  } | null>(null);
  const [lyricsTrack, setLyricsTrack] = useState<Track | null>(null);
  const [saved, setSaved] = useState<string | number>("");
  const [playlistName, setPlaylistName] = useState("");
  const [naming, setNaming] = useState<"new" | "rename" | null>(null);
  const [renamingArtist, setRenamingArtist] = useState<{
    artist: string;
    albumCount?: number;
    trackCount?: number;
  } | null>(null);
  const [editingArtistPhoto, setEditingArtistPhoto] = useState<string | null>(
    null,
  );
  const [expandedFolders, setExpandedFolders] = useState<
    Record<string, boolean>
  >({});

  const setSearch = (value: string) =>
    setParams({ q: value || null, page: null });
  const setAlbumSort = (value: AlbumSort) =>
    setParams({ albumSort: value === "title" ? null : value, page: null });
  const setArtistSort = (value: ArtistSort) =>
    setParams({ artistSort: value === "name" ? null : value, page: null });
  const setSongSort = (value: SongSort) =>
    setParams({ songSort: value === "default" ? null : value, page: null });
  const setGenreFilter = (value: string) =>
    setParams({ genre: value || null, page: null });
  const setYearFilter = (value: string) =>
    setParams({ year: value || null, page: null });
  const setBucketFilter = (value: string) =>
    setParams({ bucket: value || null, page: null });
  const setCoverFilter = (value: CoverFilter) =>
    setParams({ cover: value || null, page: null });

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

  // Determine which view mode is active
  const isFolders = tab === "文件夹" && !term;
  const isPlaylistRoot = tab === "歌单" && group === null && !term;
  const isPlaylistDetail = tab === "歌单" && group !== null && !term;
  const isAlbumsList =
    !term && group === null && (tab === "专辑" || tab === "待整理");
  const isAlbumDetail =
    !term && group !== null && (tab === "专辑" || tab === "待整理");
  const isArtistsList = !term && group === null && tab === "艺术家";
  const isArtistDetailView = !term && group !== null && tab === "艺术家";
  const isSongsList = tab === "歌曲" || !!term;

  const ready = summary.isSuccess && !legacyMusicUrl;

  // Paginated Albums / Review query
  const albumsQuery = useQuery({
    ...albumsPageQuery({
      sort: albumSort,
      genre: genreFilter,
      year: yearFilter,
      bucket: bucketFilter,
      cover: coverFilter,
      review: tab === "待整理",
      original,
      limit: PAGE_SIZE,
      offset,
    }),
    enabled: ready && isAlbumsList,
  });

  // Paginated Artists query
  const artistsQuery = useQuery({
    ...artistsPageQuery({
      sort: artistSort,
      genre: genreFilter,
      year: yearFilter,
      bucket: bucketFilter,
      cover: coverFilter,
      trackArtist: showTrackArtists,
      original,
      limit: PAGE_SIZE,
      offset,
    }),
    enabled: ready && isArtistsList,
  });

  // Artist detail query
  const artistDetail = useQuery({
    ...artistDetailQuery(group ?? "", {
      genre: genreFilter,
      year: yearFilter,
      bucket: bucketFilter,
      cover: coverFilter,
      trackArtist: showTrackArtists,
      original,
    }),
    enabled: ready && isArtistDetailView && group !== null,
  });

  // Folders tree query
  const foldersQuery = useQuery({
    ...musicFoldersQuery,
    enabled: ready && isFolders,
  });

  const folderTree = useMemo(
    () =>
      isFolders && foldersQuery.data
        ? buildFolderTree(foldersQuery.data.items)
        : null,
    [isFolders, foldersQuery.data],
  );

  const activeFolderKey =
    isFolders && folderTree
      ? group !== null && folderTree.byKey.has(group)
        ? group
        : (folderTree.roots[0]?.key ?? null)
      : null;

  // Paginated Tracks query (Songs, Search, Album Detail, Folder Detail)
  const tracksQuery = useQuery({
    ...tracksPageQuery(
      isAlbumDetail
        ? { group: group ?? "", limit: 500, offset: 0 }
        : isFolders
          ? { dir: activeFolderKey ?? "", sort: "path", limit: PAGE_SIZE, offset }
          : {
              q: term,
              sort: songSort,
              genre: genreFilter,
              year: yearFilter,
              bucket: bucketFilter,
              cover: coverFilter,
              original,
              limit: PAGE_SIZE,
              offset,
            },
    ),
    enabled:
      ready &&
      (isSongsList || isAlbumDetail || (isFolders && !!activeFolderKey)),
  });

  // Playlist tracks lookup
  const lists = coll.data.playlists || [];
  const favorites = useMemo(
    () => coll.data.favorites ?? [],
    [coll.data.favorites],
  );
  const list = lists.find((l) => l.id === group);
  const playlistIds = useMemo(
    () =>
      isPlaylistDetail
        ? group === "favorites"
          ? favorites
          : list?.tracks || []
        : [],
    [isPlaylistDetail, group, favorites, list],
  );
  const uniquePlaylistIds = useMemo(
    () => [...new Set(playlistIds)],
    [playlistIds],
  );
  const playlistTracksQuery = useQuery({
    queryKey: ["music", "playlist-tracks", uniquePlaylistIds],
    queryFn: ({ signal }) => lookupTracksByIds(uniquePlaylistIds, signal),
    enabled: ready && isPlaylistDetail && uniquePlaylistIds.length > 0,
    staleTime: 10_000,
  });

  function navigateWithParams(
    targetPath: string,
    changes: Record<string, string | null>,
  ) {
    const next = new URLSearchParams(params.toString());
    for (const [key, value] of Object.entries(changes)) {
      if (value === null) next.delete(key);
      else next.set(key, value);
    }
    const query = next.toString();
    router.push(targetPath + (query ? "?" + query : ""));
  }

  function openGroup(key: string) {
    if (tab === "专辑") router.push(albumPath(key));
    else if (tab === "待整理") router.push(reviewPath(key));
    else if (tab === "艺术家") router.push(artistPath(key));
    else if (tab === "歌单") router.push(playlistPath(key));
    else if (tab === "文件夹") router.push(folderPath(key));
  }

  function openArtistAlbum(key: string) {
    if (group) router.push(artistAlbumPath(group, key));
  }

  if (legacyMusicUrl) return <Loading />;
  if (summary.isPending) return <Loading />;
  if (summary.isError)
    return <QueryError error={summary.error} retry={summary.refetch} />;

  const data = summary.data;
  const sourceCount = new Set(data.sources.map((source) => source.bucketId))
    .size;
  const availableGenres = data.genres ?? [];
  const availableYears = data.years ?? [];
  const availableBuckets = data.buckets ?? [];
  const hasFilters = Boolean(
    genreFilter || yearFilter || bucketFilter || coverFilter,
  );
  const resetFilters = () => {
    setParams({
      genre: null,
      year: null,
      bucket: null,
      cover: null,
      page: null,
    });
  };

  const artistTitle = (key: string) =>
    key === "\0"
      ? tr("未知艺术家")
      : isVariousArtists(key)
        ? tr("多位艺术家")
        : key;

  const formatAlbumArtist = (artist: string) =>
    !artist ? "" : isVariousArtists(artist) ? tr("多位艺术家") : artist;

  // Resolve artist detail state
  const artistAlbums = artistDetail.data?.albums ?? [];
  const artistTracks = artistDetail.data?.tracks ?? [];
  const selectedArtistAlbum =
    artistAlbum !== null
      ? artistAlbums.find((a) => a.group === artistAlbum)
      : undefined;
  const inArtistDetail = isArtistDetailView && !selectedArtistAlbum;
  const inArtistAlbum = isArtistDetailView && !!selectedArtistAlbum;
  const selectedArtistAlbumTracks = selectedArtistAlbum
    ? artistTracks.filter((t) => t.group === selectedArtistAlbum.group)
    : [];

  // Playlist row resolution
  const playlistById = new Map(
    (playlistTracksQuery.data?.tracks ?? []).map((t) => [t.id, t]),
  );
  const findPlaylistTrack = (id: string) => {
    const snapshot = coll.data.snapshots?.[id];
    return (
      playlistById.get(id) ||
      (snapshot && !coll.missing.includes(snapshot.fileId)
        ? snapshot
        : undefined)
    );
  };

  // Current view's track rows (for detail/songs/folders/playlist views)
  const rows: (Track | undefined)[] = isPlaylistDetail
    ? playlistIds.map(findPlaylistTrack)
    : inArtistAlbum
      ? selectedArtistAlbumTracks
      : inArtistDetail
        ? artistTracks
        : isSongsList || isAlbumDetail || isFolders
          ? (tracksQuery.data?.items ?? [])
          : [];

  const albumDetailTracks: Track[] | null = inArtistAlbum
    ? selectedArtistAlbumTracks
    : isAlbumDetail && rows.length > 0
      ? rows.filter((t): t is Track => !!t)
      : null;

  const albumLocation = albumDetailTracks
    ? albumLocationOf(albumDetailTracks)
    : undefined;
  const matchedAlbumBucket = albumLocation
    ? buckets.data?.find((bucket) => bucket.name === albumLocation.bucket)
    : undefined;

  const selectedFolder =
    isFolders && activeFolderKey
      ? folderTree?.byKey.get(activeFolderKey)
      : undefined;
  const showFolderTree =
    isFolders && !!folderTree && folderTree.roots.length > 0;

  // Pagination state for the active view
  const activePageMeta = isAlbumsList
    ? albumsQuery.data
    : isArtistsList
      ? artistsQuery.data
      : isSongsList || isFolders
        ? tracksQuery.data
        : undefined;
  const totalPages = activePageMeta
    ? Math.max(1, Math.ceil(activePageMeta.total / PAGE_SIZE))
    : 1;
  const showPagination =
    !!activePageMeta && (pageNumber > 1 || activePageMeta.more);

  // Active view loading / error
  const viewLoading =
    (isAlbumsList && albumsQuery.isPending) ||
    (isArtistsList && artistsQuery.isPending) ||
    (isArtistDetailView && artistDetail.isPending) ||
    (isFolders && (foldersQuery.isPending || (!!activeFolderKey && tracksQuery.isPending))) ||
    ((isSongsList || isAlbumDetail) && tracksQuery.isPending) ||
    (isPlaylistDetail && uniquePlaylistIds.length > 0 && playlistTracksQuery.isPending);

  const viewError =
    (isAlbumsList && albumsQuery.error) ||
    (isArtistsList && artistsQuery.error) ||
    (isArtistDetailView && artistDetail.error) ||
    (isFolders && (foldersQuery.error || tracksQuery.error)) ||
    ((isSongsList || isAlbumDetail) && tracksQuery.error) ||
    (isPlaylistDetail && playlistTracksQuery.error) ||
    null;

  // Title & meta
  const title = inArtistAlbum
    ? selectedArtistAlbum.album || tr("未归档专辑")
    : selectedFolder
      ? selectedFolder.name
      : isFolders && activeFolderKey
        ? activeFolderKey
        : isPlaylistDetail
          ? list?.name || tr("我的收藏")
          : isArtistDetailView
            ? artistTitle(artistDetail.data?.name ?? group ?? "\0")
            : isAlbumDetail && albumDetailTracks?.[0]
              ? albumDetailTracks[0].album || tr("未归档专辑")
              : term
                ? tr("搜索结果")
                : tr(tab);

  const collectionMeta = inArtistAlbum
    ? [
        formatAlbumArtist(selectedArtistAlbum.artist) ||
          artistTitle(artistDetail.data?.name ?? group ?? "\0"),
        tr("{0} 首", selectedArtistAlbumTracks.length),
      ]
        .filter(Boolean)
        .join(" · ")
    : inArtistDetail && artistAlbums.length > 0
      ? [
          tr("{0} 张专辑", artistAlbums.length),
          tr("{0} 首", artistTracks.length),
        ].join(" · ")
      : selectedFolder
        ? [
            selectedFolder.bucket +
              (selectedFolder.path === "/" ? "" : selectedFolder.path),
            tr("{0} 首", selectedFolder.total),
          ].join(" · ")
        : albumDetailTracks?.[0]
          ? albumDetailTracks[0].albumArtist || albumDetailTracks[0].artist
          : "";

  const canEditAlbum =
    (isAlbumDetail && rows.length > 0) ||
    (inArtistAlbum && selectedArtistAlbumTracks.length > 0);

  const directPlayableTracks = rows.filter(
    (t): t is Track => !!t && !t.offline,
  );
  const canPlayCollection =
    directPlayableTracks.length > 0 ||
    (isAlbumsList && (albumsQuery.data?.total ?? 0) > 0) ||
    (isArtistsList && (artistsQuery.data?.total ?? 0) > 0);

  async function startCollectionPlayback(shuffle: boolean) {
    if (isAlbumDetail || isArtistDetailView || isPlaylistDetail) {
      if (!directPlayableTracks.length) return;
      if (shuffle) p.shuffle(directPlayableTracks);
      else p.start(directPlayableTracks, 0, true, "顺序");
      return;
    }
    setQueueBusy(true);
    try {
      const page = await fetchTracksPage({
        q: term || undefined,
        genre: genreFilter || undefined,
        year: yearFilter || undefined,
        bucket: isFolders ? undefined : bucketFilter || undefined,
        cover: coverFilter || undefined,
        dir: isFolders ? (activeFolderKey ?? undefined) : undefined,
        review: tab === "待整理" || undefined,
        original: original || undefined,
        sort: shuffle ? "random" : isFolders ? "path" : songSort,
        limit: 200,
        offset: 0,
      });
      const playable = page.items.filter((t) => !t.offline);
      if (!playable.length) return;
      if (shuffle) p.shuffle(playable);
      else p.start(playable, 0, true, "顺序");
    } finally {
      setQueueBusy(false);
    }
  }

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

  async function editAlbumByKey(key: string) {
    const page = await fetchTracksPage({ group: key, limit: 500, offset: 0 });
    if (page.items.length > 0) edit(page.items, true);
  }

  function albumMenu(key: string): MenuAction[] {
    return [
      {
        label: tr("编辑专辑信息"),
        icon: <Pencil size={15} />,
        onSelect: () => void editAlbumByKey(key),
      },
    ];
  }

  function artistMenu(
    name: string,
    albumCount?: number,
    trackCount?: number,
  ): MenuAction[] {
    return [
      {
        label: tr("更换艺术家照片"),
        icon: <ImagePlus size={15} />,
        onSelect: () => setEditingArtistPhoto(name),
      },
      {
        label: tr("重命名"),
        icon: <Pencil size={15} />,
        onSelect: () => {
          setRenamingArtist({ artist: name, albumCount, trackCount });
          setSaved("");
        },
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

  function renderAlbumMeta(item: AlbumCardData) {
    if (tab === "待整理") {
      return [
        item.hasMissingAlbum && item.title ? tr("未归档专辑") : "",
        item.hasMissingArtist
          ? tr("未知艺术家")
          : formatAlbumArtist(item.artist),
        tr("{0} 首", item.trackCount),
      ]
        .filter(Boolean)
        .join(" · ");
    }
    return [
      formatAlbumArtist(item.artist),
      item.year,
      tr("{0} 首", item.trackCount),
    ]
      .filter(Boolean)
      .join(" · ");
  }

  return (
    <section className="music-library">
      <LibraryHeading
        title={tr("音乐库")}
        description={
          <>
            {tr("{0} 首歌曲 · {1} 个来源", data.totalTracks, sourceCount)}
            {data.scanning && (
              <span role="status">{tr(" · 正在后台扫描")}</span>
            )}
          </>
        }
        sourcesHref="/settings/music"
        reviewCount={pendingReviewCount}
        reviewing={scrapeQueue.data?.summary.running}
        onReview={() => setReviewOpen(true)}
        onRefresh={() =>
          Promise.all([invalidateMusicQueries(client), scrapeQueue.refetch()])
        }
      />

      {reviewOpen && (
        <MusicScrapeReviewDialog
          close={() => setReviewOpen(false)}
          onEditEntry={(entry) => {
            if (entry.kind === "album" && entry.albumDir) {
              const dirKey =
                entry.track.bucket +
                (entry.albumDir.startsWith("/")
                  ? entry.albumDir
                  : "/" + entry.albumDir);
              void fetchTracksPage({ dir: dirKey, limit: 500, offset: 0 }).then(
                (page) => {
                  setEditing({
                    items: page.items.length > 0 ? page.items : [entry.track],
                    album: true,
                  });
                },
              );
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
        {["专辑", "艺术家", "歌曲", "待整理"].includes(tab) &&
          group === null && (
            <>
              {tab === "艺术家" && !term ? (
                <LibrarySelect
                  label={tr("排序")}
                  sort
                  value={artistSort}
                  onChange={setArtistSort}
                >
                  <option value="name">{tr("艺术家 A–Z")}</option>
                  <option value="name_desc">{tr("艺术家 Z–A")}</option>
                  <option value="albums_desc">{tr("专辑数（多到少）")}</option>
                  <option value="tracks_desc">{tr("曲目数（多到少）")}</option>
                </LibrarySelect>
              ) : tab === "歌曲" || term ? (
                <LibrarySelect
                  label={tr("排序")}
                  sort
                  value={songSort}
                  onChange={setSongSort}
                >
                  <option value="default">{tr("默认（按专辑与曲序）")}</option>
                  <option value="title">{tr("曲名 A–Z")}</option>
                  <option value="artist">{tr("艺术家 A–Z")}</option>
                  <option value="album">{tr("专辑名 A–Z")}</option>
                  <option value="year_desc">{tr("年份（新到旧）")}</option>
                  <option value="duration_desc">{tr("时长（长到短）")}</option>
                </LibrarySelect>
              ) : (
                <LibrarySelect
                  label={tr("排序")}
                  sort
                  value={albumSort}
                  onChange={setAlbumSort}
                >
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
                <LibrarySelect
                  label={tr("流派")}
                  value={genreFilter}
                  onChange={setGenreFilter}
                >
                  <option value="">{tr("全部流派")}</option>
                  {availableGenres.map((g) => (
                    <option key={g} value={g}>
                      {g}
                    </option>
                  ))}
                </LibrarySelect>
              )}
              {availableYears.length > 0 && (
                <LibrarySelect
                  label={tr("年份")}
                  value={yearFilter}
                  onChange={setYearFilter}
                >
                  <option value="">{tr("全部年份")}</option>
                  {availableYears.map((y) => (
                    <option key={y} value={y}>
                      {y}
                    </option>
                  ))}
                  <option value="unknown">{tr("未知年份")}</option>
                </LibrarySelect>
              )}
              {availableBuckets.length > 1 && (
                <LibrarySelect
                  label={tr("来源")}
                  value={bucketFilter}
                  onChange={setBucketFilter}
                >
                  <option value="">{tr("全部来源")}</option>
                  {availableBuckets.map((b) => (
                    <option key={b} value={b}>
                      {b}
                    </option>
                  ))}
                </LibrarySelect>
              )}
              <LibrarySelect
                label={tr("封面")}
                value={coverFilter}
                onChange={setCoverFilter}
              >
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
          {typeof saved === "number"
            ? tr("已同步 {0} 个文件。", saved)
            : tr.message(saved)}
        </p>
      )}

      {tab === "艺术家" && !term && (
        <div
          className="inline-actions"
          style={{ justifyContent: "space-between", flexWrap: "wrap" }}
        >
          <label className="metadata-option">
            <input
              type="checkbox"
              checked={showTrackArtists}
              onChange={(e) => {
                navigateWithParams(musicTabPath("艺术家"), {
                  trackArtist: e.target.checked ? "1" : null,
                  page: null,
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

      {mergeOpen && <ArtistMergeDialog close={() => setMergeOpen(false)} />}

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
        {group !== null && !term && !isFolders && (
          <button
            className="icon-btn"
            aria-label={tr("返回列表")}
            onClick={() => {
              if (selectedArtistAlbum) {
                if (group) router.push(artistPath(group));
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
            {inArtistDetail &&
              group &&
              group !== "\0" &&
              !isVariousArtists(group) && (
                <ActionMenu
                  label={tr("操作 ") + title}
                  actions={artistMenu(
                    artistDetail.data?.name ?? group,
                    artistAlbums.length,
                    artistTracks.length,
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
        {list && isPlaylistDetail && (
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
        {canPlayCollection && (
          <>
            <button
              className="btn primary"
              disabled={queueBusy}
              onClick={() => void startCollectionPlayback(false)}
            >
              <Play size={14} />
              {tr("播放全部")}
            </button>
            <button
              className="btn"
              disabled={queueBusy}
              onClick={() => void startCollectionPlayback(true)}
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
                  selectedKey={activeFolderKey}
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
          {viewError ? (
            <QueryError
              error={viewError}
              retry={() => void invalidateMusicQueries(client)}
            />
          ) : viewLoading ? (
            <Loading />
          ) : isPlaylistRoot ? (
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
          ) : isAlbumsList && (albumsQuery.data?.items.length ?? 0) > 0 ? (
            <div className="album-grid">
              {albumsQuery.data!.items.map((item) => (
                <AlbumCard
                  key={item.group}
                  coverSrc={coverUrlFromId(item.coverFileId, item.hasCover)}
                  title={item.title || tr("未归档专辑")}
                  meta={renderAlbumMeta(item)}
                  onOpen={() => openGroup(item.group)}
                  menu={albumMenu(item.group)}
                />
              ))}
            </div>
          ) : isArtistsList && (artistsQuery.data?.items.length ?? 0) > 0 ? (
            <div className="album-grid">
              {artistsQuery.data!.items.map((item) => {
                const isNamedArtist =
                  item.key !== "\0" && !isVariousArtists(item.key);
                const Card = isNamedArtist ? ArtistCard : AlbumCard;
                return (
                  <Card
                    key={item.key}
                    mbid={item.mbid}
                    coverSrc={coverUrlFromId(item.coverFileId, item.hasCover)}
                    title={artistTitle(item.key)}
                    meta={[
                      tr("{0} 张专辑", item.albumCount),
                      tr("{0} 首", item.trackCount),
                    ].join(" · ")}
                    onOpen={() => openGroup(item.key)}
                    menu={
                      isNamedArtist
                        ? artistMenu(item.name, item.albumCount, item.trackCount)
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
                        key={a.group}
                        coverSrc={coverUrlFromId(a.coverFileId, a.hasCover)}
                        title={a.album || tr("未归档专辑")}
                        meta={[
                          formatAlbumArtist(a.artist),
                          tr("{0} 首", a.trackCount),
                        ]
                          .filter(Boolean)
                          .join(" · ")}
                        onOpen={() => openArtistAlbum(a.group)}
                        menu={albumMenu(a.group)}
                      />
                    ))}
                  </div>
                  <h3 className="music-section-title">{tr("歌曲")}</h3>
                </section>
              )}
              <ol className="track-list">
                {rows.map((t, i) => (
                  <li key={(t?.id || playlistIds[i]) + ":" + i}>
                    {inArtistDetail && t && t.group !== rows[i - 1]?.group ? (
                      <h4 className="album-group-header">
                        <button
                          type="button"
                          onClick={() => openArtistAlbum(t.group)}
                        >
                          {t.album || tr("未归档专辑")}
                        </button>
                        <ActionMenu
                          label={tr("操作 ") + (t.album || tr("未归档专辑"))}
                          actions={albumMenu(t.group)}
                        />
                      </h4>
                    ) : null}
                    {(isAlbumDetail || inArtistAlbum) &&
                    t?.disc &&
                    t.disc !== rows[i - 1]?.disc ? (
                      <h3 className="disc-header">
                        {tr("第 {0} 张碟", t.disc)}
                      </h3>
                    ) : null}
                    <div className="music-row">
                      <button
                        className="track-link"
                        disabled={!t || t.offline}
                        onClick={() => playRow(i)}
                      >
                        <span className="track-number">
                          {t?.number || offset + i + 1}
                        </span>
                        <span>
                          <strong>
                            {t ? trackTitle(t, tr) : tr("已失效的曲目")}
                          </strong>
                          <small>
                            {t?.offline
                              ? tr("来源离线")
                              : inArtistDetail
                                ? t?.album || tr("未归档专辑")
                                : isAlbumDetail || inArtistAlbum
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
                                favorites.includes(t.id)
                                  ? "currentColor"
                                  : "none"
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
                      {isPlaylistDetail && group === "favorites" && !t && (
                        <button
                          className="btn"
                          onClick={() => favorite(playlistIds[i])}
                        >
                          {tr("移除")}
                        </button>
                      )}
                      {isPlaylistDetail && list && (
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
                  : data.scanning && !data.totalTracks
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

          {showPagination && (
            <div className="actions media-pages">
              <button
                className="btn"
                disabled={pageNumber <= 1}
                onClick={() =>
                  setParams(
                    {
                      page: pageNumber - 1 > 1 ? String(pageNumber - 1) : null,
                    },
                    { push: true },
                  )
                }
              >
                {tr("上一页")}
              </button>
              <span>
                {tr("第 {0} 页", pageNumber)} / {totalPages}
              </span>
              <button
                className="btn"
                disabled={!activePageMeta?.more}
                onClick={() =>
                  setParams({ page: String(pageNumber + 1) }, { push: true })
                }
              >
                {tr("下一页")}
              </button>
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
        <Dialog
          title={trackTitle(menu, tr)}
          busy={coll.busy}
          close={() => setMenu(null)}
        >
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
                if (inArtistAlbum && group)
                  router.replace(artistAlbumPath(group, nextGroup));
                else if (group && (tab === "专辑" || tab === "待整理"))
                  router.replace(
                    tab === "待整理"
                      ? reviewPath(nextGroup)
                      : albumPath(nextGroup),
                  );
              }
            }
          }}
        />
      )}

      {renamingArtist && (
        <ArtistRenameDialog
          artist={renamingArtist.artist}
          albumCount={renamingArtist.albumCount}
          trackCount={renamingArtist.trackCount}
          close={(message, nextArtist) => {
            setRenamingArtist(null);
            if (message) {
              setSaved(message);
              if (nextArtist && tab === "艺术家" && group) {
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
