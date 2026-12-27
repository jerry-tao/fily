"use client";

import { useState } from "react";
import Link from "next/link";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Film, Search, Settings, Sparkles } from "lucide-react";
import { Dialog } from "@/components/workspace";
import { useTranslation } from "@/i18n/provider";
import {
  applyMediaScrape,
  mediaScrapeProvidersQuery,
  numberLabel,
  scrapeMediaFetch,
  scrapeMediaSearch,
  type ApplyScrapeResult,
  type Detail,
  type MediaActor,
  type ScrapeCandidate,
} from "./api";

type Props = {
  data: Detail;
  close: () => void;
  onApplied: (result: ApplyScrapeResult) => void;
};

const LANGUAGES = [
  { value: "zh-CN", label: "简体中文 (zh-CN)" },
  { value: "zh-TW", label: "繁體中文 (zh-TW)" },
  { value: "en-US", label: "English (en-US)" },
  { value: "ja-JP", label: "日本語 (ja-JP)" },
];

function parseList(raw: string): string[] {
  return raw
    .split(/[,，、\n]/)
    .map((s) => s.trim())
    .filter(Boolean);
}

export function MediaScrapeDialog({ data, close, onApplied }: Props) {
  const tr = useTranslation();
  const client = useQueryClient();
  const { item, show, parsed } = data;
  const isShow = item.kind === "show";
  const isEpisode = item.kind === "episode";
  const searchKind = isEpisode ? "show" : item.kind;

  const providersQuery = useQuery(mediaScrapeProvidersQuery);
  const matchingProviders = (providersQuery.data ?? []).filter((p) =>
    p.kinds.includes(searchKind),
  );
  const tmdbProvider = matchingProviders.find((p) => p.id === "tmdb");
  const tmdbMissingKey = tmdbProvider && !tmdbProvider.configured;

  const defaultSearchTitle = isEpisode
    ? show?.nfo
      ? show.original || show.title || ""
      : parsed?.title || show?.original || show?.title || ""
    : item.nfo
      ? item.original || item.title || ""
      : parsed?.title || item.original || item.title || "";
  const defaultSearchYear = isEpisode
    ? show?.year || (parsed?.year ? String(parsed.year) : "")
    : item.year || (parsed?.year ? String(parsed.year) : "");
  const detectedExternalIds = {
    ...(parsed?.externalIds ?? {}),
    ...(isEpisode ? show?.externalIds : item.externalIds),
  };

  const [searchTitle, setSearchTitle] = useState(defaultSearchTitle);
  const [searchYear, setSearchYear] = useState(defaultSearchYear);
  const [epSeason, setEpSeason] = useState(
    item.season >= 0
      ? String(item.season)
      : parsed && parsed.season >= 0
        ? String(parsed.season)
        : "",
  );
  const [epNumber, setEpNumber] = useState(
    item.episode >= 0
      ? String(item.episode)
      : parsed && parsed.episode >= 0
        ? String(parsed.episode)
        : "",
  );
  const [language, setLanguage] = useState("zh-CN");
  const [providerId, setProviderId] = useState("");
  const [showCandidates, setShowCandidates] = useState(false);

  // Editable metadata form state
  const [title, setTitle] = useState(item.title || "");
  const [original, setOriginal] = useState(item.original || "");
  const [year, setYear] = useState(item.year || "");
  const [rating, setRating] = useState(item.rating || "");
  const [aired, setAired] = useState(item.aired || "");
  const [genresText, setGenresText] = useState((item.genres ?? []).join("、"));
  const [directorsText, setDirectorsText] = useState(
    (item.directors ?? []).join("、"),
  );
  const [plot, setPlot] = useState(item.plot || "");
  const [actors, setActors] = useState<MediaActor[]>(item.actors ?? []);
  const [externalIds, setExternalIds] = useState<Record<string, string>>(
    item.externalIds ?? {},
  );
  const [posterUrl, setPosterUrl] = useState("");
  const [backdropUrl, setBackdropUrl] = useState("");
  const [downloadArtwork, setDownloadArtwork] = useState(true);
  const [selectedProvider, setSelectedProvider] = useState("");
  const [selectedItemId, setSelectedItemId] = useState("");
  const [scrapeEpisodes, setScrapeEpisodes] = useState(isShow);
  const [fetchError, setFetchError] = useState("");

  const searchMutation = useMutation({
    mutationFn: scrapeMediaSearch,
    retry: false,
  });

  const fetchMutation = useMutation({
    mutationFn: scrapeMediaFetch,
    retry: false,
  });

  const applyMutation = useMutation({
    mutationFn: () => {
      const parsedSeason = Number.parseInt(epSeason.trim(), 10);
      const parsedEpisode = Number.parseInt(epNumber.trim(), 10);
      return applyMediaScrape(item.id, {
        title: title.trim(),
        original: original.trim(),
        year: year.trim(),
        plot: plot.trim(),
        rating: rating.trim(),
        aired: aired.trim(),
        genres: parseList(genresText),
        directors: parseList(directorsText),
        actors: actors.map((a) => ({ name: a.name, role: a.role })),
        externalIds,
        posterUrl: posterUrl.trim() || undefined,
        backdropUrl: backdropUrl.trim() || undefined,
        downloadArtwork,
        ...(isEpisode && Number.isFinite(parsedSeason) && parsedSeason >= 0
          ? { season: parsedSeason }
          : {}),
        ...(isEpisode && Number.isFinite(parsedEpisode) && parsedEpisode >= 0
          ? { episode: parsedEpisode }
          : {}),
        scrapeEpisodes: isShow && scrapeEpisodes && !!selectedProvider && !!selectedItemId,
        providerId: selectedProvider || undefined,
        providerItemId: selectedItemId || undefined,
        language,
      });
    },
    retry: false,
    onSuccess: async (res) => {
      await client.invalidateQueries({ queryKey: ["media"] });
      onApplied(res);
      close();
    },
  });

  const busy =
    searchMutation.isPending ||
    fetchMutation.isPending ||
    applyMutation.isPending;

  function runSearch(overrideTitle?: string, overrideYear?: string) {
    setFetchError("");
    setShowCandidates(true);
    const qTitle = (overrideTitle ?? searchTitle).trim();
    const qYearStr = (overrideYear ?? searchYear).trim();
    const parsedYear = Number.parseInt(qYearStr, 10);
    searchMutation.mutate({
      itemId: item.id,
      kind: searchKind,
      providerIds: providerId ? [providerId] : undefined,
      title: qTitle || undefined,
      year: Number.isFinite(parsedYear) && parsedYear > 1800 ? parsedYear : undefined,
      language,
    });
  }

  async function selectCandidate(cand: ScrapeCandidate) {
    setFetchError("");
    try {
      const parsedSeason = Number.parseInt(epSeason.trim(), 10);
      const parsedEpisode = Number.parseInt(epNumber.trim(), 10);
      const effectiveSeason = Number.isFinite(parsedSeason) && parsedSeason >= 0 ? parsedSeason : item.season;
      const effectiveEpisode = Number.isFinite(parsedEpisode) && parsedEpisode >= 0 ? parsedEpisode : item.episode;
      const meta = await fetchMutation.mutateAsync({
        providerId: cand.providerId,
        id: cand.id,
        kind: isEpisode ? "episode" : item.kind,
        language,
        ...(isEpisode
          ? { season: effectiveSeason, episode: effectiveEpisode }
          : {}),
        externalIds: cand.externalIds,
      });
      if (meta.title) setTitle(meta.title);
      if (meta.originalTitle !== undefined) setOriginal(meta.originalTitle);
      if (meta.year) setYear(meta.year);
      if (meta.rating !== undefined) setRating(meta.rating);
      if (meta.aired !== undefined) setAired(meta.aired);
      if (meta.genres?.length) setGenresText(meta.genres.join("、"));
      if (meta.directors?.length) setDirectorsText(meta.directors.join("、"));
      if (meta.plot !== undefined) setPlot(meta.plot);
      if (meta.actors) setActors(meta.actors);
      if (meta.externalIds) setExternalIds(meta.externalIds);

      const poster = meta.artworks?.find(
        (a) => a.type === (isEpisode ? "thumb" : "poster") || a.type === "poster",
      );
      const backdrop = meta.artworks?.find((a) => a.type === "backdrop");
      setPosterUrl(poster?.url ?? "");
      setBackdropUrl(backdrop?.url ?? "");
      setSelectedProvider(cand.providerId);
      setSelectedItemId(cand.id);
      setShowCandidates(false);
    } catch (err) {
      setFetchError(err instanceof Error ? err.message : tr("获取详情失败"));
    }
  }

  const dialogTitle = isShow
    ? tr("手动刮削剧集")
    : isEpisode
      ? tr("手动刮削分集")
      : tr("手动刮削电影");

  const epLabel = isEpisode ? numberLabel(item) : "";

  return (
    <Dialog title={dialogTitle} close={close} busy={busy} className="media-scrape-dialog">
      <div className="media-scrape-body">
        <p className="media-scrape-subtitle">
          {isEpisode && show ? `${show.title} · ${epLabel} · ` : ""}
          <code>{item.path}</code>
        </p>

        {tmdbMissingKey && (
          <div className="media-scrape-notice" role="status">
            <span>
              {tr("尚未配置 TMDB API Key，配置后可搜索电影与中文剧集信息。")}
            </span>
            <Link className="btn" href="/settings/scraper" onClick={close}>
              <Settings size={14} />
              {tr("前往配置")}
            </Link>
          </div>
        )}

        <div className="media-scrape-search">
          <input
            type="text"
            aria-label={tr("片名或剧名")}
            placeholder={
              isShow || isEpisode
                ? tr("输入剧集名称，或 tmdb:ID / tt编号")
                : tr("输入电影名称，或 tmdb:ID / tt编号")
            }
            value={searchTitle}
            disabled={busy}
            onChange={(e) => setSearchTitle(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                runSearch();
              }
            }}
          />
          <input
            type="text"
            className="media-scrape-year"
            aria-label={tr("年份")}
            placeholder={tr("年份")}
            value={searchYear}
            disabled={busy}
            onChange={(e) => setSearchYear(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                runSearch();
              }
            }}
          />
          {isEpisode && (
            <>
              <input
                type="text"
                className="media-scrape-ep-num"
                aria-label={tr("季")}
                placeholder="S"
                title={tr("季号")}
                value={epSeason}
                disabled={busy}
                onChange={(e) => setEpSeason(e.target.value)}
              />
              <input
                type="text"
                className="media-scrape-ep-num"
                aria-label={tr("集")}
                placeholder="E"
                title={tr("集号")}
                value={epNumber}
                disabled={busy}
                onChange={(e) => setEpNumber(e.target.value)}
              />
            </>
          )}
          <select
            aria-label={tr("刮削语言")}
            value={language}
            disabled={busy}
            onChange={(e) => setLanguage(e.target.value)}
          >
            {LANGUAGES.map((l) => (
              <option key={l.value} value={l.value}>
                {l.label}
              </option>
            ))}
          </select>
          {matchingProviders.length > 1 && (
            <select
              aria-label={tr("刮削源")}
              value={providerId}
              disabled={busy}
              onChange={(e) => setProviderId(e.target.value)}
            >
              <option value="">{tr("全部来源")}</option>
              {matchingProviders.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                  {!p.configured ? ` (${tr("未配置")})` : ""}
                </option>
              ))}
            </select>
          )}
          <button
            type="button"
            className="btn primary"
            disabled={busy}
            onClick={() => runSearch()}
          >
            <Search size={15} />
            {searchMutation.isPending ? tr("搜索中…") : tr("搜索匹配")}
          </button>
        </div>

        {(parsed?.alternateTitle || Object.keys(detectedExternalIds).length > 0) && (
          <div className="media-scrape-hints">
            <span className="media-scrape-hints-label">{tr("自动识别：")}</span>
            {parsed?.alternateTitle && (
              <button
                type="button"
                className="media-scrape-hint-btn"
                disabled={busy}
                onClick={() => {
                  setSearchTitle(parsed.alternateTitle ?? "");
                  runSearch(parsed.alternateTitle ?? "", searchYear);
                }}
              >
                {tr("别名：{0}", parsed.alternateTitle)}
              </button>
            )}
            {Object.entries(detectedExternalIds).map(([k, v]) => {
              const queryToken = k === "imdb" ? v : `${k}:${v}`;
              return (
                <button
                  key={`${k}:${v}`}
                  type="button"
                  className="media-scrape-hint-btn"
                  disabled={busy}
                  onClick={() => {
                    setSearchTitle(queryToken);
                    runSearch(queryToken, "");
                  }}
                >
                  {`${k.toUpperCase()}: ${v}`}
                </button>
              );
            })}
          </div>
        )}

        {searchMutation.isError && (
          <p className="error-text" role="alert">
            {tr.message(searchMutation.error.message)}
          </p>
        )}
        {fetchError && (
          <p className="error-text" role="alert">
            {tr.message(fetchError)}
          </p>
        )}

        {showCandidates && searchMutation.data && (
          <div className="media-scrape-candidates">
            {searchMutation.data.errors &&
              Object.entries(searchMutation.data.errors).map(([pid, msg]) => (
                <p key={pid} className="error-text" role="alert">
                  {msg}
                </p>
              ))}
            {searchMutation.data.candidates.length === 0 ? (
              <p className="media-scrape-empty">
                {tr("未找到匹配条目，请尝试修改名称或年份。")}
              </p>
            ) : (
              <ul className="media-scrape-list">
                {searchMutation.data.candidates.map((cand) => (
                  <li
                    key={`${cand.providerId}:${cand.id}`}
                    className="media-scrape-candidate"
                  >
                    <div className="media-scrape-thumb">
                      {cand.posterUrl ? (
                        // eslint-disable-next-line @next/next/no-img-element
                        <img src={cand.posterUrl} alt="" />
                      ) : (
                        <Film size={20} />
                      )}
                    </div>
                    <div className="media-scrape-cand-info">
                      <div className="media-scrape-cand-head">
                        <strong>{cand.title}</strong>
                        {cand.year && <span>({cand.year})</span>}
                        <span className="media-scrape-badge">
                          {cand.providerId.toUpperCase()}
                        </span>
                      </div>
                      {cand.originalTitle && cand.originalTitle !== cand.title && (
                        <small>{cand.originalTitle}</small>
                      )}
                      {cand.overview && (
                        <p className="media-scrape-overview">{cand.overview}</p>
                      )}
                    </div>
                    <button
                      type="button"
                      className="btn"
                      disabled={busy}
                      onClick={() => selectCandidate(cand)}
                    >
                      <Check size={14} />
                      {fetchMutation.isPending ? tr("拉取中…") : tr("选用")}
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}

        <form
          className="form media-scrape-form"
          onSubmit={(e) => {
            e.preventDefault();
            if (!title.trim()) return;
            applyMutation.mutate();
          }}
        >
          <div className="media-scrape-grid">
            <label>
              {tr("片名 / 标题")}
              <input
                value={title}
                required
                disabled={busy}
                onChange={(e) => setTitle(e.target.value)}
              />
            </label>
            <label>
              {tr("原名")}
              <input
                value={original}
                disabled={busy}
                onChange={(e) => setOriginal(e.target.value)}
              />
            </label>
            <label>
              {tr("年份")}
              <input
                value={year}
                disabled={busy}
                placeholder="2024"
                onChange={(e) => setYear(e.target.value)}
              />
            </label>
            <label>
              {tr("评分")}
              <input
                value={rating}
                disabled={busy}
                placeholder="8.5"
                onChange={(e) => setRating(e.target.value)}
              />
            </label>
            <label>
              {tr("上映 / 播出日期")}
              <input
                value={aired}
                disabled={busy}
                placeholder="2024-01-01"
                onChange={(e) => setAired(e.target.value)}
              />
            </label>
            <label>
              {tr("类型")}
              <input
                value={genresText}
                disabled={busy}
                placeholder={tr("科幻、剧情")}
                onChange={(e) => setGenresText(e.target.value)}
              />
            </label>
          </div>

          <label>
            {tr("导演 / 主创")}
            <input
              value={directorsText}
              disabled={busy}
              placeholder={tr("多位请用顿号或逗号分隔")}
              onChange={(e) => setDirectorsText(e.target.value)}
            />
          </label>

          <label>
            {tr("简介")}
            <textarea
              rows={3}
              value={plot}
              disabled={busy}
              onChange={(e) => setPlot(e.target.value)}
            />
          </label>

          {actors.length > 0 && (
            <small className="media-scrape-actors">
              {tr("已匹配演职员（{0}）：", actors.length)}
              {actors
                .slice(0, 8)
                .map((a) => a.name)
                .join(tr("、"))}
              {actors.length > 8 ? " …" : ""}
            </small>
          )}

          <div className="media-scrape-grid">
            <label>
              {isEpisode ? tr("分集缩略图链接") : tr("海报图片链接")}
              <input
                value={posterUrl}
                disabled={busy}
                placeholder="https://..."
                onChange={(e) => setPosterUrl(e.target.value)}
              />
            </label>
            {!isEpisode && (
              <label>
                {tr("背景图链接")}
                <input
                  value={backdropUrl}
                  disabled={busy}
                  placeholder="https://..."
                  onChange={(e) => setBackdropUrl(e.target.value)}
                />
              </label>
            )}
          </div>

          <div className="media-scrape-checks">
            <label className="media-scrape-check">
              <input
                type="checkbox"
                checked={downloadArtwork}
                disabled={busy}
                onChange={(e) => setDownloadArtwork(e.target.checked)}
              />
              <span>
                {isEpisode
                  ? tr("下载分集缩略图到本地目录")
                  : tr("下载海报与背景图到本地目录")}
              </span>
            </label>
            {isShow && selectedProvider && selectedItemId && (
              <label className="media-scrape-check">
                <input
                  type="checkbox"
                  checked={scrapeEpisodes}
                  disabled={busy}
                  onChange={(e) => setScrapeEpisodes(e.target.checked)}
                />
                <span>
                  {tr("同时刮削该剧集下各季与分集的 NFO 和缩略图")}
                </span>
              </label>
            )}
          </div>

          {applyMutation.isError && (
            <p className="error-text" role="alert">
              {tr.message(applyMutation.error.message)}
            </p>
          )}

          <div className="dialog-actions">
            <button type="button" className="btn" disabled={busy} onClick={close}>
              {tr("取消")}
            </button>
            <button
              type="submit"
              className="btn primary"
              disabled={busy || !title.trim()}
            >
              <Sparkles size={15} />
              {applyMutation.isPending ? tr("正在写入 NFO…") : tr("保存到本地 NFO")}
            </button>
          </div>
        </form>
      </div>
    </Dialog>
  );
}
