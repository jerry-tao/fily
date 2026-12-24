"use client";

import { useTranslation } from "@/i18n/provider";
import { useQuery } from "@tanstack/react-query";
import { FastForward, Rewind, SkipBack, SkipForward } from "lucide-react";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import type Artplayer from "artplayer";
import { request } from "@/lib/api-client";
import { asset } from "./api";
import { TrackControls, type StreamCatalog } from "./track-controls";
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

export function VideoPlayer({
  src,
  tracksUrl,
  streamsUrl,
  hlsUrl,
  title,
  missingMessage = "文件已不存在，请刷新媒体库。",
  showEpisodeControls = false,
  prevEpisodeUrl,
  nextEpisodeUrl,
  initialTime,
  onProgress,
}: {
  src: string;
  tracksUrl: string;
  streamsUrl?: string;
  hlsUrl?: (quality: string) => string;
  title: string;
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
  const onProgressRef = useRef(onProgress);
  const nextEpisodeUrlRef = useRef(nextEpisodeUrl);
  const routerRef = useRef(router);
  useEffect(() => {
    onProgressRef.current = onProgress;
  }, [onProgress]);
  useEffect(() => {
    nextEpisodeUrlRef.current = nextEpisodeUrl;
  }, [nextEpisodeUrl]);
  useEffect(() => {
    routerRef.current = router;
  }, [router]);
  const playerRef = useRef<Artplayer>(null);
  const [instance, setInstance] = useState<Artplayer>();
  const container = useRef<HTMLDivElement>(null);
  const [problem, setProblem] = useState("");
  const [attempt, setAttempt] = useState(0);
  const [selectedQuality, setSelectedQuality] = useState<string | null>(null);
  const [directPlayFailed, setDirectPlayFailed] = useState(false);
  const hlsUrlRef = useRef(hlsUrl);
  useEffect(() => {
    hlsUrlRef.current = hlsUrl;
  }, [hlsUrl]);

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

  useEffect(() => {
    const target = container.current;
    if (!target) return;
    const controller = new AbortController();
    const { signal } = controller;
    let player: Artplayer | undefined;
    let started = false;
    let endedHandled = false;
    let lastSavedAt = 0;

    const saveProgress = (keepalive = false) => {
      if (!player || !onProgressRef.current) return;
      const { currentTime, duration } = player.video;
      if (!started && currentTime <= 0) return;
      lastSavedAt = Date.now();
      onProgressRef.current(currentTime, Number.isFinite(duration) ? duration : 0, keepalive);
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
        const probe = await fetch(src, { method: "HEAD", cache: "no-store", signal }).catch(() => null);
        if (!signal.aborted && probe?.ok) {
          setDirectPlayFailed(true);
          setSelectedQuality(null);
          setProblem("");
          setInstance(undefined);
          return;
        }
      }
      const message = await playbackProblem(src, code, missingMessage, signal, isTranscode).catch(
        () => "网络连接中断，请重试。",
      );
      if (!signal.aborted) setProblem(message);
    }

    const loadModules = isTranscode
      ? Promise.all([import("artplayer"), import("hls.js")]).then(([artMod, hlsMod]) => ({
          Artplayer: artMod.default,
          Hls: hlsMod.default,
        }))
      : import("artplayer").then((artMod) => ({
          Artplayer: artMod.default,
          Hls: undefined,
        }));

    loadModules.then(({ Artplayer, Hls }) => {
      if (signal.aborted) return;
      // Fily diagnoses source failures and lets the viewer decide when to retry.
      Artplayer.RECONNECT_TIME_MAX = 0;
      const previous = resume.current?.src === src ? resume.current : undefined;
      const restoreTime =
        previous && previous.time > 0
          ? previous.time
          : initialTimeRef.current && initialTimeRef.current > 0
            ? initialTimeRef.current
            : undefined;
      let usedHlsStartPosition = false;

      const art = new Artplayer({
        container: target,
        url: activeSrc,
        ...(isTranscode
          ? {
              type: "m3u8",
              customType: {
                m3u8(video: HTMLVideoElement, url: string, instanceArt: Artplayer) {
                  if (Hls?.isSupported()) {
                    usedHlsStartPosition = restoreTime !== undefined;
                    const hls = new Hls({
                      startPosition: restoreTime ?? -1,
                      maxBufferLength: 30,
                      maxMaxBufferLength: 60,
                    });
                    hls.loadSource(url);
                    hls.attachMedia(video);
                    hls.on(Hls.Events.ERROR, (_event, data) => {
                      if (data.fatal) {
                        if (data.type === Hls.ErrorTypes.NETWORK_ERROR) {
                          void reportError(MediaError.MEDIA_ERR_NETWORK);
                        } else {
                          void reportError(MediaError.MEDIA_ERR_DECODE);
                        }
                      }
                    });
                    instanceArt.on("destroy", () => {
                      hls.destroy();
                    });
                  } else if (video.canPlayType("application/vnd.apple.mpegurl")) {
                    video.src = url;
                  } else {
                    void reportError(MediaError.MEDIA_ERR_SRC_NOT_SUPPORTED);
                  }
                },
              },
            }
          : {}),
        lang: tr.locale === "en" ? "en" : "zh-cn",
        theme: "#a3d59c",
        cssVar: { "--art-border-radius": "12px" },
        autoplay: !previous || !previous.paused,
        playsInline: true,
        hotkey: true,
        setting: true,
        playbackRate: true,
        pip: Boolean(document.pictureInPictureEnabled || "webkitSetPresentationMode" in HTMLVideoElement.prototype),
        fullscreen: Boolean(document.fullscreenEnabled),
        fullscreenWeb: !document.fullscreenEnabled,
      });
      player = art;
      playerRef.current = art;
      const { $player, $video, $bottom } = art.template;
      let hideTimer: number | undefined;
      let overControls = false;

      const clearHideTimer = () => {
        if (hideTimer !== undefined) {
          window.clearTimeout(hideTimer);
          hideTimer = undefined;
        }
      };

      const canHide = () =>
        art.playing &&
        !art.setting.show &&
        !art.isInput &&
        !overControls &&
        !$player.querySelector(".movie-track-panel");

      const scheduleHide = () => {
        clearHideTimer();
        hideTimer = window.setTimeout(() => {
          hideTimer = undefined;
          if (art.controls.show && canHide()) {
            art.controls.show = false;
          }
        }, Artplayer.CONTROL_HIDE_TIME);
      };

      const isOverControls = (event: PointerEvent) => {
        if (event.pointerType !== "mouse" || !(event.target instanceof Node)) return false;
        const controls = $bottom.querySelector(".art-controls");
        const progress = $bottom.querySelector(".art-progress");
        return Boolean(controls?.contains(event.target) || progress?.contains(event.target));
      };

      const onPointerMove = (event: PointerEvent) => {
        overControls = isOverControls(event);
        if (art.controls.show) scheduleHide();
      };

      const onPointerLeave = (event: PointerEvent) => {
        if (event.pointerType === "mouse") {
          overControls = false;
          if (art.controls.show) scheduleHide();
        }
      };

      const onVideoClickCapture = (event: MouseEvent) => {
        if (!art.controls.show) {
          event.preventDefault();
          event.stopPropagation();
          art.controls.show = true;
        }
      };

      const onPlayerInteraction = () => {
        if (art.controls.show) scheduleHide();
      };

      const onFullscreenChange = () => {
        overControls = false;
        if (art.controls.show) scheduleHide();
      };

      $player.addEventListener("pointermove", onPointerMove);
      $player.addEventListener("pointerleave", onPointerLeave);
      $player.addEventListener("click", onPlayerInteraction);
      $video.addEventListener("click", onVideoClickCapture, true);
      art.on("control", (show) => {
        if (show) scheduleHide();
        else clearHideTimer();
      });
      art.on("play", () => {
        started = true;
        scheduleHide();
        if (Date.now() - lastSavedAt > 2000) saveProgress();
      });
      art.on("video:play", () => {
        started = true;
        scheduleHide();
        if (Date.now() - lastSavedAt > 2000) saveProgress();
      });
      art.on("pause", () => {
        clearHideTimer();
        saveProgress();
      });
      art.on("video:timeupdate", () => {
        if (Date.now() - lastSavedAt >= 10000) {
          started = true;
          saveProgress();
        }
      });
      art.on("video:ended", () => {
        started = true;
        saveProgress();
        if (!endedHandled && nextEpisodeUrlRef.current) {
          endedHandled = true;
          routerRef.current.push(nextEpisodeUrlRef.current);
        }
      });
      art.on("setting", (show) => {
        if (show) clearHideTimer();
        else if (art.controls.show) scheduleHide();
      });
      art.on("fullscreen", onFullscreenChange);
      art.on("fullscreenWeb", onFullscreenChange);
      art.on("destroy", () => {
        clearHideTimer();
        $player.removeEventListener("pointermove", onPointerMove);
        $player.removeEventListener("pointerleave", onPointerLeave);
        $player.removeEventListener("click", onPlayerInteraction);
        $video.removeEventListener("click", onVideoClickCapture, true);
      });
      if (art.controls.show) scheduleHide();

      // Artplayer builds its menus in the constructor. Restore the current
      // playback state when rebuilding them for another language or quality.
      if (previous) {
        art.video.muted = previous.muted;
        art.video.playbackRate = previous.rate;
        if (!usedHlsStartPosition && previous.time > 0) {
          art.once("video:loadedmetadata", () => { art.video.currentTime = previous.time; });
        }
      } else if (initialTimeRef.current && initialTimeRef.current > 0) {
        const seekTo = initialTimeRef.current;
        initialTimeRef.current = undefined;
        if (!usedHlsStartPosition) {
          art.once("video:loadedmetadata", () => {
            if (!Number.isFinite(art.video.duration) || seekTo < art.video.duration - 1) {
              art.video.currentTime = seekTo;
            }
          });
        }
      }
      setInstance(art);
      art.video.setAttribute("aria-label", title);
      art.once("video:error", () => void reportError(art.video.error?.code));
    }).catch((err) => {
      console.error("Failed to initialize video player:", err);
      if (!signal.aborted) setProblem("播放器加载失败，请重试。");
    });

    return () => {
      window.removeEventListener("pagehide", onPageHide);
      controller.abort();
      if (player) {
        saveProgress(true);
        const { currentTime, paused, playbackRate, muted } = player.video;
        resume.current = { src, time: currentTime, paused, rate: playbackRate, muted };
        player.destroy();
        playerRef.current = null;
      }
    };
  }, [activeSrc, isTranscode, src, title, missingMessage, attempt, tr.locale]);

  return (
    <>
      <div ref={container} className="media-player" role="region" aria-label={title + tr(" 播放器")} />
      {instance && (
        <>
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
            streams={streams.data}
            quality={quality}
            originUnsupported={originUnsupported}
            onQualityChange={(next) => {
              setProblem("");
              setInstance(undefined);
              setSelectedQuality(next);
            }}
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
                setInstance(undefined);
                setDirectPlayFailed(true);
                setSelectedQuality("compatible");
              }}
            >
              {tr("切换兼容转码")}
            </button>
          )}{" "}
          <button
            className="btn"
            onClick={() => {
              setProblem("");
              setInstance(undefined);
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
  showEpisodeControls,
  prevEpisodeUrl,
  nextEpisodeUrl,
  initialTime,
  onProgress,
}: {
  id: string;
  title: string;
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
      streamsUrl={asset(id, "streams")}
      hlsUrl={(quality) => asset(id, "hls/" + encodeURIComponent(quality) + "/index.m3u8")}
      title={title}
      showEpisodeControls={showEpisodeControls}
      prevEpisodeUrl={prevEpisodeUrl}
      nextEpisodeUrl={nextEpisodeUrl}
      initialTime={initialTime}
      onProgress={onProgress}
    />
  );
}
