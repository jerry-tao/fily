import { useTranslation, type Translator } from "@/i18n/provider";
import type Artplayer from "artplayer";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Captions, Languages, SlidersHorizontal, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { fetchResponse, request } from "@/lib/api-client";
import { TrackAudio } from "./track-audio";
import { SubtitleSearch } from "./subtitle-search";

export type StreamOption = {
  id: string;
  label: string;
  width?: number;
  height?: number;
  bitrate?: number;
  direct?: boolean;
};

export type StreamCatalog = {
  width?: number;
  height?: number;
  bitrate?: number;
  videoCodec?: string;
  audioCodec?: string;
  duration?: number;
  transcodeAvailable: boolean;
  options: StreamOption[];
};

function formatBitrate(bps?: number) {
  if (!bps || bps <= 0) return "";
  const mbps = bps / 1_000_000;
  return mbps >= 1 ? `${mbps >= 10 ? mbps.toFixed(0) : mbps.toFixed(1).replace(/\.0$/, "")} Mb` : `${Math.round(bps / 1000)} Kb`;
}

function qualityDetail(option: StreamOption, catalog: StreamCatalog | undefined, tr: Translator) {
  if (option.direct) {
    const parts: string[] = [];
    if (option.width && option.height) parts.push(`${option.width}×${option.height}`);
    const br = formatBitrate(option.bitrate);
    if (br) parts.push(br);
    if (catalog?.videoCodec) parts.push(catalog.videoCodec.toUpperCase());
    return parts.length ? parts.join(" · ") : tr("原片直放");
  }
  if (option.id === "compatible") {
    return tr("原分辨率 · H264 · AAC");
  }
  const parts: string[] = [];
  if (option.width && option.height) parts.push(`${option.width}×${option.height}`);
  parts.push("H264", "AAC");
  return parts.join(" · ");
}

function qualityTitle(option: StreamOption, tr: Translator) {
  if (option.direct) return tr("原画");
  if (option.id === "compatible") return tr("兼容转码");
  return option.label;
}

function trackDataUrl(tracksUrl: string, key: string) {
  return tracksUrl.includes("?")
    ? `${tracksUrl}&track=${encodeURIComponent(key)}`
    : `${tracksUrl}/${encodeURIComponent(key)}`;
}

function withStart(url: string, start: number) {
  return `${url}${url.includes("?") ? "&" : "?"}start=${start}`;
}

export type Track = {
  id: string;
  kind: "audio" | "subtitle";
  language?: string;
  title?: string;
  codec: string;
  channels?: number;
  default?: boolean;
  forced?: boolean;
  external?: boolean;
  bitmap?: boolean;
};
type Cue = { at: number; end: number; text?: string; png?: string };
type Panel = "audio" | "subtitle" | "subtitle-search" | "quality";
const languages: Record<string, string> = {
  chi: "中文",
  zho: "中文",
  zh: "中文",
  yue: "粤语",
  cmn: "普通话",
  eng: "英语",
  en: "英语",
  jpn: "日语",
  ja: "日语",
  kor: "韩语",
  ko: "韩语",
  fre: "法语",
  fra: "法语",
  und: "未标注",
};
const formats: Record<string, string> = {
  subrip: "SRT",
  hdmv_pgs_subtitle: "PGS",
  dvd_subtitle: "DVD",
  dvb_subtitle: "DVB",
};
function label(track: Track, index: number, tr: Translator) {
  const lang = track.language?.toLowerCase() ?? "und";
  const info = [formats[track.codec] ?? track.codec.toUpperCase()];
  if (track.channels) info.push(tr("{0} 声道", track.channels));
  if (track.default) info.push(tr("默认"));
  if (track.forced) info.push(tr("强制"));
  const name = track.title || tr.message(languages[lang] || lang);
  return (
    <span>
      <strong>
        {index + 1} · {name}
      </strong>
      <small>
        {track.external ? tr("外挂 · ") : ""}
        {info.join(" · ")}
      </small>
    </span>
  );
}

function seconds(time: string) {
  return time.split(":").reduce((value, part) => value * 60 + Number(part), 0);
}

async function readCues(url: string, bitmap: boolean, signal: AbortSignal): Promise<Cue[]> {
  const response = await fetchResponse(url, { signal });
  if (bitmap) {
    const frames: { at: number; png: string }[] = await response.json();
    return frames.map((frame, i) => ({ ...frame, end: frames[i + 1]?.at ?? frame.at + 15 }));
  }
  const blocks = (await response.text()).replaceAll("\r", "").split(/\n{2,}/);
  return blocks.flatMap((block) => {
    const cue = block.match(/^([\d:.]+) --> ([\d:.]+)[^\n]*\n([\s\S]*)/m);
    if (!cue) return [];
    const text = cue[3]
      .replace(/<[^>]*>/g, "")
      .replaceAll("&lt;", "<")
      .replaceAll("&gt;", ">")
      .replaceAll("&amp;", "&");
    return [{ at: seconds(cue[1]), end: seconds(cue[2]), text }];
  });
}

const defaults = { size: 100, lift: 9, color: "#ffffff", shade: false };
const styleKey = "fily:media:caption-style";
function loadStyle() {
  try {
    return { ...defaults, ...JSON.parse(localStorage.getItem(styleKey) ?? "{}") } as typeof defaults;
  } catch {
    return defaults;
  }
}

function CaptionLayer({
  art,
  track,
  url,
  delay,
  style,
}: {
  art: Artplayer;
  track: Track;
  url: string;
  delay: number;
  style: typeof defaults;
}) {
  const tr = useTranslation();
  const video = art.video;
  const [clock, setClock] = useState(video.currentTime);
  useEffect(() => {
    const tick = () => setClock(video.currentTime);
    const interval = window.setInterval(tick, 100);
    video.addEventListener("seeked", tick);
    return () => {
      window.clearInterval(interval);
      video.removeEventListener("seeked", tick);
    };
  }, [video]);
  const at = Math.max(0, clock - delay);
  const start = Math.floor(at / 60) * 60;
  const cues = useQuery({
    queryKey: ["media-captions", url, track.id, start],
    queryFn: ({ signal }) => readCues(withStart(trackDataUrl(url, track.id), start), !!track.bitmap, signal),
    placeholderData: (old) => old,
    retry: false,
    gcTime: 5000,
    staleTime: 60_000,
  });
  const active = cues.data?.filter((cue) => at >= cue.at && at < cue.end);
  const png = active?.at(-1)?.png;
  const text = active?.map((cue) => cue.text).join("\n");
  if (cues.isError)
    return (
      <div className="movie-track-status" role="alert">
        {tr("字幕加载失败，请切换字幕或关闭后重试。")}
      </div>
    );
  if (!png && !text) return null;
  if (png)
    return (
      <div
        className="movie-caption-bitmap"
        aria-hidden="true"
        style={{
          backgroundImage: "url(data:image/png;base64," + png + ")",
          transform: "translateY(" + (9 - style.lift) + "%) scale(" + style.size / 100 + ")",
        }}
      />
    );
  return (
    <div
      className="movie-captions"
      style={{
        bottom: style.lift + "%",
        color: style.color,
        fontSize: "clamp(14px, " + style.size * 0.028 + "cqw, 84px)",
      }}
    >
      <span style={{ background: style.shade ? "rgba(0,0,0,.72)" : undefined }}>{text}</span>
    </div>
  );
}

export type TrackSummary = {
  audioSummary: string;
  subtitleSummary: string;
};

export function TrackControls({
  art,
  tracksUrl,
  subtitlesUrl,
  streams,
  quality = "origin",
  originUnsupported = false,
  onQualityChange,
  onTrackSummaryChange,
}: {
  art: Artplayer;
  tracksUrl: string;
  subtitlesUrl?: string;
  streams?: StreamCatalog;
  quality?: string;
  originUnsupported?: boolean;
  onQualityChange?: (quality: string) => void;
  onTrackSummaryChange?: (summary: TrackSummary) => void;
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const video = art.video;
  const { $controlsRight, $player } = art.template;
  const url = tracksUrl;
  const [panel, setPanel] = useState<Panel | null>(null);
  const [caption, setCaption] = useState<string>();
  const [selected, setSelected] = useState<string>();
  const [style, setStyle] = useState(loadStyle);
  const [delay, setDelay] = useState(0);
  const [failure, setFailure] = useState("");
  const root = useRef<HTMLDivElement>(null);
  const buttons = useRef<HTMLDivElement>(null);
  const engine = useMemo(() => new TrackAudio(video), [video]);
  const prevTracksUrl = useRef(url);
  useEffect(() => {
    if (prevTracksUrl.current !== url) {
      prevTracksUrl.current = url;
      setPanel(null);
      setCaption(undefined);
      setSelected(undefined);
      setDelay(0);
      setFailure("");
    }
  }, [url]);
  const tracks = useQuery({
    queryKey: ["media-tracks", url],
    queryFn: ({ signal }) => request<Track[]>(url, { signal }),
    retry: false,
    staleTime: 60_000,
  });
  const audio = tracks.data?.filter((track) => track.kind === "audio") ?? [];
  const subtitles = tracks.data?.filter((track) => track.kind === "subtitle") ?? [];
  const sub =
    caption === undefined
      ? subtitles.find((t) => t.default || t.forced)
      : subtitles.find((t) => t.id === caption);
  const primary = audio.find((t) => t.default) ?? audio[0];
  const codec = primary?.codec;
  const transcoding = quality !== "origin";
  const automatic =
    !transcoding &&
    primary &&
    (codec === "dts" ||
      codec === "truehd" ||
      (codec === "ac3" && !video.canPlayType('audio/mp4; codecs="ac-3"')) ||
      (codec === "eac3" && !video.canPlayType('audio/mp4; codecs="ec-3"')))
      ? primary.id
      : "";
  const activeAudio = selected ?? automatic;
  const displayedAudio = activeAudio || primary?.id;
  const trackCount = audio.length;
  const showAudio = trackCount > 1;
  const qualityOptions = useMemo(() => {
    const all = streams?.options ?? [];
    if (originUnsupported) {
      // Origin is not playable in this browser: default to Compatible + downscale presets.
      return all.filter((opt) => !opt.direct);
    }
    // Origin is playable: show Origin + downscale presets (hide redundant Compatible unless currently active).
    return all.filter((opt) => opt.id !== "compatible" || quality === "compatible");
  }, [streams?.options, originUnsupported, quality]);
  const activeQuality = qualityOptions.find((opt) => opt.id === quality) ?? qualityOptions[0];
  const showQuality = Boolean(
    onQualityChange &&
      streams?.transcodeAvailable &&
      (qualityOptions.length > 1 || transcoding),
  );
  const activeAudioTrack = audio.find((t) => t.id === displayedAudio) ?? primary;
  useEffect(() => {
    if (!onTrackSummaryChange) return;
    let audioSummary: string;
    if (activeAudioTrack) {
      const parts: string[] = [];
      const lang = activeAudioTrack.language?.toLowerCase() ?? "und";
      const name = activeAudioTrack.title || tr.message(languages[lang] || lang);
      if (name) parts.push(name);
      parts.push(transcoding ? "AAC" : (formats[activeAudioTrack.codec] ?? activeAudioTrack.codec.toUpperCase()));
      if (activeAudioTrack.channels) parts.push(`${activeAudioTrack.channels}ch`);
      audioSummary = `${parts.join(" · ")} (${tr("共 {0} 轨", audio.length)})`;
    } else if (streams?.audioCodec) {
      audioSummary = transcoding ? "AAC" : streams.audioCodec.toUpperCase();
    } else {
      audioSummary = "-";
    }

    let subtitleSummary: string;
    if (sub) {
      const lang = sub.language?.toLowerCase() ?? "und";
      const name = sub.title || tr.message(languages[lang] || lang);
      const extPrefix = sub.external ? `${tr("外挂")} · ` : "";
      subtitleSummary = `${name} (${extPrefix}${tr("共 {0} 轨", subtitles.length)})`;
    } else if (subtitles.length > 0) {
      subtitleSummary = `${tr("已关闭")} (${tr("共 {0} 轨", subtitles.length)})`;
    } else {
      subtitleSummary = tr("无可用字幕");
    }

    onTrackSummaryChange({ audioSummary, subtitleSummary });
  }, [
    activeAudioTrack,
    audio.length,
    onTrackSummaryChange,
    streams?.audioCodec,
    sub,
    subtitles.length,
    tr,
    transcoding,
  ]);
  useEffect(() => () => engine.destroy(), [engine]);
  useEffect(() => {
    const native = (video as HTMLVideoElement & { audioTracks?: ArrayLike<{ enabled: boolean }> })
      .audioTracks;
    const failed = () => {
      setSelected("");
      setFailure("音轨切换失败，已恢复原片音频。");
    };
    try {
      if (native && native.length === trackCount && trackCount > 0) {
        engine.select("", failed);
        const target = activeAudio || primary?.id;
        Array.from(native).forEach((track, index) => {
          track.enabled = "a" + index === target;
        });
      } else {
        engine.select(activeAudio ? trackDataUrl(url, activeAudio) : "", failed);
      }
    } catch {
      failed();
    }
  }, [activeAudio, engine, primary?.id, trackCount, url, video]);

  useEffect(() => {
    if (!panel) return;
    const closeOutside = (e: PointerEvent) => {
      if (
        e.target instanceof Node &&
        !root.current?.contains(e.target) &&
        !buttons.current?.contains(e.target)
      )
        setPanel(null);
    };
    const escape = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        setPanel(null);
      }
    };
    document.addEventListener("pointerdown", closeOutside, true);
    document.addEventListener("keydown", escape, true);
    return () => {
      document.removeEventListener("pointerdown", closeOutside, true);
      document.removeEventListener("keydown", escape, true);
    };
  }, [panel]);

  function changeStyle(update: Partial<typeof defaults>) {
    const next = { ...style, ...update };
    setStyle(next);
    try {
      localStorage.setItem(styleKey, JSON.stringify(next));
    } catch {
      /* private window */
    }
  }

  function toggle(which: Panel) {
    if (art.setting.show) art.setting.toggle();
    setPanel(panel === which || (which === "subtitle" && panel === "subtitle-search") ? null : which);
  }
  const isSub = panel === "subtitle";
  const isSubtitleSearch = panel === "subtitle-search";
  const isQuality = panel === "quality";
  const list = isSub ? subtitles : audio;
  return (
    <>
      {createPortal(
        <div className="movie-track-buttons" ref={buttons}>
          {showQuality && activeQuality && (
            <button
              type="button"
              aria-label={tr("画质")}
              title={tr("画质")}
              aria-expanded={isQuality}
              data-active={transcoding}
              onClick={() => toggle("quality")}
            >
              <SlidersHorizontal />
              <span>{qualityTitle(activeQuality, tr)}</span>
            </button>
          )}
          <button
            type="button"
            aria-label={tr("字幕")}
            title={tr("字幕")}
            aria-expanded={isSub || isSubtitleSearch}
            data-active={!!sub}
            onClick={() => toggle("subtitle")}
          >
            <Captions />
            <span>{tr("字幕")}</span>
          </button>
          {showAudio && (
            <button
              type="button"
              aria-label={tr("音轨")}
              title={tr("音轨")}
              aria-expanded={panel === "audio"}
              data-active={!!activeAudio}
              onClick={() => toggle("audio")}
            >
              <Languages />
              <span>{tr("音轨")}</span>
            </button>
          )}
        </div>,
        $controlsRight
      )}
      {createPortal(
        <>
          {sub && (
            <CaptionLayer key={sub.id} art={art} track={sub} url={url} delay={delay} style={style} />
          )}
          {failure && (
            <button className="movie-track-status" role="alert" onClick={() => setFailure("")}>
              {tr.message(failure)}
            </button>
          )}
          {panel && (
            <div
              ref={root}
              role="dialog"
              aria-label={isSubtitleSearch ? tr("搜索字幕") : isQuality ? tr("画质选择") : isSub ? tr("字幕设置") : tr("选择音轨")}
              className="movie-track-panel"
              onKeyDown={(e) => {
                if (e.key !== "Escape") e.stopPropagation();
              }}
            >
              <header>
                <strong>{isSubtitleSearch ? tr("搜索字幕") : isQuality ? tr("画质") : isSub ? tr("字幕") : tr("音轨")}</strong>
                <button aria-label={tr("关闭面板")} onClick={() => setPanel(null)}>
                  <X size={18} />
                </button>
              </header>
              {isSub && subtitlesUrl && (
                <div className="movie-track-options">
                  <button type="button" onClick={() => setPanel("subtitle-search")}>{tr("搜索字幕")}</button>
                </div>
              )}
              {isSubtitleSearch && subtitlesUrl ? (
                <>
                  <button type="button" onClick={() => setPanel("subtitle")}>{tr("返回字幕列表")}</button>
                  <SubtitleSearch key={subtitlesUrl} url={subtitlesUrl} onDownloaded={(track) => {
                    client.setQueryData<Track[]>(["media-tracks", url], (current = []) =>
                      [...current.filter((entry) => entry.id !== track.id), track]);
                    void client.invalidateQueries({ queryKey: ["media-tracks", url] });
                    setCaption(track.id);
                    setPanel("subtitle");
                  }} />
                </>
              ) : isQuality ? (
                <div className="movie-track-options">
                  {qualityOptions.map((option) => (
                    <button
                      key={option.id}
                      aria-pressed={option.id === quality}
                      onClick={() => {
                        setPanel(null);
                        if (option.id !== quality) onQualityChange?.(option.id);
                      }}
                    >
                      <span>
                        <strong>{qualityTitle(option, tr)}</strong>
                        <small>{qualityDetail(option, streams, tr)}</small>
                      </span>
                      <Check />
                    </button>
                  ))}
                </div>
              ) : tracks.isPending ? (
                <p>{tr("正在读取轨道…")}</p>
              ) : tracks.isError ? (
                <button onClick={() => tracks.refetch()}>{tr("读取轨道失败，点击重试")}</button>
              ) : (
                <div className="movie-track-options">
                  {isSub && (
                    <button
                      aria-pressed={!sub}
                      onClick={() => setCaption("")}
                    >
                      {tr("关闭字幕")}
                      <Check />
                    </button>
                  )}
                  {list.map((track, i) => (
                    <button
                      key={track.id}
                      aria-pressed={track.id === (isSub ? sub?.id : displayedAudio)}
                      onClick={() => {
                        if (isSub) {
                          setCaption(track.id);
                        } else {
                          setSelected(track.id === primary?.id && !automatic ? "" : track.id);
                          setFailure("");
                        }
                      }}
                    >
                      {label(track, i, tr)}
                      <Check />
                    </button>
                  ))}
                  {list.length === 0 && <p>{isSub ? tr("未找到内嵌或同名外挂字幕") : tr("未找到音轨")}</p>}
                </div>
              )}
              {isSub && sub && (
                <div className="movie-track-style">
                  <label>
                    {tr("大小")}
                    <input
                      type="range"
                      aria-label={tr("字幕大小")}
                      min="60"
                      max="160"
                      step="5"
                      value={style.size}
                      onChange={(e) => changeStyle({ size: +e.target.value })}
                    />
                    <output>{style.size}%</output>
                  </label>
                  <label>
                    {tr("位置")}
                    <input
                      type="range"
                      aria-label={tr("字幕位置")}
                      min="2"
                      max="40"
                      value={style.lift}
                      onChange={(e) => changeStyle({ lift: +e.target.value })}
                    />
                    <output>{style.lift}%</output>
                  </label>
                  <label>
                    {tr("延迟")}
                    <input
                      type="range"
                      aria-label={tr("字幕延迟")}
                      min="-10"
                      max="10"
                      step="0.1"
                      value={delay}
                      onChange={(e) => setDelay(+e.target.value)}
                    />
                    <output>{delay.toFixed(1)}{tr(" 秒")}</output>
                  </label>
                  {!sub.bitmap && (
                    <div>
                      <label>
                        {tr("颜色")}
                        <input
                          type="color"
                          aria-label={tr("字幕颜色")}
                          value={style.color}
                          onChange={(e) => changeStyle({ color: e.target.value })}
                        />
                      </label>
                      <label>
                        <input
                          type="checkbox"
                          checked={style.shade}
                          onChange={(e) => changeStyle({ shade: e.target.checked })}
                        />
                        {tr("深色底")}
                      </label>
                    </div>
                  )}
                  <button
                    onClick={() => {
                      changeStyle(defaults);
                      setDelay(0);
                    }}
                  >
                    {tr("恢复默认设置")}
                  </button>
                </div>
              )}
            </div>
          )}
        </>,
        $player
      )}
    </>
  );
}
