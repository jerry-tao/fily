"use client";

import { useTranslation } from "@/i18n/provider";
import { RotateCcw, RotateCw, SkipBack, SkipForward } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import type Artplayer from "artplayer";
import { asset } from "./api";
import { TrackControls } from "./track-controls";
import "./media-player.css";

async function playbackProblem(
  src: string,
  code: number | undefined,
  missingMessage: string,
  signal: AbortSignal,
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
  return code === MediaError.MEDIA_ERR_NETWORK
    ? "网络连接中断，请重试。"
    : "当前浏览器无法播放此文件，可下载原文件。";
}

const SEEK_SECONDS = 30;

function PlaybackControls({
  container,
  showEpisodeControls,
  prevEpisodeUrl,
  nextEpisodeUrl,
  onSeek,
}: {
  container: HTMLElement;
  showEpisodeControls?: boolean;
  prevEpisodeUrl?: string;
  nextEpisodeUrl?: string;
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
            if (prevEpisodeUrl) window.location.assign(prevEpisodeUrl);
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
        <span className="movie-seek-icon" aria-hidden="true">
          <RotateCcw size={21} />
          <span>30</span>
        </span>
      </button>
      <button
        type="button"
        className="movie-playback-button"
        data-control="forward"
        aria-label={tr("快进 30 秒")}
        title={tr("快进 30 秒")}
        onClick={() => onSeek(SEEK_SECONDS)}
      >
        <span className="movie-seek-icon" aria-hidden="true">
          <RotateCw size={21} />
          <span>30</span>
        </span>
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
            if (nextEpisodeUrl) window.location.assign(nextEpisodeUrl);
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
  title,
  missingMessage = "文件已不存在，请刷新媒体库。",
  showEpisodeControls = false,
  prevEpisodeUrl,
  nextEpisodeUrl,
}: {
  src: string;
  tracksUrl: string;
  title: string;
  missingMessage?: string;
  showEpisodeControls?: boolean;
  prevEpisodeUrl?: string;
  nextEpisodeUrl?: string;
}) {
  const tr = useTranslation();
  const resume = useRef<{ src: string; time: number; paused: boolean; rate: number; muted: boolean }>(null);
  const playerRef = useRef<Artplayer>(null);
  const [instance, setInstance] = useState<Artplayer>();
  const container = useRef<HTMLDivElement>(null);
  const [problem, setProblem] = useState("");
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const target = container.current;
    if (!target) return;
    const controller = new AbortController();
    const { signal } = controller;
    let player: Artplayer | undefined;

    async function reportError(code?: number) {
      const message = await playbackProblem(src, code, missingMessage, signal).catch(() => "网络连接中断，请重试。");
      if (!signal.aborted) setProblem(message);
    }

    import("artplayer").then(({ default: Artplayer }) => {
      if (signal.aborted) return;
      // Fily diagnoses source failures and lets the viewer decide when to retry.
      Artplayer.RECONNECT_TIME_MAX = 0;
      const art = new Artplayer({
        container: target,
        url: src,
        lang: tr.locale === "en" ? "en" : "zh-cn",
        theme: "#a3d59c",
        cssVar: { "--art-border-radius": "12px" },
        autoplay: resume.current?.src !== src || !resume.current.paused,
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
      art.on("play", scheduleHide);
      art.on("video:play", scheduleHide);
      art.on("pause", clearHideTimer);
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
      // playback state when rebuilding them for another language.
      const previous = resume.current;
      if (previous?.src === src) {
        art.video.muted = previous.muted;
        art.video.playbackRate = previous.rate;
        art.once("video:loadedmetadata", () => { art.video.currentTime = previous.time; });
      }
      setInstance(art);
      art.video.setAttribute("aria-label", title);
      art.once("video:error", () => void reportError(art.video.error?.code));
    }).catch(() => {
      if (!signal.aborted) setProblem("播放器加载失败，请重试。");
    });

    return () => {
      controller.abort();
      if (player) {
        const { currentTime, paused, playbackRate, muted } = player.video;
        resume.current = { src, time: currentTime, paused, rate: playbackRate, muted };
        player.destroy();
        playerRef.current = null;
      }
    };
  }, [src, title, missingMessage, attempt, tr.locale]);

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
            onSeek={(delta) => {
              const current = playerRef.current;
              if (!current) return;
              if (delta < 0) current.backward = -delta;
              else current.forward = delta;
            }}
          />
          <TrackControls art={instance} tracksUrl={tracksUrl} />
        </>
      )}
      {problem && (
        <p className="error-box" role="alert">
          {tr.message(problem)}{" "}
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
}: {
  id: string;
  title: string;
  showEpisodeControls?: boolean;
  prevEpisodeUrl?: string;
  nextEpisodeUrl?: string;
}) {
  return (
    <VideoPlayer
      src={asset(id, "file")}
      tracksUrl={asset(id, "tracks")}
      title={title}
      showEpisodeControls={showEpisodeControls}
      prevEpisodeUrl={prevEpisodeUrl}
      nextEpisodeUrl={nextEpisodeUrl}
    />
  );
}
