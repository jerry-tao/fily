import { fetchResponse } from "@/lib/api-client";

const block = 20;

// The original video remains the playback clock. Only the chosen audio is
// decoded in short blocks when the browser can't switch tracks itself.
export class TrackAudio {
  private context?: AudioContext;
  private original?: MediaElementAudioSourceNode;
  private gain?: GainNode;
  private stop?: () => void;

  constructor(private video: HTMLVideoElement) {}

  select(url: string, failed: () => void) {
    this.stop?.();
    this.stop = undefined;
    if (!url) return;

    const video = this.video;
    const ctx = (this.context ??= new AudioContext());
    const original = (this.original ??= ctx.createMediaElementSource(video));
    const gain = (this.gain ??= ctx.createGain());
    original.disconnect();
    gain.connect(ctx.destination);
    const controller = new AbortController();
    const { signal } = controller;
    const buffers = new Map<number, AudioBuffer>();
    const sources = new Map<number, AudioBufferSourceNode>();
    const requests = new Map<number, AbortController>();
    let waiting = video.readyState < 3;
    let anchor = 0;
    let speed = 0;

    const silence = () => {
      for (const node of sources.values()) node.stop();
      sources.clear();
      speed = 0;
    };
    const abortPending = () => {
      for (const pending of requests.values()) pending.abort();
      requests.clear();
    };
    const load = async (start: number) => {
      const pending = new AbortController();
      requests.set(start, pending);
      try {
        const res = await fetchResponse(
          url + (url.includes("?") ? "&start=" : "?start=") + start,
          { signal: pending.signal },
        );
        const audio = await ctx.decodeAudioData(await res.arrayBuffer());
        if (!pending.signal.aborted) {
          buffers.set(start, audio);
          update();
        }
      } catch {
        if (!pending.signal.aborted) {
          this.select("", failed);
          failed();
        }
      } finally {
        if (requests.get(start) === pending) requests.delete(start);
      }
    };
    const update = () => {
      if (
        signal.aborted ||
        video.paused ||
        video.ended ||
        waiting ||
        video.seeking ||
        video.playbackRate <= 0
      ) {
        silence();
        return;
      }
      const t = video.currentTime;
      const now = ctx.currentTime;
      if (speed !== video.playbackRate || Math.abs((now - anchor) * speed - t) > 0.12) {
        silence();
        speed = video.playbackRate;
        anchor = now - t / speed;
      }
      const current = Math.floor(t / block) * block;
      for (const start of buffers.keys()) {
        if (start < current || start > current + block) buffers.delete(start);
      }
      for (const start of sources.keys()) {
        if (start < current) sources.delete(start);
      }
      for (const start of [current, current + block]) {
        if (start >= video.duration || start - t > Math.min(15, 5 * speed)) continue;
        if (sources.has(start) || (requests.has(start) && !buffers.has(start))) continue;
        const buffer = buffers.get(start);
        if (!buffer) {
          void load(start);
          continue;
        }
        // Discard the encoder lead-in included by TrackData after block zero.
        const lead = Math.min(1, start);
        const offset = lead + Math.max(0, t - start);
        if (offset >= buffer.duration) continue;
        const node = ctx.createBufferSource();
        node.buffer = buffer;
        node.playbackRate.value = speed;
        node.connect(gain);
        node.start(
          Math.max(now, anchor + start / speed),
          offset,
          Math.min(block + lead, buffer.duration) - offset
        );
        sources.set(start, node);
      }
    };
    const volume = () => {
      gain.gain.value = video.muted ? 0 : video.volume;
    };
    const resume = () => {
      if (ctx.state === "suspended") void ctx.resume();
    };
    const listen = (name: string, fn: () => void) => video.addEventListener(name, fn, { signal });
    listen("volumechange", volume);
    listen("playing", () => {
      waiting = false;
      resume();
      update();
    });
    listen("waiting", () => {
      waiting = true;
      silence();
    });
    listen("seeking", () => {
      silence();
      abortPending();
    });
    listen("seeked", () => {
      waiting = video.readyState < 3;
      update();
    });
    for (const event of ["pause", "ended", "ratechange", "timeupdate"]) listen(event, update);
    document.addEventListener("pointerdown", resume, { signal });
    document.addEventListener("keydown", resume, { signal });
    this.stop = () => {
      controller.abort();
      abortPending();
      silence();
      gain.disconnect();
      original.connect(ctx.destination);
    };
    volume();
    resume();
    update();
  }

  destroy() {
    this.stop?.();
    if (this.context) void this.context.close();
  }
}
