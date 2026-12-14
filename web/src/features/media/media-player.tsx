"use client";

import { useTranslation } from "@/i18n/provider";
import { useEffect, useRef, useState } from "react";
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

export function VideoPlayer({
  src,
  tracksUrl,
  title,
  missingMessage = "文件已不存在，请刷新媒体库。",
}: {
  src: string;
  tracksUrl: string;
  title: string;
  missingMessage?: string;
}) {
  const tr = useTranslation();
  const resume = useRef<{ src: string; time: number; paused: boolean; rate: number; muted: boolean }>(null);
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
      }
    };
  }, [src, title, missingMessage, attempt, tr.locale]);

  return (
    <>
      <div ref={container} className="media-player" role="region" aria-label={title + tr(" 播放器")} />
      {instance && <TrackControls art={instance} tracksUrl={tracksUrl} />}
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

export function MediaPlayer({ id, title }: { id: string; title: string }) {
  return <VideoPlayer src={asset(id, "file")} tracksUrl={asset(id, "tracks")} title={title} />;
}
