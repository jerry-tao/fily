"use client";

import {
  createContext,
  useContext,
  useEffect,
  useRef,
  useMemo,
  useState,
  type ReactNode,
} from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "@/i18n/provider";
import { useRouter } from "next/navigation";
import { request } from "@/lib/api-client";
import { transferUrl } from "@/features/files/api";
import {
  type Track,
  type Playback,
  type Spec,
  type Option,
  quality,
  libraryQuery,
} from "./api";
import { shuffleTracks } from "./shuffle";

type Entry = { key: number; track: Track };
export type Mode = "顺序" | "随机" | "单曲循环";
export function MusicProvider({ children }: { children: ReactNode }) {
  const tr = useTranslation();
  const audio = useRef<HTMLAudioElement>(null);
  const router = useRouter();
  const [queue, setQueue] = useState<Entry[]>([]);
  const [key, setKey] = useState(0);
  const [revision, setRevision] = useState(0);
  const [mode, setMode] = useState<Mode>("顺序");
  const [playing, setPlaying] = useState(false);
  const [position, setPosition] = useState(0);
  const [volume, setVolume] = useState(1);
  const [message, setMessage] = useState("");
  const [plan, setPlan] = useState<Playback | null>(null);
  const [output, setOutput] = useState<{ label: string; spec: Spec }>();
  const [compat, setCompat] = useState<Option | null>(null);
  const serial = useRef(0);
  const compatibleSource = useRef({ version: "", mode: "" });
  const allow = useRef<() => void>(() => {});
  const advance = useRef<() => void>(() => {});
  const seekAction = useRef<(t: number, forcePlay?: boolean) => void>(() => {});
  const index = queue.findIndex((i) => i.key === key);
  const entry = queue[index];
  // Refresh labels from the existing library cache without replacing the
  // playback entry (which would restart the audio effect).
  const { data: library } = useQuery({ ...libraryQuery, enabled: false });
  const displayQueue = useMemo(() => {
    if (!library || !queue.length) return queue;
    const byId = new Map(library.tracks.map((t) => [t.id, t]));
    return queue.map((item) => {
      const t = byId.get(item.track.id);
      return t
        ? {
            ...item,
            track: {
              ...item.track,
              title: t.title,
              generatedTitle: t.generatedTitle,
              artist: t.artist,
              album: t.album,
              albumArtist: t.albumArtist,
              group: t.group,
            },
          }
        : item;
    });
  }, [library, queue]);
  const current = displayQueue[index]?.track;
  const track =
    plan && current
      ? {
          ...plan.track,
          ...(current.end ? current : {}),
          cover: !!(current.cover || plan.track.cover),
        }
      : current;
  const duration = plan ? Math.max(0, plan.track.end - plan.track.start) : 0;
  function reset() {
    setPlaying(false);
    setPlan(null);
    setPosition(0);
    setOutput(undefined);
    setCompat(null);
    setMessage("正在读取音频…");
  }
  function makeEntry(track: Track) {
    return { key: ++serial.current, track };
  }
  function start(tracks: Track[], at = 0, open = true, nextMode?: Mode) {
    if (!tracks[at]) return;
    reset();
    if (nextMode) setMode(nextMode);
    const entries = tracks.map(makeEntry);
    setQueue(entries);
    setKey(entries[at].key);
    if (open) router.push("/music/player");
  }
  function shuffle(tracks: Track[], open = true) {
    if (!tracks.length) return;
    start(shuffleTracks(tracks), 0, open, "随机");
  }
  function enqueue(track: Track, next = false) {
    if (!entry) {
      start([track]);
      return;
    }
    const item = makeEntry(track);
    setQueue((old) => {
      const copy = [...old];
      copy.splice(
        next ? copy.findIndex((i) => i.key === key) + 1 : copy.length,
        0,
        item,
      );
      return copy;
    });
  }
  function jump(target: number) {
    reset();
    if (target === key) setRevision((n) => n + 1);
    else setKey(target);
  }
  function step(delta: number, automatic = false) {
    if (!entry) return;
    if (automatic && mode === "单曲循环") {
      jump(key);
      return;
    }
    const target =
      mode === "随机" && queue.length > 1
        ? (index + 1 + Math.floor(Math.random() * (queue.length - 1))) %
          queue.length
        : index + delta;
    if (queue[target]) jump(queue[target].key);
  }
  useEffect(() => {
    advance.current = () => step(1, true);
  });
  function move(from: number, to: number) {
    if (to < 0 || to >= queue.length || from < 0 || from >= queue.length)
      return;
    setQueue((old) => {
      const next = [...old];
      next.splice(to, 0, ...next.splice(from, 1));
      return next;
    });
  }
  function remove(k: number) {
    if (k !== key) setQueue((old) => old.filter((i) => i.key !== k));
  }
  function seek(t: number) {
    seekAction.current(t);
  }
  function toggle() {
    const el = audio.current;
    if (!el?.getAttribute("src")) return;
    if (el.paused) {
      if (plan && duration > 0 && position >= duration - 0.03) {
        seekAction.current(0, true);
        return;
      }
      void el
        .play()
        .then(() => setMessage(""))
        .catch(() => setMessage("播放失败，请重试"));
    } else el.pause();
  }
  useEffect(() => {
    if (audio.current) audio.current.volume = volume;
  }, [volume, audio]);
  useEffect(() => {
    const el = audio.current;
    if (!el || !entry) return;
    const controller = new AbortController();
    const { signal } = controller;
    let info: Playback;
    let candidates: Option[] = [];
    let selected: Option | undefined;
    let approved = "";
    let reachedEnd = false;
    let streamOffset = 0;
    let autoPlayOnLoad = true;
    let boundary: ReturnType<typeof setTimeout> | undefined;
    function fail(e: unknown) {
      if (!signal.aborted)
        setMessage(e instanceof Error ? e.message : "读取音频失败");
    }
    function buildUrl(opt: Option, offset: number, isSeek: boolean) {
      const params = new URLSearchParams({
        music: opt.mode,
        version: info.version,
      });
      const isSlice = info.track.id.includes(".");
      if (opt.mode !== "original") {
        const startSec = info.track.start + offset;
        if (startSec > 0 || isSeek) params.set("start", startSec.toFixed(3));
        if (isSlice && info.track.end > 0)
          params.set("end", info.track.end.toFixed(3));
        if (isSeek) params.set("seek", "1");
      }
      const url = transferUrl(info.track.bucket, info.track.path) + "?" + params;
      return opt.mode === "original" && isSlice
        ? url + "#t=" + info.track.start + "," + info.track.end
        : url;
    }
    seekAction.current = (t: number, forcePlay?: boolean) => {
      if (!el || !info || !selected || signal.aborted) return;
      const trackDuration = Math.max(0, info.track.end - info.track.start);
      const clamped = Math.max(0, Math.min(trackDuration, t));
      reachedEnd = false;
      if (selected.mode === "original") {
        el.currentTime = info.track.start + clamped;
        if (forcePlay) {
          void el
            .play()
            .then(() => setMessage(""))
            .catch(() => setMessage("播放失败，请重试"));
        }
        return;
      }
      if (selected.cached) {
        el.currentTime = clamped;
        if (forcePlay) {
          void el
            .play()
            .then(() => setMessage(""))
            .catch(() => setMessage("播放失败，请重试"));
        }
        return;
      }
      const shouldPlay = forcePlay ?? !el.paused;
      autoPlayOnLoad = shouldPlay;
      streamOffset = clamped;
      setPosition(clamped);
      setMessage(shouldPlay ? "正在读取音频…" : "");
      el.src = buildUrl(selected, clamped, true);
      el.load();
    };
    async function loadNext() {
      if (signal.aborted || !el) return;
      const opt = candidates.shift();
      selected = opt;
      if (!opt) {
        setMessage("此音源没有可用的播放格式");
        return;
      }
      if (["aac", "mp3"].includes(opt.mode) && approved !== opt.mode) {
        setCompat(opt);
        setMessage("此设备需要兼容播放");
        allow.current = () => {
          approved = opt.mode;
          compatibleSource.current = { version: info.version, mode: approved };
          setCompat(null);
          candidates.unshift(opt);
          void loadNext();
        };
        return;
      }
      try {
        streamOffset = 0;
        autoPlayOnLoad = true;
        const spec: Spec = opt.mode === "original" ? info.audio : opt;
        const label: Record<string, string> = {
          original: "原文件直放",
          copy: "仅换封装",
          flac: "无损转码",
          aac: "兼容播放",
          mp3: "兼容播放",
        };
        setOutput({ label: label[opt.mode], spec });
        setMessage(
          opt.mode === "original" || opt.cached
            ? ""
            : opt.mode === "copy"
              ? "正在换封装…"
              : "正在准备 " + opt.codec.toUpperCase() + "…",
        );
        el.src = buildUrl(opt, 0, false);
        el.load();
      } catch (e) {
        fail(e);
      }
    }
    function loaded() {
      if (!el || !info || !selected) return;
      if (selected.mode === "original") {
        el.currentTime = info.track.start;
      }
      if (autoPlayOnLoad) {
        void el.play().catch((e) => {
          if (!signal.aborted && e.name === "NotAllowedError")
            setMessage("点击播放开始收听");
        });
      } else {
        setMessage("");
      }
    }
    function finish() {
      if (reachedEnd || signal.aborted || !info || !el) return;
      reachedEnd = true;
      el.pause();
      setPosition(info.track.end - info.track.start);
      advance.current();
    }
    function update() {
      if (!info || !el || !selected) return;
      clearTimeout(boundary);
      if (el.seeking) return;
      const trackDuration = Math.max(0, info.track.end - info.track.start);
      const pos =
        selected.mode === "original"
          ? Math.max(
              0,
              Math.min(el.currentTime, info.track.end) - info.track.start,
            )
          : Math.max(0, Math.min(trackDuration, streamOffset + el.currentTime));
      const remaining = trackDuration - pos;
      if (selected.mode === "original" && !el.paused && remaining <= 0.015) {
        finish();
        return;
      }
      setPosition(pos);
      if (selected.mode === "original" && !el.paused && remaining > 0 && remaining < 1)
        boundary = setTimeout(update, Math.max(15, remaining * 1000));
    }
    function played() {
      reachedEnd = false;
      setPlaying(true);
      setMessage("");
      update();
    }
    function paused() {
      setPlaying(false);
      clearTimeout(boundary);
      if (
        info &&
        el &&
        selected?.mode === "original" &&
        info.track.id.includes(".") &&
        el.currentTime >= info.track.end - 0.015
      )
        finish();
    }
    async function error() {
      if (!el?.error || !selected || signal.aborted) return;
      const code = el.error.code;
      if (code === 3 || code === 4) {
        try {
          // Media elements can report an HTTP error as an unsupported source.
          const result = await fetch(el.src, {
            method: "GET",
            headers: { Range: "bytes=0-0" },
            signal,
          });
          await result.body?.cancel();
          if (result.status === 415) {
            await loadNext();
            return;
          }
          if (!result.ok)
            throw new Error(
              result.status === 401
                ? "登录已失效，请重新登录"
                : "音频来源不可用，请重试",
            );
          await loadNext();
        } catch (e) {
          fail(e);
        }
      } else if (code === 2) setMessage("网络中断，请重试");
    }
    const listeners: Record<string, EventListener> = {
      loadedmetadata: loaded,
      timeupdate: update,
      seeked: update,
      playing: played,
      pause: paused,
      ended: finish,
      error,
    };
    for (const [name, fn] of Object.entries(listeners))
      el.addEventListener(name, fn);
    void request<Playback>(
      "/api/music/playback?" +
        new URLSearchParams({
          id: String(entry.track.fileId),
          track: entry.track.id,
        }),
      { signal },
    )
      .then((data) => {
        if (signal.aborted) return;
        info = data;
        if (compatibleSource.current.version === info.version)
          approved = compatibleSource.current.mode;
        setPlan(data);
        candidates = data.options.filter((o) => !!el.canPlayType(o.mime));
        return loadNext();
      })
      .catch(fail);
    return () => {
      controller.abort();
      seekAction.current = () => {};
      clearTimeout(boundary);
      for (const [name, fn] of Object.entries(listeners))
        el.removeEventListener(name, fn);
      el.pause();
      el.removeAttribute("src");
      el.load();
    };
  }, [entry, revision, audio]);
  const player = {
    queue: displayQueue,
    key,
    index,
    track,
    duration,
    plan,
    position,
    volume,
    setVolume,
    mode,
    setMode,
    playing,
    message: tr.message(message),
    output: output ? tr.message(output.label) + " · " + quality(output.spec, tr) : "",
    compat,
    confirm: () => allow.current(),
    start,
    shuffle,
    enqueue,
    jump,
    step,
    move,
    remove,
    seek,
    toggle,
    retry: () => jump(key),
  };
  return (
    <PlayerContext.Provider value={player}>
      <audio ref={audio} preload="metadata" />
      {children}
    </PlayerContext.Provider>
  );
}
type Player = {
  queue: Entry[];
  key: number;
  index: number;
  track: Track | undefined;
  duration: number;
  plan: Playback | null;
  position: number;
  volume: number;
  setVolume: (value: number) => void;
  mode: Mode;
  setMode: (value: Mode) => void;
  playing: boolean;
  message: string;
  output: string;
  compat: Option | null;
  confirm: () => void;
  start: (tracks: Track[], at?: number, open?: boolean, mode?: Mode) => void;
  shuffle: (tracks: Track[], open?: boolean) => void;
  enqueue: (t: Track, next?: boolean) => void;
  jump: (key: number) => void;
  step: (delta: number, automatic?: boolean) => void;
  move: (from: number, to: number) => void;
  remove: (key: number) => void;
  seek: (value: number) => void;
  toggle: () => void;
  retry: () => void;
};
const PlayerContext = createContext<Player | null>(null);
export function usePlayer() {
  const p = useContext(PlayerContext);
  if (!p) throw new Error("缺少音乐播放器");
  return p;
}
