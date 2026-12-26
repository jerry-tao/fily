"use client";

import { useTranslation } from "@/i18n/provider";
import { useState } from "react";
import Link from "next/link";
import Image from "next/image";
import { useRouter, useSearchParams } from "next/navigation";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Download, Play, Sparkles } from "lucide-react";
import { Loading, QueryError } from "@/components/workspace";
import { request } from "@/lib/api-client";
import {
  asset,
  base,
  detailUrl,
  numberLabel,
  playUrl,
  recordPlayback,
  type ApplyScrapeResult,
  type Detail,
  type MediaItem,
} from "./api";
import { Poster } from "./library";
import { MediaPlayer } from "./media-player";
import { MediaScrapeDialog } from "./scrape-dialog";

function Location({ data }: { data: Detail }) {
  const tr = useTranslation();
  const [copied, setCopied] = useState(false);
  const { item, source } = data;
  const relative = [source.path === "." ? "" : source.path, item.path]
    .filter(Boolean)
    .join("/");
  const dir = "/" + relative.split("/").slice(0, -1).join("/");
  const file = item.kind === "movie" || item.kind === "episode";
  return (
    <div className="media-location">
      <p>
        {source.name} · <code>{item.path}</code>
      </p>
      <div className="actions">
        {file && (
          <a className="btn" href={asset(item.id, "download")} download>
            <Download size={15} />
            {tr("下载原文件")}
          </a>
        )}
        {source.bucketId ? (
          <Link
            className="btn"
            href={
              "/files?" +
              new URLSearchParams({
                bucket: String(source.bucketId),
                path: dir,
              })
            }
          >
            {tr("所在目录")}
          </Link>
        ) : (
          <button
            className="btn"
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(relative);
                setCopied(true);
              } catch {
                window.prompt(tr("文件路径"), relative);
              }
            }}
          >
            {copied ? tr("已复制") : tr("复制路径")}
          </button>
        )}
      </div>
    </div>
  );
}
function Player({ data }: { data: Detail }) {
  const tr = useTranslation();
  const router = useRouter();
  const queryClient = useQueryClient();
  const [scrapeState, setScrapeState] = useState<{ id: string; open: boolean; notice: string }>({
    id: data.item.id,
    open: false,
    notice: "",
  });
  const { item, show, history } = data;
  const scraping = scrapeState.id === item.id && scrapeState.open;
  const scrapeNotice = scrapeState.id === item.id ? scrapeState.notice : "";
  const allEpisodes = (data.children ?? []).filter((v) => v.kind === "episode");
  const episodes = allEpisodes.filter((v) => v.season === item.season);
  const playlist =
    item.season > 0 ? allEpisodes.filter((v) => v.season > 0) : episodes;
  const index = playlist.findIndex((v) => v.id === item.id);
  const prev = index > 0 ? playlist[index - 1] : undefined;
  const next = index >= 0 ? playlist[index + 1] : undefined;
  const isEpisode = item.kind === "episode";
  const initialTime =
    history &&
    history.position > 5 &&
    (history.duration <= 0 || history.position < history.duration - 10)
      ? history.position
      : undefined;
  return (
    <>
      <Link
        className="crumbs"
        href={detailUrl(show?.id ?? item.id, item.season)}
      >
        <ArrowLeft size={15} />
        {tr("返回详情")}
      </Link>
      <div className="page-heading">
        <div>
          <h1>{item.title}</h1>
          <p>
            {[show?.title, numberLabel(item), item.path.split("/").pop()]
              .filter(Boolean)
              .join(" · ")}
          </p>
        </div>
        <button
          type="button"
          className="btn"
          onClick={() => {
            setScrapeState({ id: item.id, open: true, notice: "" });
          }}
        >
          <Sparkles size={15} />
          {tr("手动刮削")}
        </button>
      </div>
      {scrapeNotice && (
        <p role="status" className="media-scan-status">
          {scrapeNotice}
        </p>
      )}
      {scraping && (
        <MediaScrapeDialog
          data={data}
          close={() => setScrapeState((prev) => ({ ...prev, open: false }))}
          onApplied={(res) => {
            setScrapeState({
              id: item.id,
              open: false,
              notice: res.warnings?.length
                ? tr("已保存 NFO（部分提示：{0}）", res.warnings[0])
                : tr("已保存元数据到本地 NFO。"),
            });
          }}
        />
      )}
      <MediaPlayer
        id={item.id}
        title={item.title}
        subtitle={[show?.title, numberLabel(item)].filter(Boolean).join(" · ") || undefined}
        prevEpisodeUrl={isEpisode && prev ? playUrl(prev.id) : undefined}
        nextEpisodeUrl={isEpisode && next ? playUrl(next.id) : undefined}
        showEpisodeControls={isEpisode}
        initialTime={initialTime}
        onProgress={(position, duration, keepalive) => {
          void recordPlayback(item.id, position, duration, keepalive).then(() => {
            if (!keepalive) {
              void queryClient.invalidateQueries({ queryKey: ["media", "home"] });
            }
          });
        }}
      />
      {item.aired && <p>{tr("播出日期　")}{item.aired}</p>}
      {item.plot && <p>{item.plot}</p>}
      {episodes.length > 0 && (
        <div className="media-toolbar">
          <label>
            {tr("当季选集")}{" "}
            <select
              value={item.id}
              onChange={(e) => router.push(playUrl(e.target.value))}
            >
              {episodes.map((ep) => (
                <option key={ep.id} value={ep.id}>
                  {numberLabel(ep)} {ep.title}
                </option>
              ))}
            </select>
          </label>
          {next && (
            <Link className="btn" href={playUrl(next.id)}>
              {tr("下一集")}
            </Link>
          )}
        </div>
      )}
      <Location data={data} />
    </>
  );
}
function EpisodeList({
  data,
  selected,
  artRev,
}: {
  data: Detail;
  selected: number | null;
  artRev: number;
}) {
  const tr = useTranslation();
  function seasonTitle(item: MediaItem) {
    // Older indexes have no generatedTitle flag. Seasons without an NFO
    // always use a generated title.
    if (item.nfo && !item.generatedTitle) return item.title;
    if (item.season === 0) return tr("特别篇");
    return item.season < 0 ? tr("待归类") : tr("第 {0} 季", item.season);
  }
  const entries = data.children ?? [];
  const seasons = entries
    .filter((v) => v.kind === "season")
    .sort(
      (a, b) =>
        (a.season <= 0 ? 100000 - a.season : a.season) -
        (b.season <= 0 ? 100000 - b.season : b.season),
    );
  const active = seasons.find((v) => v.season === selected) ?? seasons[0];
  if (!active) return null;
  return (
    <section className="panel media-season">
      <div className="media-toolbar">
        <h2>{tr("选集")}</h2>
        <nav className="actions" aria-label={tr("选择季")}>
          {seasons.map((s) => (
            <Link
              aria-current={s.id === active.id ? "page" : undefined}
              className={"btn" + (s.id === active.id ? " primary" : "")}
              key={s.id}
              href={detailUrl(data.item.id, s.season)}
            >
              {seasonTitle(s)}
            </Link>
          ))}
        </nav>
      </div>
      {active.poster && (
        <Image
          className="media-season-art"
          src={asset(active.id, "poster", artRev)}
          alt={seasonTitle(active)}
          width={90}
          height={135}
          unoptimized
        />
      )}
      {active.plot && <p>{active.plot}</p>}
      {entries
        .filter((v) => v.kind === "episode" && v.season === active.season)
        .map((ep) => (
          <Link href={playUrl(ep.id)} key={ep.id} className="media-episode">
            {ep.poster && (
              <Image
                src={asset(ep.id, "poster", artRev)}
                alt=""
                width={100}
                height={56}
                unoptimized
              />
            )}
            <span>
              {numberLabel(ep)}　{ep.title}
              <small>{ep.path}</small>
            </span>
            <Play size={16} />
          </Link>
        ))}
    </section>
  );
}
function Overview({ data, season }: { data: Detail; season: number | null }) {
  const tr = useTranslation();
  const [scraping, setScraping] = useState(false);
  const [artRev, setArtRev] = useState(0);
  const [scrapeNotice, setScrapeNotice] = useState("");
  const { item } = data;

  function handleApplied(res: ApplyScrapeResult) {
    setArtRev(Date.now());
    const parts = [tr("已保存元数据到本地 NFO")];
    if (res.updatedSeasons || res.updatedEpisodes) {
      parts.push(
        tr(
          "已更新 {0} 季、{1} 集",
          res.updatedSeasons ?? 0,
          res.updatedEpisodes ?? 0,
        ),
      );
    }
    if (res.warnings?.length) {
      parts.push(res.warnings[0]);
    }
    setScrapeNotice(parts.join(" · "));
  }

  return (
    <>
      <Link className="crumbs" href="/media">
        <ArrowLeft size={15} />
        {tr("媒体库")}
      </Link>
      {scrapeNotice && (
        <p role="status" className="media-scan-status">
          {scrapeNotice}
        </p>
      )}
      <section className="panel media-overview">
        {item.backdrop && (
          <Image
            className="media-backdrop"
            src={asset(item.id, "backdrop", artRev)}
            alt=""
            fill
            unoptimized
          />
        )}
        <Poster key={`${item.id}-${artRev}`} item={item} rev={artRev} />
        <div className="media-info">
          <h1>{item.title}</h1>
          {item.original && <p>{item.original}</p>}
          <small>
            {[
              item.year,
              ...(item.genres ?? []),
              item.rating ? tr("评分 ") + item.rating : "",
              data.source.name,
            ]
              .filter(Boolean)
              .join(" · ")}
          </small>
          {item.plot && <p>{item.plot}</p>}
          {item.directors?.length ? (
            <p>{tr("导演　")}{item.directors.join(tr("、"))}</p>
          ) : null}
          {item.actors?.length ? (
            <details>
              <summary>{tr("演员与角色（{0}）", item.actors.length)}</summary>
              <p>
                {item.actors
                  .map((a) => a.name + (a.role ? tr(" 饰 ") + a.role : ""))
                  .join(tr("、"))}
              </p>
            </details>
          ) : null}
          <div className="actions media-overview-actions">
            {item.kind === "movie" && (
              <Link className="btn primary" href={playUrl(item.id)}>
                <Play size={16} />
                {tr("播放")}
              </Link>
            )}
            <button
              type="button"
              className="btn"
              onClick={() => {
                setScrapeNotice("");
                setScraping(true);
              }}
            >
              <Sparkles size={16} />
              {tr("手动刮削")}
            </button>
          </div>
        </div>
      </section>
      {scraping && (
        <MediaScrapeDialog
          data={data}
          close={() => setScraping(false)}
          onApplied={handleApplied}
        />
      )}
      {item.kind === "show" ? (
        <EpisodeList data={data} selected={season} artRev={artRev} />
      ) : (
        <Location data={data} />
      )}
    </>
  );
}
export function MediaDetail({ play = false }: { play?: boolean }) {
  const tr = useTranslation();
  const params = useSearchParams();
  const id = params.get("id") ?? "";
  const query = useQuery({
    queryKey: ["media", "item", id],
    enabled: !!id,
    placeholderData: play ? keepPreviousData : undefined,
    queryFn: ({ signal }) =>
      request<Detail>(base + "/items/" + encodeURIComponent(id), { signal }),
  });
  if (!id)
    return (
      <Link className="btn" href="/media">
        {tr("返回媒体库")}
      </Link>
    );
  if (query.isPending) return <Loading />;
  if (query.isError)
    return <QueryError error={query.error} retry={query.refetch} />;
  return play && ["episode", "movie"].includes(query.data.item.kind) ? (
    <Player data={query.data} />
  ) : (
    <Overview
      key={id}
      data={query.data}
      season={params.has("season") ? Number(params.get("season")) : null}
    />
  );
}
