"use client";

import { useState } from "react";
import Link from "next/link";
import Image from "next/image";
import { useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { ArrowLeft, Download, Play } from "lucide-react";
import { Loading, QueryError } from "@/components/workspace";
import { request } from "@/lib/api-client";
import {
  asset,
  base,
  detailUrl,
  numberLabel,
  playUrl,
  type Detail,
} from "./api";
import { Poster } from "./library";
import { MediaPlayer } from "./media-player";

function Location({ data }: { data: Detail }) {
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
            下载原文件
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
            所在目录
          </Link>
        ) : (
          <button
            className="btn"
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(relative);
                setCopied(true);
              } catch {
                window.prompt("文件路径", relative);
              }
            }}
          >
            {copied ? "已复制" : "复制路径"}
          </button>
        )}
      </div>
    </div>
  );
}
function Player({ data }: { data: Detail }) {
  const { item, show } = data;
  const episodes = (data.children ?? []).filter(
    (v) => v.kind === "episode" && v.season === item.season,
  );
  const index = episodes.findIndex((v) => v.id === item.id);
  const next = index >= 0 ? episodes[index + 1] : undefined;
  return (
    <>
      <Link
        className="crumbs"
        href={detailUrl(show?.id ?? item.id, item.season)}
      >
        <ArrowLeft size={15} />
        返回详情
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
      </div>
      <MediaPlayer src={asset(item.id, "file")} title={item.title} />
      {item.aired && <p>播出日期　{item.aired}</p>}
      {item.plot && <p>{item.plot}</p>}
      {episodes.length > 0 && (
        <div className="media-toolbar">
          <label>
            当季选集{" "}
            <select
              value={item.id}
              onChange={(e) => window.location.assign(playUrl(e.target.value))}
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
              下一集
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
}: {
  data: Detail;
  selected: number | null;
}) {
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
        <h2>选集</h2>
        <nav className="actions" aria-label="选择季">
          {seasons.map((s) => (
            <Link
              aria-current={s.id === active.id ? "page" : undefined}
              className={"btn" + (s.id === active.id ? " primary" : "")}
              key={s.id}
              href={detailUrl(data.item.id, s.season)}
            >
              {s.title}
            </Link>
          ))}
        </nav>
      </div>
      {active.poster && (
        <Image
          className="media-season-art"
          src={asset(active.id, "poster")}
          alt={active.title}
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
                src={asset(ep.id, "poster")}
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
  const { item } = data;
  return (
    <>
      <Link className="crumbs" href="/media">
        <ArrowLeft size={15} />
        媒体库
      </Link>
      <section className="panel media-overview">
        {item.backdrop && (
          <Image
            className="media-backdrop"
            src={asset(item.id, "backdrop")}
            alt=""
            fill
            unoptimized
          />
        )}
        <Poster item={item} />
        <div className="media-info">
          <h1>{item.title}</h1>
          {item.original && <p>{item.original}</p>}
          <small>
            {[
              item.year,
              ...(item.genres ?? []),
              item.rating ? "评分 " + item.rating : "",
              data.source.name,
            ]
              .filter(Boolean)
              .join(" · ")}
          </small>
          {item.plot && <p>{item.plot}</p>}
          {item.directors?.length ? (
            <p>导演　{item.directors.join("、")}</p>
          ) : null}
          {item.actors?.length ? (
            <details>
              <summary>演员与角色（{item.actors.length}）</summary>
              <p>
                {item.actors
                  .map((a) => a.name + (a.role ? " 饰 " + a.role : ""))
                  .join("、")}
              </p>
            </details>
          ) : null}
          {item.kind === "movie" && (
            <Link className="btn primary" href={playUrl(item.id)}>
              <Play size={16} />
              播放
            </Link>
          )}
        </div>
      </section>
      {item.kind === "show" ? (
        <EpisodeList data={data} selected={season} />
      ) : (
        <Location data={data} />
      )}
    </>
  );
}
export function MediaDetail({ play = false }: { play?: boolean }) {
  const params = useSearchParams();
  const id = params.get("id") ?? "";
  const query = useQuery({
    queryKey: ["media", "item", id],
    enabled: !!id,
    queryFn: ({ signal }) =>
      request<Detail>(base + "/items/" + encodeURIComponent(id), { signal }),
  });
  if (!id)
    return (
      <Link className="btn" href="/media">
        返回媒体库
      </Link>
    );
  if (query.isPending) return <Loading />;
  if (query.isError)
    return <QueryError error={query.error} retry={query.refetch} />;
  return play && ["episode", "movie"].includes(query.data.item.kind) ? (
    <Player key={id} data={query.data} />
  ) : (
    <Overview
      key={id}
      data={query.data}
      season={params.has("season") ? Number(params.get("season")) : null}
    />
  );
}
