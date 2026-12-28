"use client";

import { useTranslation } from "@/i18n/provider";
import { useQuery } from "@tanstack/react-query";
import { FastForward, Info, Rewind, SkipBack, SkipForward, X } from "lucide-react";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import type Artplayer from "artplayer";
import type HlsType from "hls.js";
import { request } from "@/lib/api-client";
import { asset } from "./api";
import { TrackControls, type StreamCatalog, type TrackSummary } from "./track-controls";
import "./media-player.css";

async function playbackProblem(
  src: string,
  code: number | undefined,
  missingMessage: string,
  signal: AbortSignal,
  isTranscode: boolean,
) {
  const response = await fetch(src, { method: "HEAD", cache: "no-store", signal });
  switch (response.status) {
    case 401:
      return "登录已过期，请重新登录。";
    case 404:
      return missingMessage;
    case 503:
      return "来源离线，请检查挂载后重试。";
  }
  if (!response.ok) return "读取文件失败，请重试。";
  if (isTranscode) {
    return code === MediaError.MEDIA_ERR_NETWORK
      ? "网络连接中断，请重试。"
      : "转码播放失败，请重试或切换其他画质。";
  }
  return code === MediaError.MEDIA_ERR_NETWORK
    ? "网络连接中断，请重试。"
    : "当前浏览器无法播放此文件，可下载原文件。";
}

const SEEK_SECONDS = 30;

function formatClock(seconds: number) {
  if (!Number.isFinite(seconds) || seconds <= 0) return "00:00";
  const total = Math.floor(seconds);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  const pad = (n: number) => String(n).padStart(2, "0");
  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
}

function formatBitrateMbps(bps?: number) {
  if (!bps || !Number.isFinite(bps) || bps <= 0) return "-";
  const mbps = bps / 1_000_000;
  return mbps >= 1 ? `${mbps.toFixed(1)} Mbps` : `${Math.round(bps / 1000)} Kbps`;
}

function bufferedAheadSeconds(video: HTMLVideoElement) {
  const now = video.currentTime;
  if (!Number.isFinite(now)) return 0;
  const ranges = video.buffered;
  for (let i = 0; i < ranges.length; i += 1) {
    const start = ranges.start(i);
    const end = ranges.end(i);
    if (start <= now + 1 && end >= now) {
      return Math.max(0, end - now);
    }
  }
  return 0;
}

function canDirectPlayCodec(videoCodec?: string): boolean {
  if (!videoCodec || typeof document === "undefined") return true;
  const codec = videoCodec.toLowerCase();
  if (codec === "h264" || codec === "avc1") return true;
  const video = document.createElement("video");
  switch (codec) {
    case "hevc":
    case "h265":
      return Boolean(
        video.canPlayType('video/mp4; codecs="hvc1.1.6.L93.B0"') ||
          video.canPlayType('video/mp4; codecs="hev1.1.6.L93.B0"'),
      );
    case "vp9":
      return Boolean(video.canPlayType('video/webm; codecs="vp9"'));
    case "vp8":
      return Boolean(video.canPlayType('video/webm; codecs="vp8"'));
    case "av1":
      return Boolean(video.canPlayType('video/mp4; codecs="av01.0.04M.08"'));
    case "mpeg2video":
    case "mpeg4":
    case "msmpeg4v3":
    case "wmv1":
    case "wmv2":
    case "wmv3":
    case "vc1":
    case "rv30":
    case "rv40":
    case "flv1":
    case "mjpeg":
      return false;
    default:
      return true;
  }
}

function PlaybackControls({
  container,
  showEpisodeControls,
  prevEpisodeUrl,
  nextEpisodeUrl,
  onNavigate,
  onSeek,
}: {
  container: HTMLElement;
  showEpisodeControls?: boolean;
  prevEpisodeUrl?: string;
  nextEpisodeUrl?: string;
  onNavigate: (url: string) => void;
  onSeek: (delta: number) => void;
}) {
  const tr = useTranslation();
  return createPortal(
    <>
      {showEpisodeControls && (
        <button
          type="button"
          className="movie-playback-button"
          data-control="prev"
          aria-label={tr("上一集")}
          title={tr("上一集")}
          disabled={!prevEpisodeUrl}
          onClick={() => {
            if (prevEpisodeUrl) onNavigate(prevEpisodeUrl);
          }}
        >
          <SkipBack size={18} />
        </button>
      )}
      <button
        type="button"
        className="movie-playback-button"
        data-control="rewind"
        aria-label={tr("快退 30 秒")}
        title={tr("快退 30 秒")}
        onClick={() => onSeek(-SEEK_SECONDS)}
      >
        <Rewind size={18} />
      </button>
      <button
        type="button"
        className="movie-playback-button"
        data-control="forward"
        aria-label={tr("快进 30 秒")}
        title={tr("快进 30 秒")}
        onClick={() => onSeek(SEEK_SECONDS)}
      >
        <FastForward size={18} />
      </button>
      {showEpisodeControls && (
        <button
          type="button"
          className="movie-playback-button"
          data-control="next"
          aria-label={tr("下一集")}
          title={tr("下一集")}
          disabled={!nextEpisodeUrl}
          onClick={() => {
            if (nextEpisodeUrl) onNavigate(nextEpisodeUrl);
          }}
        >
          <SkipForward size={18} />
        </button>
      )}
    </>,
    container,
  );
}

function PlayerTopOverlay({
  art,
  title,
  subtitle,
  streams,
  quality,
  isTranscode,
  trackSummary,
  infoOpen,
  onToggleInfo,
  onCloseInfo,
}: {
  art: Artplayer;
  title: string;
  subtitle?: string;
  streams?: StreamCatalog;
  quality: string;
  isTranscode: boolean;
  trackSummary?: TrackSummary;
  infoOpen: boolean;
  onToggleInfo: () => void;
  onCloseInfo: () => void;
}) {
  const tr = useTranslation();
  const panelRef = useRef<HTMLDivElement>(null);
  const buttonRef = useRef<HTMLButtonElement>(null);
  const [, setTick] = useState(0);

  useEffect(() => {
    if (!infoOpen) return;
    const bump = () => setTick((n) => n + 1);
    const interval = window.setInterval(bump, 1000);
    const video = art.video;
    video.addEventListener("loadedmetadata", bump);
    video.addEventListener("resize", bump);
    video.addEventListener("ratechange", bump);

    const closeOutside = (e: PointerEvent) => {
      if (
        e.target instanceof Node &&
        !panelRef.current?.contains(e.target) &&
        !buttonRef.current?.contains(e.target)
      ) {
        onCloseInfo();
      }
    };
    const onEscape = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        onCloseInfo();
      }
    };
    document.addEventListener("pointerdown", closeOutside, true);
    document.addEventListener("keydown", onEscape, true);

    return () => {
      window.clearInterval(interval);
      video.removeEventListener("loadedmetadata", bump);
      video.removeEventListener("resize", bump);
      video.removeEventListener("ratechange", bump);
      document.removeEventListener("pointerdown", closeOutside, true);
      document.removeEventListener("keydown", onEscape, true);
    };
  }, [art, infoOpen, onCloseInfo]);

  const video = art.video;
  const activeOption = streams?.options.find((opt) => opt.id === quality);
  const qualityLabel = !isTranscode
    ? tr("原画")
    : quality === "compatible"
      ? tr("兼容转码")
      : activeOption?.label || quality;
  const engineText = isTranscode
    ? `HLS · ${qualityLabel}`
    : `${tr("HTML5 原生")} · ${qualityLabel}`;
  const transport = isTranscode ? "HLS" : tr("HTTP 直连");
  const bitrate = activeOption?.bitrate || streams?.bitrate;
  const resW = video.videoWidth || activeOption?.width || streams?.width || 0;
  const resH = video.videoHeight || activeOption?.height || streams?.height || 0;
  const resText = resW > 0 && resH > 0 ? `${resW}×${resH}` : tr("加载中");
  const vCodec = isTranscode
    ? "H264"
    : streams?.videoCodec
      ? streams.videoCodec.toUpperCase()
      : "-";
  const playbackQuality =
    typeof video.getVideoPlaybackQuality === "function"
      ? video.getVideoPlaybackQuality()
      : undefined;
  const droppedText =
    playbackQuality && playbackQuality.totalVideoFrames > 0
      ? ` · ${tr("丢帧")} ${playbackQuality.droppedVideoFrames}/${playbackQuality.totalVideoFrames}`
      : "";
  const audioText =
    trackSummary?.audioSummary ||
    (isTranscode ? "AAC" : streams?.audioCodec ? streams.audioCodec.toUpperCase() : "-");
  const subtitleText = trackSummary?.subtitleSummary || "-";
  const bufferedAhead = bufferedAheadSeconds(video);
  const duration = Number.isFinite(video.duration) && video.duration > 0
    ? video.duration
    : (streams?.duration ?? 0);

  return createPortal(
    <>
      <div className={`movie-top-bar${infoOpen ? " is-pinned" : ""}`}>
        <div className="movie-top-title">
          <strong title={title}>{title}</strong>
          {subtitle && <span title={subtitle}>{subtitle}</span>}
        </div>
        <button
          ref={buttonRef}
          type="button"
          className="movie-info-button"
          aria-label={tr("播放详情")}
          title={tr("播放详情")}
          aria-expanded={infoOpen}
          data-active={infoOpen}
          onClick={(e) => {
            e.stopPropagation();
            if (art.setting.show) art.setting.toggle();
            onToggleInfo();
          }}
        >
          <Info size={18} />
        </button>
      </div>
      {infoOpen && (
        <div
          ref={panelRef}
          role="dialog"
          aria-label={tr("播放详情")}
          className="movie-info-panel"
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => {
            if (e.key !== "Escape") e.stopPropagation();
          }}
        >
          <header>
            <strong>{tr("播放详情")}</strong>
            <button type="button" aria-label={tr("关闭面板")} onClick={onCloseInfo}>
              <X size={16} />
            </button>
          </header>
          <dl className="movie-info-list">
            <div>
              <dt>{tr("引擎")}</dt>
              <dd>{engineText}</dd>
            </div>
            <div>
              <dt>{tr("协议")}</dt>
              <dd>{transport} · {tr("码率")} {formatBitrateMbps(bitrate)}</dd>
            </div>
            <div>
              <dt>{tr("画面")}</dt>
              <dd>{resText} · [{vCodec}]{droppedText}</dd>
            </div>
            <div>
              <dt>{tr("音频")}</dt>
              <dd>{audioText}</dd>
            </div>
            <div>
              <dt>{tr("字幕")}</dt>
              <dd>{subtitleText}</dd>
            </div>
            <div>
              <dt>{tr("缓冲")}</dt>
              <dd>
                +{bufferedAhead.toFixed(1)}s · {video.playbackRate}x · {formatClock(video.currentTime)} / {formatClock(duration)}
              </dd>
            </div>
          </dl>
        </div>
      )}
    </>,
    art.template.$player,
  );
}

export function VideoPlayer({
  src,
  tracksUrl,
  subtitlesUrl,
  streamsUrl,
  hlsUrl,
  title,
  subtitle,
  missingMessage = "文件已不存在，请刷新媒体库。",
  showEpisodeControls = false,
  prevEpisodeUrl,
  nextEpisodeUrl,
  initialTime,
  onProgress,
}: {
  src: string;
  tracksUrl: string;
  subtitlesUrl?: string;
  streamsUrl?: string;
  hlsUrl?: (quality: string) => string;
  title: string;
  subtitle?: string;
  missingMessage?: string;
  showEpisodeControls?: boolean;
  prevEpisodeUrl?: string;
  nextEpisodeUrl?: string;
  initialTime?: number;
  onProgress?: (position: number, duration: number, keepalive?: boolean) => void;
}) {
  const tr = useTranslation();
  const router = useRouter();
  const resume = useRef<{ src: string; time: number; paused: boolean; rate: number; muted: boolean }>(null);
  const initialTimeRef = useRef(initialTime);
  const initialTimeAppliedSrc = useRef<string | null>(null);
  const onProgressRef = useRef(onProgress);
  const nextEpisodeUrlRef = useRef(nextEpisodeUrl);
  const routerRef = useRef(router);
  const hlsUrlRef = useRef(hlsUrl);

  useEffect(() => {
    initialTimeRef.current = initialTime;
  }, [initialTime]);
  useEffect(() => {
    onProgressRef.current = onProgress;
  }, [onProgress]);
  useEffect(() => {
    nextEpisodeUrlRef.current = nextEpisodeUrl;
  }, [nextEpisodeUrl]);
  useEffect(() => {
    routerRef.current = router;
  }, [router]);
  useEffect(() => {
    hlsUrlRef.current = hlsUrl;
  }, [hlsUrl]);

  const playerRef = useRef<Artplayer>(null);
  const [instance, setInstance] = useState<Artplayer>();
  const container = useRef<HTMLDivElement>(null);
  const [problemState, setProblemState] = useState<{ src: string; message: string }>({
    src,
    message: "",
  });
  const [attempt, setAttempt] = useState(0);
  const [qualityState, setQualityState] = useState<{
    src: string;
    selectedQuality: string | null;
    directPlayFailed: boolean;
  }>({
    src,
    selectedQuality: null,
    directPlayFailed: false,
  });
  const [infoOpen, setInfoOpen] = useState(false);
  const [trackSummary, setTrackSummary] = useState<TrackSummary>();

  const problem = problemState.src === src ? problemState.message : "";
  const selectedQuality = qualityState.src === src ? qualityState.selectedQuality : null;
  const directPlayFailed = qualityState.src === src ? qualityState.directPlayFailed : false;

  const setProblem = useCallback(
    (message: string) => {
      setProblemState({ src, message });
    },
    [src],
  );

  const streams = useQuery({
    queryKey: ["media-streams", streamsUrl],
    enabled: Boolean(streamsUrl),
    queryFn: ({ signal }) => request<StreamCatalog>(streamsUrl!, { signal }),
    retry: false,
    staleTime: 60_000,
  });

  const streamsDataRef = useRef<StreamCatalog | undefined>(undefined);
  useEffect(() => {
    streamsDataRef.current = streams.data;
  }, [streams.data]);

  const codecUnsupported = Boolean(
    streams.data?.transcodeAvailable &&
      hlsUrl &&
      !canDirectPlayCodec(streams.data.videoCodec),
  );
  const originUnsupported = directPlayFailed || codecUnsupported;
  const quality =
    selectedQuality ??
    (originUnsupported && streams.data?.transcodeAvailable && hlsUrl ? "compatible" : "origin");

  const isTranscode = quality !== "origin" && Boolean(hlsUrl);
  const activeSrc = isTranscode && hlsUrl ? hlsUrl(quality) : src;

  // Effect 1: Create and own the Artplayer instance across episode/quality switches
  // so fullscreen state is preserved seamlessly.
  useEffect(() => {
    const target = container.current;
    if (!target) return;
    let cancelled = false;
    let art: Artplayer | undefined;

    import("artplayer")
      .then(({ default: Artplayer }) => {
        if (cancelled) return;
        // Fily diagnoses source failures and lets the viewer decide when to retry.
        Artplayer.RECONNECT_TIME_MAX = 0;

        art = new Artplayer({
          container: target,
          url: "",
          lang: tr.locale === "en" ? "en" : "zh-cn",
          theme: "#a3d59c",
          cssVar: { "--art-border-radius": "12px" },
          autoplay: false,
          playsInline: true,
          hotkey: true,
          setting: true,
          playbackRate: true,
          pip: Boolean(
            document.pictureInPictureEnabled ||
              "webkitSetPresentationMode" in HTMLVideoElement.prototype,
          ),
          fullscreen: Boolean(document.fullscreenEnabled),
          fullscreenWeb: !document.fullscreenEnabled,
        });
        playerRef.current = art;

        const currentArt = art;
        const { $player, $video, $bottom } = currentArt.template;
        let hideTimer: number | undefined;
        let overControls = false;

        const clearHideTimer = () => {
          if (hideTimer !== undefined) {
            window.clearTimeout(hideTimer);
            hideTimer = undefined;
          }
        };

        const canHide = () =>
          currentArt.playing &&
          !currentArt.setting.show &&
          !currentArt.isInput &&
          !overControls &&
          !$player.querySelector(".movie-track-panel") &&
          !$player.querySelector(".movie-info-panel");

        const scheduleHide = () => {
          clearHideTimer();
          hideTimer = window.setTimeout(() => {
            hideTimer = undefined;
            if (currentArt.controls.show && canHide()) {
              currentArt.controls.show = false;
            }
          }, Artplayer.CONTROL_HIDE_TIME);
        };

        const isOverControls = (event: PointerEvent) => {
          if (event.pointerType !== "mouse" || !(event.target instanceof Node)) return false;
          const controls = $bottom.querySelector(".art-controls");
          const progress = $bottom.querySelector(".art-progress");
          const topBar = $player.querySelector(".movie-top-bar");
          return Boolean(
            controls?.contains(event.target) ||
              progress?.contains(event.target) ||
              (topBar?.contains(event.target) && (event.target as Element).closest?.("button")),
          );
        };

        const onPointerMove = (event: PointerEvent) => {
          overControls = isOverControls(event);
          if (currentArt.controls.show) scheduleHide();
        };

        const onPointerLeave = (event: PointerEvent) => {
          if (event.pointerType === "mouse") {
            overControls = false;
            if (currentArt.controls.show) scheduleHide();
          }
        };

        const onVideoClickCapture = (event: MouseEvent) => {
          if (!currentArt.controls.show) {
            event.preventDefault();
            event.stopPropagation();
            currentArt.controls.show = true;
          }
        };

        const onPlayerInteraction = () => {
          if (currentArt.controls.show) scheduleHide();
        };

        const onFullscreenChange = () => {
          overControls = false;
          if (currentArt.controls.show) scheduleHide();
        };

        $player.addEventListener("pointermove", onPointerMove);
        $player.addEventListener("pointerleave", onPointerLeave);
        $player.addEventListener("click", onPlayerInteraction);
        $video.addEventListener("click", onVideoClickCapture, true);
        currentArt.on("control", (show) => {
          if (show) scheduleHide();
          else clearHideTimer();
        });
        currentArt.on("play", () => scheduleHide());
        currentArt.on("video:play", () => scheduleHide());
        currentArt.on("pause", () => clearHideTimer());
        currentArt.on("setting", (show) => {
          if (show) clearHideTimer();
          else if (currentArt.controls.show) scheduleHide();
        });
        currentArt.on("fullscreen", onFullscreenChange);
        currentArt.on("fullscreenWeb", onFullscreenChange);
        currentArt.on("destroy", () => {
          clearHideTimer();
          $player.removeEventListener("pointermove", onPointerMove);
          $player.removeEventListener("pointerleave", onPointerLeave);
          $player.removeEventListener("click", onPlayerInteraction);
          $video.removeEventListener("click", onVideoClickCapture, true);
        });
        if (currentArt.controls.show) scheduleHide();

        setInstance(currentArt);
      })
      .catch((err) => {
        console.error("Failed to initialize video player:", err);
        if (!cancelled) setProblemState((prev) => ({ ...prev, message: "播放器加载失败，请重试。" }));
      });

    return () => {
      cancelled = true;
      if (art) {
        art.destroy();
        playerRef.current = null;
      }
      setInstance(undefined);
    };
  }, [tr.locale]);

  useEffect(() => {
    const art = playerRef.current;
    if (instance && art) {
      art.video.setAttribute("aria-label", title);
    }
  }, [instance, title]);

  // Effect 2: Load or switch media source on the existing Artplayer instance.
  useEffect(() => {
    const art = playerRef.current;
    if (!instance || !art) return;
    const video = art.video;
    const controller = new AbortController();
    const { signal } = controller;
    const reportProgress = onProgressRef.current;
    let hls: HlsType | undefined;
    let started = false;
    let endedHandled = false;
    let lastSavedAt = 0;

    const saveProgress = (keepalive = false) => {
      if (!reportProgress) return;
      const { currentTime, duration } = video;
      if (!started && currentTime <= 0) return;
      lastSavedAt = Date.now();
      reportProgress(currentTime, Number.isFinite(duration) ? duration : 0, keepalive);
    };

    const onPageHide = () => saveProgress(true);
    window.addEventListener("pagehide", onPageHide);

    async function reportError(code?: number) {
      if (
        !isTranscode &&
        hlsUrlRef.current &&
        streamsDataRef.current?.transcodeAvailable &&
        code !== MediaError.MEDIA_ERR_NETWORK
      ) {
        const probe = await fetch(src, { method: "HEAD", cache: "no-store", signal }).catch(
          () => null,
        );
        if (!signal.aborted && probe?.ok) {
          setQualityState({ src, selectedQuality: null, directPlayFailed: true });
          setProblemState({ src, message: "" });
          return;
        }
      }
      const message = await playbackProblem(src, code, missingMessage, signal, isTranscode).catch(
        () => "网络连接中断，请重试。",
      );
      if (!signal.aborted) setProblemState({ src, message });
    }

    const previous = resume.current;
    const sameSource = previous?.src === src;
    let restoreTime: number | undefined;
    if (sameSource && previous.time > 0) {
      restoreTime = previous.time;
    } else if (
      !sameSource &&
      initialTimeAppliedSrc.current !== src &&
      initialTimeRef.current &&
      initialTimeRef.current > 0
    ) {
      restoreTime = initialTimeRef.current;
      initialTimeAppliedSrc.current = src;
    }
    const shouldAutoplay = sameSource ? !previous.paused : true;
    const desiredRate = previous ? previous.rate : video.playbackRate;
    const desiredMuted = previous ? previous.muted : video.muted;
    let usedHlsStartPosition = false;

    const applyPlaybackStateAndPlay = () => {
      video.muted = desiredMuted;
      if (Number.isFinite(desiredRate) && desiredRate > 0) {
        video.playbackRate = desiredRate;
      }
      if (!usedHlsStartPosition && restoreTime !== undefined && restoreTime > 0) {
        if (!Number.isFinite(video.duration) || restoreTime < video.duration - 1) {
          video.currentTime = restoreTime;
        }
      }
      if (shouldAutoplay) {
        void video.play().catch(() => {});
      }
    };

    video.addEventListener(
      "loadedmetadata",
      () => {
        applyPlaybackStateAndPlay();
      },
      { once: true, signal },
    );

    video.addEventListener(
      "play",
      () => {
        started = true;
        if (Date.now() - lastSavedAt > 2000) saveProgress();
      },
      { signal },
    );
    video.addEventListener(
      "pause",
      () => {
        saveProgress();
      },
      { signal },
    );
    video.addEventListener(
      "timeupdate",
      () => {
        if (Date.now() - lastSavedAt >= 10000) {
          started = true;
          saveProgress();
        }
      },
      { signal },
    );
    video.addEventListener(
      "ended",
      () => {
        started = true;
        saveProgress();
        if (!endedHandled && nextEpisodeUrlRef.current) {
          endedHandled = true;
          routerRef.current.push(nextEpisodeUrlRef.current);
        }
      },
      { signal },
    );
    video.addEventListener(
      "error",
      () => {
        if (!signal.aborted && video.getAttribute("src") !== "") {
          void reportError(video.error?.code);
        }
      },
      { signal },
    );

    if (isTranscode) {
      import("hls.js")
        .then(({ default: Hls }) => {
          if (signal.aborted) return;
          if (Hls.isSupported()) {
            usedHlsStartPosition = restoreTime !== undefined;
            video.removeAttribute("src");
            video.load();
            const hlsInstance = new Hls({
              startPosition: restoreTime ?? -1,
              maxBufferLength: 30,
              maxMaxBufferLength: 60,
            });
            hls = hlsInstance;
            hlsInstance.loadSource(activeSrc);
            hlsInstance.attachMedia(video);
            hlsInstance.on(Hls.Events.ERROR, (_event, data) => {
              if (data.fatal && !signal.aborted) {
                if (data.type === Hls.ErrorTypes.NETWORK_ERROR) {
                  void reportError(MediaError.MEDIA_ERR_NETWORK);
                } else {
                  void reportError(MediaError.MEDIA_ERR_DECODE);
                }
              }
            });
          } else if (video.canPlayType("application/vnd.apple.mpegurl")) {
            video.src = activeSrc;
            video.load();
          } else {
            void reportError(MediaError.MEDIA_ERR_SRC_NOT_SUPPORTED);
          }
        })
        .catch((err) => {
          console.error("Failed to load hls.js:", err);
          if (!signal.aborted) setProblemState({ src, message: "播放器加载失败，请重试。" });
        });
    } else {
      video.src = activeSrc;
      video.load();
    }

    return () => {
      window.removeEventListener("pagehide", onPageHide);
      controller.abort();
      saveProgress(true);
      const { currentTime, paused, playbackRate, muted } = video;
      resume.current = { src, time: currentTime, paused, rate: playbackRate, muted };
      if (hls) {
        hls.destroy();
        hls = undefined;
      }
    };
  }, [instance, activeSrc, isTranscode, src, missingMessage, attempt]);

  return (
    <>
      <div ref={container} className="media-player" role="region" aria-label={title + tr(" 播放器")} />
      {instance && (
        <>
          <PlayerTopOverlay
            art={instance}
            title={title}
            subtitle={subtitle}
            streams={streams.data}
            quality={quality}
            isTranscode={isTranscode}
            trackSummary={trackSummary}
            infoOpen={infoOpen}
            onToggleInfo={() => setInfoOpen((open) => !open)}
            onCloseInfo={() => setInfoOpen(false)}
          />
          <PlaybackControls
            container={instance.template.$controlsLeft}
            showEpisodeControls={showEpisodeControls}
            prevEpisodeUrl={prevEpisodeUrl}
            nextEpisodeUrl={nextEpisodeUrl}
            onNavigate={(url) => routerRef.current.push(url)}
            onSeek={(delta) => {
              const current = playerRef.current;
              if (!current) return;
              if (delta < 0) current.backward = -delta;
              else current.forward = delta;
            }}
          />
          <TrackControls
            art={instance}
            tracksUrl={tracksUrl}
            subtitlesUrl={subtitlesUrl}
            streams={streams.data}
            quality={quality}
            originUnsupported={originUnsupported}
            onQualityChange={(next) => {
              setProblem("");
              setQualityState((prev) => ({
                src,
                selectedQuality: next,
                directPlayFailed: prev.src === src ? prev.directPlayFailed : false,
              }));
            }}
            onTrackSummaryChange={setTrackSummary}
          />
        </>
      )}
      {problem && (
        <p className="error-box" role="alert">
          {tr.message(problem)}{" "}
          {!isTranscode && streams.data?.transcodeAvailable && hlsUrl && (
            <button
              className="btn primary"
              onClick={() => {
                setProblem("");
                setQualityState({
                  src,
                  selectedQuality: "compatible",
                  directPlayFailed: true,
                });
              }}
            >
              {tr("切换兼容转码")}
            </button>
          )}{" "}
          <button
            className="btn"
            onClick={() => {
              setProblem("");
              setAttempt((value) => value + 1);
            }}
          >
            {tr("重试")}
          </button>
        </p>
      )}
    </>
  );
}

export function MediaPlayer({
  id,
  title,
  subtitle,
  showEpisodeControls,
  prevEpisodeUrl,
  nextEpisodeUrl,
  initialTime,
  onProgress,
}: {
  id: string;
  title: string;
  subtitle?: string;
  showEpisodeControls?: boolean;
  prevEpisodeUrl?: string;
  nextEpisodeUrl?: string;
  initialTime?: number;
  onProgress?: (position: number, duration: number, keepalive?: boolean) => void;
}) {
  return (
    <VideoPlayer
      src={asset(id, "file")}
      tracksUrl={asset(id, "tracks")}
      subtitlesUrl={asset(id, "subtitles")}
      streamsUrl={asset(id, "streams")}
      hlsUrl={(quality) => asset(id, "hls/" + encodeURIComponent(quality) + "/index.m3u8")}
      title={title}
      subtitle={subtitle}
      showEpisodeControls={showEpisodeControls}
      prevEpisodeUrl={prevEpisodeUrl}
      nextEpisodeUrl={nextEpisodeUrl}
      initialTime={initialTime}
      onProgress={onProgress}
    />
  );
}
