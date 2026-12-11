"use client";

import Image from "next/image";
import {
  Film,
  ImageOff,
  CircleDot, Info, ZoomIn, ZoomOut, Volume2, VolumeX,
  ChevronLeft,
  ChevronRight,
} from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type PointerEvent, type ReactNode } from "react";
import { Dialog } from "@/components/workspace";
import { mediaUrl, type Photo } from "./api";
import { PhotoInfo } from "./photo-info";
import { PhotoFaceOverlay } from "./photo-face-overlay";
import { usePhotoFaces } from "./people-api";

export function Thumbnail({ photo }: { photo: Pick<Photo, "id" | "video"> }) {
  const [failed, setFailed] = useState(false);
  if (photo.video || failed) {
    const Icon = photo.video ? Film : ImageOff;
    return (
      <span className="photo-fallback">
        <Icon size={30} />
      </span>
    );
  }
  return (
    <Image
      unoptimized
      fill
      sizes="240px"
      src={mediaUrl(photo, true)}
      alt=""
      onError={() => setFailed(true)}
    />
  );
}

type Motion = "still" | "starting" | "playing" | "failed";
const zoomSteps = [1, 1.5, 2, 3];

function Media({ photo, info, showFaces }: { photo: Photo; info: ReactNode; showFaces: boolean }) {
  const viewport = useRef<HTMLDivElement>(null);
  const video = useRef<HTMLVideoElement>(null);
  const wantsMotion = useRef(false);
  const frame = useRef<number | null>(null);
  const gesture = useRef<{ id: number; x: number; y: number; left: number; top: number } | null>(null);
  const playAttempt = useRef(0);
  const [motion, setMotion] = useState<Motion>("still");
  const [failed, setFailed] = useState(false);
  const [muted, setMuted] = useState(true);
  const [step, setStep] = useState(0);
  const [imageSize, setImageSize] = useState<{ width: number; height: number } | null>(null);
  const showMarks = showFaces && !photo.video && !failed;
  const faces = usePhotoFaces(photo.id, showMarks);
  const scale = zoomSteps[step];
  const live = photo.live && !photo.video;
  const active = motion === "starting" || motion === "playing";

  useLayoutEffect(() => {
    const box = viewport.current;
    if (box) box.scrollTo((box.scrollWidth - box.clientWidth) / 2, (box.scrollHeight - box.clientHeight) / 2);
  }, [step]);

  useEffect(() => {
    const clip = video.current;
    return () => {
      wantsMotion.current = false;
      if (clip && frame.current !== null) clip.cancelVideoFrameCallback(frame.current);
      clip?.pause();
    };
  }, []);

  function stop(next: Motion = "still") {
    wantsMotion.current = false;
    playAttempt.current++;
    if (video.current && frame.current !== null) video.current.cancelVideoFrameCallback(frame.current);
    frame.current = null;
    video.current?.pause();
    setMotion(next);
  }

  function play() {
    const clip = video.current;
    if (!clip || wantsMotion.current) return;
    wantsMotion.current = true;
    const attempt = ++playAttempt.current;
    setMotion("starting");
    if (clip.error) clip.load();
    clip.currentTime = 0;
    void clip.play().catch(() => {
      if (playAttempt.current === attempt && wantsMotion.current) stop("failed");
    });
  }

  function showFrame() {
    if (!wantsMotion.current || !video.current) return;
    const reveal = () => {
      frame.current = null;
      if (wantsMotion.current) setMotion("playing");
    };
    if (typeof video.current.requestVideoFrameCallback === "function") {
      if (frame.current !== null) video.current.cancelVideoFrameCallback(frame.current);
      frame.current = video.current.requestVideoFrameCallback(reveal);
    } else reveal();
  }

  function press(event: PointerEvent<HTMLDivElement>) {
    const box = viewport.current;
    if (!box || failed || photo.video || event.button !== 0 || !event.isPrimary) return;
    if (!live && scale === 1) return;
    gesture.current = { id: event.pointerId, x: event.clientX, y: event.clientY, left: box.scrollLeft, top: box.scrollTop };
    event.currentTarget.setPointerCapture(event.pointerId);
    if (live) play();
  }
  function drag(event: PointerEvent<HTMLDivElement>) {
    const start = gesture.current;
    if (!start || start.id !== event.pointerId || scale === 1) return;
    const dx = event.clientX - start.x;
    const dy = event.clientY - start.y;
    if (Math.abs(dx) + Math.abs(dy) > 5 && wantsMotion.current) stop();
    viewport.current?.scrollTo(start.left - dx, start.top - dy);
  }
  function release(event: PointerEvent<HTMLDivElement>) {
    if (gesture.current?.id !== event.pointerId) return;
    gesture.current = null;
    if (wantsMotion.current) stop();
  }

  return (
    <div className="preview-body">
      <div className="photo-stage">
        <div className="photo-viewport" ref={viewport}>
          <div className="preview-canvas" data-zoomed={scale > 1}
               style={{ width: scale * 100 + "%", height: scale * 100 + "%" }}
               onPointerDown={press} onPointerMove={drag} onPointerUp={release}
               onPointerCancel={release} onLostPointerCapture={release}>
            {failed ? (
              <div className="photo-unavailable" role="alert">
                <ImageOff size={28} /><p>无法预览这个文件</p>
                {photo.video ? <a className="btn" href={mediaUrl(photo)} download={photo.fileName}>下载视频</a>
                  : <button className="btn" onClick={() => setFailed(false)}>重试</button>}
              </div>
            ) : photo.video ? (
              <video className="preview-media" controls playsInline src={mediaUrl(photo)} preload="metadata" onError={() => setFailed(true)} />
            ) : (
              <Image className="preview-media" unoptimized fill priority draggable={false}
                     sizes="95vw" src={mediaUrl(photo)} alt={photo.fileName} onError={() => setFailed(true)}
                     onLoad={event => {
                       const { naturalWidth: width, naturalHeight: height } = event.currentTarget;
                       setImageSize({ width, height });
                     }} />
            )}
            {live && (
              <video ref={video} className="preview-media live-motion" data-visible={motion === "playing"}
                     aria-hidden="true" tabIndex={-1} playsInline muted={muted} preload="auto"
                     disablePictureInPicture disableRemotePlayback src={mediaUrl(photo, false, true)}
                     onPlaying={showFrame} onEnded={() => stop()}
                     onError={() => { if (wantsMotion.current) stop("failed"); }} />
            )}
            {showMarks && motion !== "playing" && imageSize && !!faces.data?.length && (
              <PhotoFaceOverlay faces={faces.data} {...imageSize} />
            )}
          </div>
        </div>
        {live && (
          <div className="live-tools">
            <button className="live-badge" aria-pressed={active}
                    aria-label={active ? "停止实况" : "播放实况"} title="点击播放一次，或按住照片播放"
                    onClick={() => active ? stop() : play()}>
              <CircleDot size={16} />实况
            </button>
            <button className="live-badge" aria-label={muted ? "打开实况声音" : "关闭实况声音"}
                    title={muted ? "打开声音" : "关闭声音"} onClick={() => setMuted(!muted)}>
              {muted ? <VolumeX size={16} /> : <Volume2 size={16} />}
            </button>
          </div>
        )}
        {motion === "failed" && <p className="live-error" role="status">实况片段无法播放，可点击「实况」重试。</p>}
        {showMarks && !active && !faces.data?.length && (
          <div className="photo-face-status" role="status">
            {faces.isError ? <>人脸标记加载失败 <button onClick={() => faces.refetch()}>重试</button></>
              : faces.isPending ? "正在读取人脸标记…" : "暂无人脸标记"}
          </div>
        )}
        {!photo.video && (
          <div className="zoom-tools" role="group" aria-label="照片缩放">
            <button aria-label="缩小" disabled={step === 0} onClick={() => setStep(step - 1)}><ZoomOut size={16} /></button>
            <button aria-label="适应窗口" title="适应窗口" onClick={() => setStep(0)}>{scale === 1 ? "适应" : scale + "×"}</button>
            <button aria-label="放大" disabled={step === zoomSteps.length - 1} onClick={() => setStep(step + 1)}><ZoomIn size={16} /></button>
          </div>
        )}
      </div>
      {info}
    </div>
  );
}

export function PhotoPreview({ photo, previous, next, close }: {
  photo: Photo; previous?: () => void; next?: () => void; close: () => void;
}) {
  const [infoOpen, setInfoOpen] = useState(() => window.matchMedia("(min-width: 721px)").matches);
  const [showFaces, setShowFaces] = useState(false);
  useEffect(() => {
    function navigate(event: KeyboardEvent) {
      if (event.target instanceof HTMLVideoElement || event.altKey || event.ctrlKey || event.metaKey) return;
      if (event.key === "ArrowLeft") { event.preventDefault(); previous?.(); }
      if (event.key === "ArrowRight") { event.preventDefault(); next?.(); }
    }
    window.addEventListener("keydown", navigate);
    return () => window.removeEventListener("keydown", navigate);
  }, [previous, next]);
  return (
    <Dialog title={`${photo.bucketName} / ${photo.fileName}`} className="photo-viewer" busy={false} close={close}>
      <Media key={photo.id} photo={photo} info={infoOpen && <PhotoInfo photo={photo} />} showFaces={showFaces} />
      <div className="preview-toolbar">
        <div className="actions">
          <button className="btn" aria-controls="photo-info" aria-expanded={infoOpen} onClick={() => setInfoOpen(!infoOpen)}>
            <Info size={16} />{infoOpen ? "收起信息" : "照片信息"}
          </button>
          {!photo.video && (
            <label className="btn photo-face-toggle">
              <input type="checkbox" role="switch" checked={showFaces} onChange={e => setShowFaces(e.target.checked)} />
              显示人脸
            </label>
          )}
        </div>
        <div className="actions">
          <button className="btn" disabled={!previous} onClick={previous}><ChevronLeft size={16} />上一项</button>
          <button className="btn" disabled={!next} onClick={next}>下一项<ChevronRight size={16} /></button>
        </div>
      </div>
    </Dialog>
  );
}
