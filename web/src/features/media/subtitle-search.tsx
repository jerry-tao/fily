import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "@/i18n/provider";
import { jsonBody, request } from "@/lib/api-client";
import { base } from "./api";
import type { Track } from "./track-controls";

type SubtitleProvider = {
  id: string;
  name: string;
  website: string;
  configured: boolean;
};

type Candidate = {
  id: number;
  file: number;
  name: string;
  release?: string;
  language?: string;
  hashMatch?: boolean;
};

export const subtitleProvidersKey = ["media", "subtitle-providers"] as const;

export function SubtitleSearch({
  url,
  onDownloaded,
}: {
  url: string;
  onDownloaded: (track: Track) => void;
}) {
  const tr = useTranslation();
  const providers = useQuery({
    queryKey: subtitleProvidersKey,
    queryFn: ({ signal }) => request<SubtitleProvider[]>(base + "/subtitles/providers", { signal }),
  });
  const [choice, setChoice] = useState("");
  const [query, setQuery] = useState("");
  const [language, setLanguage] = useState("");
  const configured = providers.data?.filter((source) => source.configured) ?? [];
  const provider = configured.find((source) => source.id === choice) ?? configured[0];

  const search = useMutation({
    mutationFn: (params: URLSearchParams) => request<Candidate[]>(url + "/search?" + params),
  });
  const download = useMutation({
    mutationFn: (candidate: Candidate) => request<Track>(url + "/download", jsonBody("POST", {
      id: candidate.id,
      file: candidate.file,
      name: candidate.name,
      language: candidate.language,
      provider: provider?.id,
    })),
  });
  const busy = search.isPending || download.isPending;
  const failure = search.error ?? download.error;

  if (providers.isPending) return <p>{tr("正在读取字幕源…")}</p>;
  if (providers.isError) {
    return <button type="button" onClick={() => providers.refetch()}>{tr("读取字幕源失败，点击重试")}</button>;
  }
  if (!provider) {
    return (
      <p>
        {tr("请先在刮削设置中配置字幕源。")}{" "}
        <a href="/settings/scraper">{tr("前往刮削设置")}</a>
      </p>
    );
  }

  return (
    <>
      <form className="movie-subtitle-search" onSubmit={(event) => {
        event.preventDefault();
        download.reset();
        const params = new URLSearchParams({ provider: provider.id, q: query.trim() });
        if (provider.id === "opensubtitles" && language) params.set("language", language);
        search.mutate(params);
      }}>
        <label>
          {tr("字幕源")}
          <select value={provider.id} disabled={busy} onChange={(event) => {
            setChoice(event.target.value);
            search.reset();
            download.reset();
          }}>
            {configured.map((source) => <option key={source.id} value={source.id}>{source.name}</option>)}
          </select>
        </label>
        {provider.id === "opensubtitles" && (
          <label>
            {tr("字幕语言")}
            <select value={language} onChange={(event) => setLanguage(event.target.value)} disabled={busy}>
              <option value="">{tr("全部语言")}</option>
              <option value="zh-cn">{tr("简体中文")}</option>
              <option value="zh-tw">{tr("繁體中文")}</option>
              <option value="ze">{tr("中英双语")}</option>
              <option value="en">English</option>
              <option value="ja">日本語</option>
            </select>
          </label>
        )}
        <label>
          {tr("关键词")}
          <input value={query} placeholder={tr("留空时按当前影片搜索")} maxLength={160}
            onChange={(event) => setQuery(event.target.value)} disabled={busy} />
        </label>
        <button type="submit" disabled={busy}>
          {search.isPending ? tr("正在搜索字幕…") : tr("搜索字幕")}
        </button>
      </form>
      {failure && <p role="alert">{tr.message(failure.message)}</p>}
      {search.isSuccess && search.data.length === 0 && <p>{tr("没有找到匹配的字幕")}</p>}
      <div className="movie-track-options">
        {search.data?.map((candidate) => (
          <button key={candidate.id + ":" + candidate.file} type="button" disabled={busy}
            onClick={() => download.mutate(candidate, { onSuccess: onDownloaded })}>
            <span>
              <strong>{candidate.name || candidate.release}</strong>
              <small>{[
                candidate.language === "ze" ? tr("中英双语") : candidate.language,
                candidate.release !== candidate.name && candidate.release,
                candidate.hashMatch && tr("视频文件匹配"),
              ].filter(Boolean).join(" · ")}</small>
            </span>
            <span>{download.isPending && download.variables === candidate ? tr("下载中…") : tr("下载")}</span>
          </button>
        ))}
      </div>
      <p><a href={provider.website} target="_blank" rel="noreferrer">{tr("字幕来源")} · {provider.name}</a></p>
    </>
  );
}
