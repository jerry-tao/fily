"use client";
import { useTranslation } from "@/i18n/provider";
import Image from "next/image";

import Link from "next/link";
import { usePathname } from "next/navigation";
import {
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { useQuery } from "@tanstack/react-query";
import {
  ArrowDown,
  ArrowUp,
  ChevronDown,
  Disc3,
  FolderOpen,
  GripVertical,
  Headphones,
  ListMusic,
  Pause,
  Play,
  SkipBack,
  SkipForward,
  Volume2,
  X,
} from "lucide-react";
import { Dialog } from "@/components/workspace";
import { bucketsQuery } from "@/features/buckets/api";
import { directoryUrl } from "@/features/files/file-table";
import { useUrlParams } from "@/lib/navigation";
import { usePlayer } from "./player";
import {
  isVariousArtists,
  libraryQuery,
  playlistId,
  trackTitle,
  time,
  coverUrl,
  quality,
  splitAlbumArtists,
  useCollection,
  type Playback,
} from "./api";
import { albumPath, artistPath } from "./urls";

function Toggle() {
  const tr = useTranslation();
  const p = usePlayer();
  return (
    <button
      type="button"
      className="music-play"
      aria-label={p.playing ? tr("暂停") : tr("播放")}
      onClick={p.toggle}
    >
      {p.playing ? <Pause /> : <Play />}
    </button>
  );
}
export function MiniPlayer() {
  const tr = useTranslation();
  const p = usePlayer();
  const path = usePathname();
  if (!p.track || path.replace(/\/$/, "") === "/music/player") return null;
  return (
    <aside className="music-mini">
      <Disc3 />
      <Link href="/music/player">
        <strong>{trackTitle(p.track, tr)}</strong>
        <small>{p.message || p.track.artist || p.output}</small>
      </Link>
      <time>
        {time(p.position)} / {time(p.duration)}
      </time>
      <Toggle />
      <button
        className="icon-btn"
        aria-label={tr("下一首")}
        onClick={() => p.step(1)}
      >
        <SkipForward />
      </button>
    </aside>
  );
}
function parseLyrics(plan: Playback) {
  const offset =
    Number(plan.lyrics.match(/\[offset:([+-]?\d+)\]/i)?.[1] || 0) / 1000;
  const lines: { at: number; text: string }[] = [];
  for (const line of plan.lyrics.split(/\r?\n/)) {
    const stamps = [...line.matchAll(/\[(\d+):(\d{1,2}(?:[.:]\d+)?)\]/g)];
    const value = line.replace(/\[[^\]]*\]/g, "").trim();
    for (const stamp of stamps) {
      const at =
        Number(stamp[1]) * 60 +
        Number(stamp[2].replace(":", ".")) -
        offset -
        (plan.trackLyrics ? 0 : plan.track.start);
      if (at >= 0 && at < plan.track.end - plan.track.start && value)
        lines.push({ at, text: value });
    }
  }
  return lines.sort((a, b) => a.at - b.at);
}
function Lyrics() {
  const tr = useTranslation();
  const p = usePlayer();
  const lines = useMemo(() => (p.plan ? parseLyrics(p.plan) : []), [p.plan]);
  const active = lines.findLastIndex((l) => l.at <= p.position);
  const ref = useRef<HTMLDivElement>(null);
  const [follow, setFollow] = useState(true);
  useEffect(() => {
    const panel = ref.current;
    const row = panel?.querySelector<HTMLElement>('[aria-current="true"]');
    if (panel && row && follow)
      panel.scrollTo({
        top: row.offsetTop - panel.clientHeight / 2 + row.clientHeight / 2,
        behavior: window.matchMedia("(prefers-reduced-motion: reduce)").matches
          ? "instant"
          : "smooth",
      });
  }, [active, follow]);
  const plain = p.plan?.lyrics || "";
  return (
    <section className="music-lyrics">
      <header>
        <h2>{tr("歌词")}</h2>
        {!follow && (
          <button className="btn" onClick={() => setFollow(true)}>
            {tr("回到当前行")}
          </button>
        )}
      </header>
      <div
        tabIndex={0}
        className="lyric-scroll"
        ref={ref}
        onWheel={() => setFollow(false)}
        onTouchMove={() => setFollow(false)}
        onKeyDown={(e) => {
          if (["PageDown", "PageUp", "ArrowUp", "ArrowDown"].includes(e.key))
            setFollow(false);
        }}
      >
        {lines.length ? (
          lines.map((l, i) => (
            <button
              key={i}
              aria-current={active === i}
              onClick={() => {
                p.seek(l.at);
                setFollow(true);
              }}
            >
              {l.text}
            </button>
          ))
        ) : plain && !/\[\d+:\d+/.test(plain) ? (
          <p>{plain}</p>
        ) : (
          <div className="no-lyrics">
            <Headphones />
            <h3>{p.track && trackTitle(p.track, tr)}</h3>
            <p>{[p.track?.artist, p.track?.album].filter(Boolean).join(" · ")}</p>
            <small>{tr("暂无歌词")}</small>
          </div>
        )}
      </div>
    </section>
  );
}
function Queue({ close }: { close: () => void }) {
  const tr = useTranslation();
  const p = usePlayer();
  const collection = useCollection();
  const [saving, setSaving] = useState(false);
  const [name, setName] = useState("");
  const drag = useRef(-1);
  return (
    <aside className="music-queue" aria-label={tr("播放队列")}>
      <header>
        <h2>
          {tr("播放队列 ")}<small>{p.queue.length}</small>
        </h2>
        <button className="btn" onClick={() => setSaving(true)}>
          {tr("存为歌单")}
        </button>
        <button
          className="queue-close icon-btn"
          onClick={close}
          aria-label={tr("收起队列")}
        >
          <X size={16} />
        </button>
      </header>
      <ol>
        {p.queue.map((entry, i) => (
          <li
            key={entry.key}
            aria-current={p.key === entry.key}
            draggable
            onDragStart={() => {
              drag.current = i;
            }}
            onDragOver={(e) => e.preventDefault()}
            onDrop={(e) => {
              e.preventDefault();
              p.move(drag.current, i);
            }}
          >
            <GripVertical size={13} />
            <button className="queue-name" onClick={() => p.jump(entry.key)}>
              <strong>{trackTitle(entry.track, tr)}</strong>
              <small>
                {p.key === entry.key
                  ? tr("正在播放")
                  : i > p.index
                    ? tr("即将播放")
                    : tr("已播队列")}{" "}
                · {entry.track.artist || entry.track.bucket}
              </small>
            </button>
            <button
              className="icon-btn"
              disabled={!i}
              aria-label={tr("上移")}
              onClick={() => p.move(i, i - 1)}
            >
              <ArrowUp size={14} />
            </button>
            <button
              className="icon-btn"
              disabled={i === p.queue.length - 1}
              aria-label={tr("下移")}
              onClick={() => p.move(i, i + 1)}
            >
              <ArrowDown size={14} />
            </button>
            <button
              className="icon-btn"
              disabled={p.key === entry.key}
              aria-label={tr("从队列移除")}
              onClick={() => p.remove(entry.key)}
            >
              <X size={14} />
            </button>
          </li>
        ))}
      </ol>
      {saving && (
        <Dialog
          title={tr("将队列存为歌单")}
          busy={collection.busy}
          close={() => setSaving(false)}
        >
          <form
            className="form"
            onSubmit={(e) => {
              e.preventDefault();
              if (!name.trim()) return;
              const id = playlistId();
              collection.save(
                (c) => ({
                  ...c,
                  snapshots: {
                    ...c.snapshots,
                    ...Object.fromEntries(
                      p.queue.map((t) => [t.track.id, t.track]),
                    ),
                  },
                  playlists: [
                    ...(c.playlists || []),
                    {
                      id,
                      name: name.trim(),
                      tracks: p.queue.map((t) => t.track.id),
                    },
                  ],
                }),
                { onSuccess: () => setSaving(false) },
              );
            }}
          >
            <label>
              {tr("歌单名称")}
              <input
                autoFocus
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            </label>
            <button className="btn primary" disabled={collection.busy}>
              {tr("保存")}
            </button>
            {collection.error && <p role="alert">{tr.message(collection.error.message)}</p>}
          </form>
        </Dialog>
      )}
    </aside>
  );
}
function listenWidth(change: () => void) {
  const query = matchMedia("(max-width:650px)");
  query.addEventListener("change", change);
  return () => query.removeEventListener("change", change);
}
export function ListeningRoom() {
  const tr = useTranslation();
  const p = usePlayer();
  const collection = useCollection();
  const { params, setParams } = useUrlParams();
  const { data: library } = useQuery({ ...libraryQuery, enabled: false });
  const { data: buckets } = useQuery({ ...bucketsQuery, enabled: !!p.track });
  const narrow = useSyncExternalStore(
    listenWidth,
    () => matchMedia("(max-width:650px)").matches,
    () => false,
  );
  const queueParam = params.get("queue");
  const queue =
    queueParam === "1" ? true : queueParam === "0" ? false : !narrow;
  const setQueue = (open: boolean) => setParams({ queue: open ? "1" : "0" });
  const tab = params.get("tab") === "lyrics" ? "歌词" : "唱片";
  const setTab = (next: string) =>
    setParams({ tab: next === "歌词" ? "lyrics" : null });
  const [cover, setCover] = useState(false);
  const [scrub, setScrub] = useState<{ key: number; value: number } | null>(null);
  const dragging = useRef(false);
  const scrubRef = useRef<number | null>(null);
  const displayPosition = scrub && scrub.key === p.key ? scrub.value : p.position;
  const t = p.track;
  if (!t)
    return (
      <div className="empty">
        <Disc3 size={48} />
        <h1>{tr("播放器")}</h1>
        <Link className="btn primary" href="/music">
          {tr("去音乐库选歌")}
        </Link>
      </div>
    );
  const art = coverUrl(t);
  const libraryTrack = library?.tracks.find((item) => item.id === t.id);
  const albumGroup = libraryTrack
    ? collection.data.edits?.[t.id]?.group || libraryTrack.group
    : undefined;
  const albumName = t.album || tr("未归档专辑");
  const albumHref = albumGroup
    ? albumPath(albumGroup)
    : undefined;
  const credits = splitAlbumArtists(t.albumArtist);
  const various = credits.length > 1 || credits.some(isVariousArtists);
  const artistName =
    t.artist || (various ? tr("多位艺术家") : credits[0]) || tr("未知艺术家");
  const artistTarget = t.artist || (credits.length === 1
    ? isVariousArtists(credits[0]) ? "Various Artists" : credits[0]
    : "");
  const needsTrackArtist = !!(t.artist && credits.length && !credits.includes(t.artist));
  const artistHref =
    libraryTrack && artistTarget
      ? artistPath(artistTarget) + (needsTrackArtist ? "?trackArtist=1" : "")
      : undefined;
  const normalizedPath = t.path
    ? t.path.startsWith("/")
      ? t.path
      : "/" + t.path
    : "";
  const fileLocation = normalizedPath
    ? t.bucket
      ? t.bucket + normalizedPath
      : normalizedPath
    : t.bucket;
  const fileDir = normalizedPath
    ? normalizedPath.slice(0, normalizedPath.lastIndexOf("/")) || "/"
    : "/";
  const matchedBucket = buckets?.find((b) => b.name === t.bucket);
  const locationHref = matchedBucket
    ? directoryUrl(matchedBucket.id, fileDir)
    : undefined;
  return (
    <section className="listening-room">
      <header className="room-heading">
        <Link href="/music">
          <ChevronDown />{tr(" 音乐库")}
        </Link>
        <button
          className="btn"
          aria-expanded={queue}
          onClick={() => setQueue(!queue)}
        >
          <ListMusic size={16} />
          {tr("播放队列")}
        </button>
      </header>
      <div className="room-tabs">
        {(["唱片", "歌词"] as const).map((i) => (
          <button
            className="btn"
            key={i}
            aria-pressed={tab === i}
            onClick={() => setTab(i)}
          >
            {tr(i)}
          </button>
        ))}
      </div>
      <div className="room-layout" data-queue={queue} data-tab={tab}>
        <section className="record-section">
          <div className="deck" data-playing={p.playing}>
            <button
              className="vinyl"
              aria-label={tr("查看专辑封面")}
              disabled={!art}
              onClick={() => setCover(true)}
            >
              <span
                className="record-label"
                style={art ? { backgroundImage: `url("${art}")` } : undefined}
              >
                <i />
              </span>
            </button>
            <div className="tonearm" aria-hidden />
          </div>
          <h1>{trackTitle(t, tr)}</h1>
          <p className="record-artist">
            {artistHref ? (
              <Link href={artistHref}>{artistName}</Link>
            ) : (
              artistName
            )}
          </p>
          <dl className="record-meta">
            <div>
              <dt>
                <Disc3 size={14} />
                {tr("所属专辑")}
              </dt>
              <dd>
                {albumHref ? (
                  <Link href={albumHref}>{albumName}</Link>
                ) : (
                  albumName
                )}
              </dd>
            </div>
            {fileLocation && (
              <div>
                <dt>
                  <FolderOpen size={14} />
                  {tr("文件位置")}
                </dt>
                <dd>
                  {locationHref ? (
                    <Link href={locationHref} title={fileLocation}>
                      <code>{fileLocation}</code>
                    </Link>
                  ) : (
                    <code title={fileLocation}>{fileLocation}</code>
                  )}
                </dd>
              </div>
            )}
          </dl>
        </section>
        <Lyrics key={p.key} />
        {queue && (
          <>
            <button
              className="queue-shade"
              aria-label={tr("关闭队列面板")}
              onClick={() => setQueue(false)}
            />
            <Queue close={() => setQueue(false)} />
          </>
        )}
      </div>
      <section className="music-controls">
        <div className="music-progress">
          <time>{time(displayPosition)}</time>
          <input
            aria-label={tr("播放进度")}
            type="range"
            min={0}
            max={p.duration || 1}
            step={0.05}
            value={Math.min(displayPosition, p.duration || 1)}
            onPointerDown={() => {
              dragging.current = true;
              scrubRef.current = null;
              const finishDrag = () => {
                window.removeEventListener("pointerup", finishDrag);
                window.removeEventListener("pointercancel", finishDrag);
                if (!dragging.current) return;
                dragging.current = false;
                const target = scrubRef.current;
                scrubRef.current = null;
                setScrub(null);
                if (target !== null) p.seek(target);
              };
              window.addEventListener("pointerup", finishDrag);
              window.addEventListener("pointercancel", finishDrag);
            }}
            onChange={(e) => {
              const value = Number(e.target.value);
              if (dragging.current) {
                scrubRef.current = value;
                setScrub({ key: p.key, value });
              } else {
                p.seek(value);
              }
            }}
          />
          <time>{time(p.duration)}</time>
        </div>
        <div className="transport">
          <select
            aria-label={tr("播放模式")}
            value={p.mode}
            onChange={(e) => p.setMode(e.target.value as typeof p.mode)}
          >
            {(["顺序", "随机", "单曲循环"] as const).map((x) => (
              <option key={x} value={x}>{tr(x)}</option>
            ))}
          </select>
          <div>
            <button
              className="icon-btn"
              aria-label={tr("上一首")}
              onClick={() => p.step(-1)}
            >
              <SkipBack />
            </button>
            <Toggle />
            <button
              className="icon-btn"
              aria-label={tr("下一首")}
              onClick={() => p.step(1)}
            >
              <SkipForward />
            </button>
          </div>
          <label>
            <Volume2 size={17} />
            <input
              aria-label={tr("音量")}
              type="range"
              min={0}
              max={1}
              step={0.01}
              value={p.volume}
              onChange={(e) => p.setVolume(Number(e.target.value))}
            />
          </label>
        </div>
        {p.output && (
          <details>
            <summary>{p.output}</summary>{tr("源音轨 ·")}{" "}
            {p.plan && quality(p.plan.audio, tr)}
          </details>
        )}
        {p.message && (
          <div role="status" className="music-status">
            {p.message}{" "}
            <button className="btn" onClick={p.retry}>
              {tr("重新准备")}
            </button>
          </div>
        )}
      </section>
      {cover && art && (
        <Dialog
          title={t.album || trackTitle(t, tr)}
          close={() => setCover(false)}
          busy={false}
        >
          <Image
            unoptimized
            width={600}
            height={600}
            className="large-cover"
            src={art}
            alt={t.album || trackTitle(t, tr)}
          />
        </Dialog>
      )}
    </section>
  );
}
