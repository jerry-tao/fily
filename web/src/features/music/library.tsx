"use client";
import Image from "next/image";
import Link from "next/link";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  ArrowDown,
  ArrowUp,
  ChevronLeft,
  Disc3,
  FolderCog,
  Folder,
  Heart,
  ListPlus,
  MoreHorizontal,
  Music2,
  Play,
  Search,
} from "lucide-react";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import { usePlayer } from "./player";
import { MetadataEditor } from "./metadata-editor";
import {
  playlistId,
  libraryQuery,
  useCollection,
  coverUrl,
  time,
  tagLabels,
  type TagKey,
  type Track,
} from "./api";

function Artwork({ t }: { t: Track }) {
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
    </div>
  );
}
const tabs = ["专辑", "艺术家", "歌曲", "文件夹", "歌单", "待整理"] as const;
type Tab = (typeof tabs)[number];
export function MusicLibrary() {
  const library = useQuery(libraryQuery);
  const coll = useCollection();
  const p = usePlayer();
  const [tab, setTab] = useState<Tab>("专辑");
  const [group, setGroup] = useState<string | null>(null);
  const [search, setSearch] = useState("");
  const [menu, setMenu] = useState<Track | null>(null);
  const [editing, setEditing] = useState<{
    items: Track[];
    album: boolean;
  } | null>(null);
  const [original, setOriginal] = useState(false);
  const [saved, setSaved] = useState("");
  const [playlistName, setPlaylistName] = useState("");
  const [naming, setNaming] = useState<"new" | "rename" | null>(null);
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
      (Object.keys(tagLabels) as TagKey[]).some(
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
  const keyOf = (t: Track) =>
    tab === "专辑"
      ? t.group
      : tab === "艺术家"
        ? t.artist || "未知艺术家"
        : t.bucket + " · " + (t.path.slice(0, t.path.lastIndexOf("/")) || "/");
  const groupTitle = (t: Track) =>
    tab === "专辑" ? t.album || "未归档专辑" : keyOf(t);
  const term = search.trim().toLocaleLowerCase();
  const filtered = songs.filter((t) =>
    [t.title, t.artist, t.album, t.albumArtist].some((v) =>
      v.toLocaleLowerCase().includes(term),
    ),
  );
  const folders = tab === "文件夹" && !term;
  const prefix = group ? group + "/" : "";
  const childFolders = new Set<string>();
  const direct: Track[] = [];
  if (folders)
    for (const t of songs) {
      const file = t.bucket + t.path;
      if (!file.startsWith(prefix)) continue;
      const rest = file.slice(prefix.length),
        sep = rest.indexOf("/");
      if (sep < 0) direct.push(t);
      else childFolders.add(prefix + rest.slice(0, sep));
    }
  const grouped = !term && ["专辑", "艺术家"].includes(tab);
  const groups = new Map<string, Track[]>();
  if (grouped)
    for (const t of filtered) {
      const k = keyOf(t);
      if (!groups.has(k)) groups.set(k, []);
      groups.get(k)!.push(t);
    }
  const playlist = tab === "歌单" && group !== null && !term;
  const ids = playlist
    ? group === "favorites"
      ? favorites
      : list?.tracks || []
    : [];
  const rows: (Track | undefined)[] = folders
    ? direct
    : playlist
      ? ids.map(find)
      : grouped && group !== null
        ? (groups.get(group) || [])
            .slice()
            .sort(
              (a, b) =>
                a.disc - b.disc ||
                a.number - b.number ||
                a.path.localeCompare(b.path),
            )
        : filtered.filter(
            (t) => tab !== "待整理" || term || !t.album || !t.artist,
          );
  const showingGroups = !term && group === null && (grouped || tab === "歌单");
  const title =
    folders && group
      ? group
      : playlist
        ? list?.name || "我的收藏"
        : group && grouped && rows[0]
          ? groupTitle(rows[0])
          : term
            ? "搜索结果"
            : tab;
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
  function playRow(i: number) {
    const playable = rows.slice(0, i).filter((t) => t && !t.offline).length;
    p.start(
      rows.filter((t): t is Track => !!t && !t.offline),
      playable,
    );
  }
  return (
    <section className="music-library">
      <header className="music-heading">
        <div>
          <h1>音乐库</h1>
          <p>
            {songs.length} 首歌曲 · {sourceCount} 个来源
            {data.scanning && <span role="status"> · 正在后台扫描</span>}
          </p>
        </div>
        <div className="inline-actions">
          <button
            className="btn"
            disabled={library.isFetching}
            onClick={() => library.refetch()}
          >
            刷新
          </button>
          <Link className="btn" href="/settings/music">
            <FolderCog size={17} />
            管理来源
          </Link>
        </div>
      </header>
      <div className="music-toolbar">
        <nav aria-label="音乐库视图">
          {tabs.map((i) => (
            <button
              key={i}
              aria-pressed={tab === i}
              onClick={() => {
                setTab(i);
                setGroup(null);
                setSearch("");
              }}
            >
              {i}
            </button>
          ))}
        </nav>
        <label className="search">
          <Search size={16} />
          <input
            aria-label="搜索音乐库"
            placeholder="曲名、艺术家、专辑"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </label>
      </div>
      {saved && (
        <p role="status" className="notice">
          {saved}
        </p>
      )}
      {hasPreferences && (
        <label className="metadata-option">
          <input
            type="checkbox"
            checked={original}
            onChange={(e) => {
              setOriginal(e.target.checked);
              setGroup(null);
            }}
          />{" "}
          仅看文件原始分组和封面
        </label>
      )}
      {legacy.length > 0 && (
        <details className="notice">
          <summary>旧版整理记录（{legacy.length} 首）</summary>
          <p>曲库已使用文件信息。旧值仍保留，可逐首核对并选择要写入的字段。</p>
          <div className="legacy-edits">
            {legacy.map((t) => (
              <button className="btn" key={t.id} onClick={() => edit([t])}>
                {t.title} · {t.bucket}
                {t.path}
              </button>
            ))}
          </div>
        </details>
      )}
      {data.warnings.length > 0 && (
        <details className="notice">
          <summary>来源提示（{data.warnings.length}）</summary>
          {data.warnings.map((w, i) => (
            <p key={i}>{w}</p>
          ))}
        </details>
      )}
      {coll.error && (
        <p className="error-box" role="alert">
          {coll.error.message}
        </p>
      )}
      <header className="collection-heading">
        {group !== null && !term && (
          <button
            className="icon-btn"
            aria-label="返回列表"
            onClick={() =>
              setGroup(
                folders && group.includes("/")
                  ? group.slice(0, group.lastIndexOf("/"))
                  : null,
              )
            }
          >
            <ChevronLeft />
          </button>
        )}
        <h2>{title}</h2>
        {tab === "歌单" && (
          <button
            className="btn"
            onClick={() => {
              setPlaylistName("");
              setNaming("new");
            }}
          >
            新建歌单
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
            重命名
          </button>
        )}
        {tab === "专辑" && group && !term && rows.length > 0 && (
          <button
            className="btn"
            onClick={() =>
              edit(
                rows.filter((t): t is Track => !!t),
                true,
              )
            }
          >
            整理专辑
          </button>
        )}
        {!showingGroups && rows.some((t) => t && !t.offline) && (
          <button
            className="btn primary"
            onClick={() =>
              p.start(rows.filter((t): t is Track => !!t && !t.offline))
            }
          >
            <Play size={14} />
            播放全部
          </button>
        )}
      </header>
      {folders && childFolders.size > 0 && (
        <div className="music-folder-list">
          {[...childFolders].sort().map((dir) => (
            <button key={dir} className="btn" onClick={() => setGroup(dir)}>
              <Folder size={16} />
              {dir.slice(prefix.length)}
            </button>
          ))}
        </div>
      )}
      {showingGroups && tab === "歌单" ? (
        <div className="album-grid">
          {[
            { id: "favorites", name: "我的收藏", tracks: favorites },
            ...lists,
          ].map((l) => (
            <button
              className="album-card"
              key={l.id}
              onClick={() => setGroup(l.id)}
            >
              <div className="album-art">
                {l.id === "favorites" ? <Heart /> : <ListPlus />}
              </div>
              <strong>{l.name}</strong>
              <small>{l.tracks.length} 首</small>
            </button>
          ))}
        </div>
      ) : showingGroups && groups.size > 0 ? (
        <div className="album-grid">
          {Array.from(groups, ([k, items]) => (
            <button className="album-card" key={k} onClick={() => setGroup(k)}>
              <Artwork
                t={items.find((t) => t.coverId || t.cover) || items[0]}
              />
              <strong>{groupTitle(items[0])}</strong>
              <small>
                {[
                  tab === "专辑" ? items[0].albumArtist : "",
                  items.length + " 首",
                ]
                  .filter(Boolean)
                  .join(" · ")}
              </small>
            </button>
          ))}
        </div>
      ) : rows.length > 0 ? (
        <ol className="track-list">
          {rows.map((t, i) => (
            <li key={(t?.id || ids[i]) + ":" + i}>
              {tab === "专辑" &&
              group &&
              t?.disc &&
              t.disc !== rows[i - 1]?.disc ? (
                <h3 className="disc-header">Disc {t.disc}</h3>
              ) : null}
              <div className="music-row">
                <button
                  className="track-link"
                  disabled={!t || t.offline}
                  onClick={() => playRow(i)}
                >
                  <span className="track-number">{t?.number || i + 1}</span>
                  <span>
                    <strong>{t?.title || "已失效的曲目"}</strong>
                    <small>
                      {t?.offline ? "来源离线" : t?.artist || t?.bucket}
                    </small>
                  </span>
                </button>
                {t && (
                  <>
                    <time>{time(t.end - t.start)}</time>
                    <button
                      className="icon-btn"
                      aria-pressed={favorites.includes(t.id)}
                      aria-label="收藏歌曲"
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
                      aria-label={"操作 " + t.title}
                      onClick={() => setMenu(t)}
                    >
                      <MoreHorizontal size={18} />
                    </button>
                  </>
                )}
                {playlist && group === "favorites" && !t && (
                  <button className="btn" onClick={() => favorite(ids[i])}>
                    移除
                  </button>
                )}
                {playlist && list && (
                  <>
                    <button
                      className="icon-btn"
                      disabled={!i}
                      aria-label="歌单上移"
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
                      aria-label="歌单下移"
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
                      移除
                    </button>
                  </>
                )}
              </div>
            </li>
          ))}
        </ol>
      ) : folders && childFolders.size > 0 ? null : (
        <div className="empty">
          <Music2 size={38} />
          <h3>
            {!sourceCount
              ? "添加第一个音乐来源"
              : data.scanning && !songs.length
                ? "正在扫描音乐，歌曲会陆续显示在这里"
                : "暂无符合条件的音乐"}
          </h3>
          {!sourceCount && (
            <Link className="btn primary" href="/settings/music">
              选择存储桶
            </Link>
          )}
        </div>
      )}
      {naming && (
        <Dialog
          title={naming === "new" ? "新建歌单" : "重命名歌单"}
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
              歌单名称
              <input
                autoFocus
                required
                value={playlistName}
                onChange={(e) => setPlaylistName(e.target.value)}
              />
            </label>
            <button className="btn primary">保存</button>
          </form>
        </Dialog>
      )}
      {menu && (
        <Dialog title={menu.title} busy={coll.busy} close={() => setMenu(null)}>
          <div className="music-menu">
            <button
              className="btn"
              disabled={menu.offline}
              onClick={() => {
                p.enqueue(menu, true);
                setMenu(null);
              }}
            >
              下一首播放
            </button>
            <button
              className="btn"
              disabled={menu.offline}
              onClick={() => {
                p.enqueue(menu);
                setMenu(null);
              }}
            >
              添加到队尾
            </button>
            <button className="btn" onClick={() => edit([menu])}>
              整理曲目信息
            </button>
            <label>
              加入歌单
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
                <option value="">选择歌单</option>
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
          songs={songs}
          close={(message) => {
            setEditing(null);
            if (message) {
              setSaved(message);
              setGroup(null);
            }
          }}
        />
      )}
    </section>
  );
}
