"use client";
import Image from "next/image";

import { useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  ArrowDown,
  ArrowUp,
  ChevronLeft,
  Disc3,
  FolderPlus,
  Folder,
  Heart,
  ListPlus,
  MoreHorizontal,
  Music2,
  Play,
  Search,
} from "lucide-react";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import { bucketsQuery } from "@/features/buckets/api";
import { request, jsonBody } from "@/lib/api-client";
import { usePlayer } from "./player";
import {
  playlistId,
  libraryQuery,
  useCollection,
  coverUrl,
  time,
  type Edit,
  type Library,
  type Source,
  type Track,
} from "./api";

function Sources({ data, close }: { data: Library; close: () => void }) {
  const client = useQueryClient();
  const buckets = useQuery(bucketsQuery);
  const [id, setId] = useState(0);
  const [path, setPath] = useState("/");
  const save = useMutation({
    mutationFn: ({ s, enabled }: { s: Source; enabled: boolean }) =>
      request("/api/music/source", jsonBody("POST", { ...s, enabled })),
    onSuccess: () =>
      client.invalidateQueries({ queryKey: libraryQuery.queryKey }),
  });
  return (
    <Dialog title="音乐来源" close={close} busy={save.isPending}>
      <form
        className="form"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate({
            s: {
              bucketId: id || buckets.data?.[0]?.id || 0,
              path: path.trim() || "/",
            },
            enabled: true,
          });
        }}
      >
        <label>
          存储桶
          <select
            value={id || buckets.data?.[0]?.id || 0}
            onChange={(e) => setId(Number(e.target.value))}
          >
            {buckets.data?.map((b) => (
              <option key={b.id} value={b.id}>
                {b.name}
              </option>
            ))}
          </select>
        </label>
        <label>
          桶内目录
          <input
            required
            value={path}
            onChange={(e) => setPath(e.target.value)}
            placeholder="/Music"
          />
        </label>
        <button
          className="btn primary"
          disabled={!buckets.data?.length || save.isPending}
        >
          添加来源
        </button>
      </form>
      {data.sources.map((s) => (
        <div className="music-row" key={s.bucketId + s.path}>
          <strong>
            {buckets.data?.find((b) => b.id === s.bucketId)?.name} · {s.path}
          </strong>
          <button
            className="btn"
            disabled={save.isPending}
            onClick={() => save.mutate({ s, enabled: false })}
          >
            移除来源
          </button>
        </div>
      ))}
      {(save.error || buckets.error) && (
        <p role="alert">{(save.error || buckets.error)?.message}</p>
      )}
    </Dialog>
  );
}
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
  const [sources, setSources] = useState(false);
  const [menu, setMenu] = useState<Track | null>(null);
  const [editing, setEditing] = useState<Track[] | null>(null);
  const [draft, setDraft] = useState<Edit>({});
  const [playlistName, setPlaylistName] = useState("");
  const [naming, setNaming] = useState<"new" | "rename" | null>(null);
  if (library.isPending) return <Loading />;
  if (library.isError)
    return <QueryError error={library.error} retry={library.refetch} />;
  const data = library.data;
  const songs = data.tracks.map((t) => ({ ...t, ...coll.data.edits?.[t.id] }));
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
  function edit(items: Track[]) {
    setEditing(items);
    setMenu(null);
    setDraft(
      items.length === 1
        ? {
            title: items[0].title,
            artist: items[0].artist,
            album: items[0].album,
            albumArtist: items[0].albumArtist,
          }
        : { album: items[0].album, albumArtist: items[0].albumArtist },
    );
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
            {songs.length} 首歌曲 · {data.sources.length} 个来源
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
          <button className="btn" onClick={() => setSources(true)}>
            <FolderPlus size={17} />
            音乐来源
          </button>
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
        {tab === "专辑" && group && rows.length > 0 && (
          <button
            className="btn"
            onClick={() => edit(rows.filter((t): t is Track => !!t))}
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
            {data.sources.length ? "暂无符合条件的音乐" : "添加第一个音乐来源"}
          </h3>
          {!data.sources.length && (
            <button className="btn primary" onClick={() => setSources(true)}>
              选择存储桶与目录
            </button>
          )}
        </div>
      )}
      {sources && <Sources data={data} close={() => setSources(false)} />}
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
        <Dialog
          title={editing.length === 1 ? "整理曲目" : "整理专辑"}
          busy={coll.busy}
          close={() => setEditing(null)}
        >
          <form
            className="form"
            onSubmit={(e) => {
              e.preventDefault();
              coll.save(
                (c) => {
                  const edits = { ...c.edits };
                  for (const t of editing)
                    edits[t.id] = { ...edits[t.id], ...draft };
                  return { ...c, edits };
                },
                {
                  onSuccess: () => {
                    setEditing(null);
                    setGroup(null);
                  },
                },
              );
            }}
          >
            {(
              [
                ["title", "曲名"],
                ["artist", "曲目艺术家"],
                ["album", "专辑名"],
                ["albumArtist", "专辑艺术家"],
              ] as const
            )
              .filter(([k]) => editing.length === 1 || k.startsWith("album"))
              .map(([k, label]) => (
                <label key={k}>
                  {label}
                  <input
                    value={draft[k] || ""}
                    onChange={(e) =>
                      setDraft({ ...draft, [k]: e.target.value })
                    }
                  />
                </label>
              ))}
            <label>
              专辑归属
              <select
                value={draft.group || ""}
                onChange={(e) => {
                  const target = e.target.value;
                  const album = songs.find((t) => t.group === target);
                  setDraft({
                    ...draft,
                    group: target || undefined,
                    ...(album
                      ? { album: album.album, albumArtist: album.albumArtist }
                      : {}),
                  });
                }}
              >
                <option value="">保留原分组</option>
                {[...new Map(songs.map((t) => [t.group, t])).values()].map(
                  (t) => (
                    <option key={t.group} value={t.group}>
                      {t.album || t.group} · {t.albumArtist || t.bucket}
                    </option>
                  ),
                )}
                <option value={"manual:" + editing[0].id}>
                  拆分为独立专辑
                </option>
              </select>
            </label>
            <label>
              封面
              <select
                value={draft.coverId ?? ""}
                onChange={(e) =>
                  setDraft({ ...draft, coverId: Number(e.target.value) })
                }
              >
                <option value="">当前封面</option>
                {[
                  ...new Map(
                    songs.filter((t) => t.cover).map((t) => [t.fileId, t]),
                  ).values(),
                ].map((t) => (
                  <option key={t.id} value={t.fileId}>
                    {t.album} · {t.title}
                  </option>
                ))}
              </select>
            </label>
            <button className="btn primary" disabled={coll.busy}>
              保存整理结果
            </button>
          </form>
        </Dialog>
      )}
    </section>
  );
}
