import { pathSegments } from "@/lib/navigation";

export type MusicTab = "专辑" | "艺术家" | "歌曲" | "文件夹" | "歌单" | "待整理";

export type MusicLocation = {
  tab: MusicTab;
  group: string | null;
  artistAlbum: string | null;
};

const tabSegments: Record<MusicTab, string> = {
  专辑: "albums",
  艺术家: "artists",
  歌曲: "songs",
  文件夹: "folders",
  歌单: "playlists",
  待整理: "review",
};

export function parseMusicPath(pathname: string): MusicLocation {
  const parts = pathSegments("/music", pathname);
  if (parts.length === 0) return { tab: "专辑", group: null, artistAlbum: null };
  const [kind, second, third, fourth] = parts;
  if (kind === "albums") {
    return { tab: "专辑", group: second ?? null, artistAlbum: null };
  }
  if (kind === "artists") {
    if (!second) return { tab: "艺术家", group: null, artistAlbum: null };
    return {
      tab: "艺术家",
      group: second,
      artistAlbum: third === "albums" && fourth ? fourth : null,
    };
  }
  if (kind === "songs") return { tab: "歌曲", group: null, artistAlbum: null };
  if (kind === "folders") {
    const group = parts.length > 1 ? parts.slice(1).join("/") : null;
    return { tab: "文件夹", group, artistAlbum: null };
  }
  if (kind === "playlists") {
    return { tab: "歌单", group: second ?? null, artistAlbum: null };
  }
  if (kind === "review") {
    return { tab: "待整理", group: second ?? null, artistAlbum: null };
  }
  return { tab: "专辑", group: null, artistAlbum: null };
}

export function musicTabPath(tab: MusicTab): string {
  return tab === "专辑" ? "/music" : `/music/${tabSegments[tab]}`;
}

export function albumPath(group: string): string {
  return `/music/albums/${encodeURIComponent(group)}`;
}

export function artistPath(artist: string): string {
  return `/music/artists/${encodeURIComponent(artist)}`;
}

export function artistAlbumPath(artist: string, group: string): string {
  return `${artistPath(artist)}/albums/${encodeURIComponent(group)}`;
}

export function folderPath(key: string): string {
  const [bucket, ...rest] = key.split("/");
  const suffix = rest.map((part) => `/${encodeURIComponent(part)}`).join("");
  return `/music/folders/${encodeURIComponent(bucket)}${suffix}`;
}

export function playlistPath(id: string): string {
  return `/music/playlists/${encodeURIComponent(id)}`;
}

export function reviewPath(group: string): string {
  return `/music/review/${encodeURIComponent(group)}`;
}
