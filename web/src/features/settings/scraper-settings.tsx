"use client";

import { useState } from "react";
import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ExternalLink, Eye, EyeOff, Film, RotateCcw, Save } from "lucide-react";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { mediaScrapeProvidersQuery } from "@/features/media/api";
import { useTranslation } from "@/i18n/provider";
import { jsonBody, request } from "@/lib/api-client";
import { systemSettingsEndpoint, type SettingGroup } from "./s3-api";

const TMDB_API_SETTINGS_URL = "https://www.themoviedb.org/settings/api";
const TMDB_HOME_URL = "https://www.themoviedb.org/";

function TmdbLogo() {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      viewBox="0 0 273.42 35.52"
      height={16}
      role="img"
      aria-label="TMDB"
      style={{ display: "block", width: "auto", flexShrink: 0 }}
    >
      <defs>
        <linearGradient
          id="tmdb-logo-gradient"
          y1="17.76"
          x2="273.42"
          y2="17.76"
          gradientUnits="userSpaceOnUse"
        >
          <stop offset="0" stopColor="#90cea1" />
          <stop offset="0.56" stopColor="#3cbec9" />
          <stop offset="1" stopColor="#00b3e5" />
        </linearGradient>
      </defs>
      <path
        fill="url(#tmdb-logo-gradient)"
        d="M191.85,35.37h63.9A17.67,17.67,0,0,0,273.42,17.7h0A17.67,17.67,0,0,0,255.75,0h-63.9A17.67,17.67,0,0,0,174.18,17.7h0A17.67,17.67,0,0,0,191.85,35.37ZM10.1,35.42h7.8V6.92H28V0H0v6.9H10.1Zm28.1,0H46V8.25h.1L55.05,35.4h6L70.3,8.25h.1V35.4h7.8V0H66.45l-8.2,23.1h-.1L50,0H38.2ZM89.14.12h11.7a33.56,33.56,0,0,1,8.08,1,18.52,18.52,0,0,1,6.67,3.08,15.09,15.09,0,0,1,4.53,5.52,18.5,18.5,0,0,1,1.67,8.25,16.91,16.91,0,0,1-1.62,7.58,16.3,16.3,0,0,1-4.38,5.5,19.24,19.24,0,0,1-6.35,3.37,24.53,24.53,0,0,1-7.55,1.15H89.14Zm7.8,28.2h4a21.66,21.66,0,0,0,5-.55A10.58,10.58,0,0,0,110,26a8.73,8.73,0,0,0,2.68-3.35,11.9,11.9,0,0,0,1-5.08,9.87,9.87,0,0,0-1-4.52,9.17,9.17,0,0,0-2.63-3.18A11.61,11.61,0,0,0,106.22,8a17.06,17.06,0,0,0-4.68-.63h-4.6ZM133.09.12h13.2a32.87,32.87,0,0,1,4.63.33,12.66,12.66,0,0,1,4.17,1.3,7.94,7.94,0,0,1,3,2.72,8.34,8.34,0,0,1,1.15,4.65,7.48,7.48,0,0,1-1.67,5,9.13,9.13,0,0,1-4.43,2.82V17a10.28,10.28,0,0,1,3.18,1,8.51,8.51,0,0,1,2.45,1.85,7.79,7.79,0,0,1,1.57,2.62,9.16,9.16,0,0,1,.55,3.2,8.52,8.52,0,0,1-1.2,4.68,9.32,9.32,0,0,1-3.1,3A13.38,13.38,0,0,1,152.32,35a22.5,22.5,0,0,1-4.73.5h-14.5Zm7.8,14.15h5.65a7.65,7.65,0,0,0,1.78-.2,4.78,4.78,0,0,0,1.57-.65,3.43,3.43,0,0,0,1.13-1.2,3.63,3.63,0,0,0,.42-1.8A3.3,3.3,0,0,0,151,8.6a3.42,3.42,0,0,0-1.23-1.13A6.07,6.07,0,0,0,148,6.9a9.9,9.9,0,0,0-1.85-.18h-5.3Zm0,14.65h7a8.27,8.27,0,0,0,1.83-.2,4.67,4.67,0,0,0,1.67-.7,3.93,3.93,0,0,0,1.23-1.3,3.8,3.8,0,0,0,.47-1.95,3.16,3.16,0,0,0-.62-2,4,4,0,0,0-1.58-1.18,8.23,8.23,0,0,0-2-.55,15.12,15.12,0,0,0-2.05-.15h-5.9Z"
      />
    </svg>
  );
}

const TMDB_LANGUAGES = [
  { value: "zh-CN", label: "简体中文 (zh-CN)" },
  { value: "zh-TW", label: "繁體中文 (zh-TW)" },
  { value: "en-US", label: "English (en-US)" },
  { value: "ja-JP", label: "日本語 (ja-JP)" },
];

const scraperSettingQuery = queryOptions({
  queryKey: ["system-settings", "Scraper"],
  queryFn: async ({ signal }) => {
    const groups = await request<SettingGroup[]>(systemSettingsEndpoint, { signal });
    const group = groups.find((g) => g.group === "Scraper");
    if (!group) {
      throw new Error("后端未注册影视刮削设置项，请确认服务端已更新。");
    }
    const get = (key: string, fallback = "") =>
      String(group.items.find((item) => item.key === key)?.value ?? fallback);
    const getBool = (key: string, fallback = true) => {
      const found = group.items.find((item) => item.key === key);
      return found === undefined ? fallback : Boolean(found.value);
    };
    return {
      tmdbApiKey: get("tmdb_api_key"),
      tmdbLanguage: get("tmdb_language", "zh-CN") || "zh-CN",
      autoScrapeMedia: getBool("auto_scrape_media", true),
      autoScrapeMusic: getBool("auto_scrape_music", true),
      raw: group,
    };
  },
  staleTime: 0,
});

function ScraperForm({
  tmdbApiKey,
  tmdbLanguage,
  autoScrapeMedia: initialAutoMedia,
  autoScrapeMusic: initialAutoMusic,
  hasBuiltinKey,
  keySource,
  raw,
}: {
  tmdbApiKey: string;
  tmdbLanguage: string;
  autoScrapeMedia: boolean;
  autoScrapeMusic: boolean;
  hasBuiltinKey: boolean;
  keySource: "custom" | "builtin" | "none";
  raw: SettingGroup;
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const hasSavedCustomKey = tmdbApiKey.trim().length > 0;
  const [useCustomKey, setUseCustomKey] = useState(
    hasSavedCustomKey || !hasBuiltinKey,
  );
  const [apiKey, setApiKey] = useState(tmdbApiKey);
  const [language, setLanguage] = useState(tmdbLanguage);
  const [autoMedia, setAutoMedia] = useState(initialAutoMedia);
  const [autoMusic, setAutoMusic] = useState(initialAutoMusic);
  const [showKey, setShowKey] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState("");

  const mutation = useMutation({
    mutationFn: async (next: {
      tmdbApiKey: string;
      tmdbLanguage: string;
      autoScrapeMedia: boolean;
      autoScrapeMusic: boolean;
    }) => {
      const payload: SettingGroup = {
        ...raw,
        items: raw.items.map((item) => {
          if (item.key === "tmdb_api_key") return { ...item, value: next.tmdbApiKey };
          if (item.key === "tmdb_language") return { ...item, value: next.tmdbLanguage };
          if (item.key === "auto_scrape_media") return { ...item, value: next.autoScrapeMedia };
          if (item.key === "auto_scrape_music") return { ...item, value: next.autoScrapeMusic };
          return item;
        }),
      };
      return request<SettingGroup>(
        systemSettingsEndpoint,
        jsonBody("POST", payload),
      );
    },
    onSuccess: async () => {
      setError("");
      setSaved(true);
      await Promise.all([
        client.invalidateQueries({ queryKey: scraperSettingQuery.queryKey }),
        client.invalidateQueries({ queryKey: ["media", "scrape-providers"] }),
        client.invalidateQueries({ queryKey: ["media", "scrape-queue"] }),
        client.invalidateQueries({ queryKey: ["music", "scrape-queue"] }),
      ]);
    },
    onError: (err) => {
      setSaved(false);
      setError(err instanceof Error ? err.message : "保存影视刮削配置失败");
    },
  });

  const busy = mutation.isPending;
  const effectiveApiKey = hasBuiltinKey && !useCustomKey ? "" : apiKey.trim();
  const dirty =
    effectiveApiKey !== tmdbApiKey.trim() ||
    language !== tmdbLanguage ||
    autoMedia !== initialAutoMedia ||
    autoMusic !== initialAutoMusic;

  const statusActive = hasSavedCustomKey || hasBuiltinKey || keySource === "builtin";
  const statusLabel = hasSavedCustomKey
    ? tr("已使用自定义 Key")
    : hasBuiltinKey || keySource === "builtin"
      ? tr("已使用内置 Key")
      : tr("未配置");

  return (
    <section className="panel">
      <div className="panel-bar">
        <h2>
          <Film size={18} />
          {tr("影视刮削（TMDB）")}
        </h2>
        <span className={statusActive ? "task-state active" : "task-state"}>
          {statusLabel}
        </span>
      </div>
      <form
        className="settings-body form"
        onSubmit={(e) => {
          e.preventDefault();
          if (hasBuiltinKey && useCustomKey && apiKey.trim() === "") {
            setSaved(false);
            setError("请输入自定义 TMDB API Key，或关闭覆盖以使用内置 Key。");
            return;
          }
          mutation.mutate({
            tmdbApiKey: effectiveApiKey,
            tmdbLanguage: language,
            autoScrapeMedia: autoMedia,
            autoScrapeMusic: autoMusic,
          });
        }}
      >
        {hasBuiltinKey && (
          <label className="token-perm-option">
            <input
              type="checkbox"
              checked={useCustomKey}
              disabled={busy}
              onChange={(e) => {
                setUseCustomKey(e.target.checked);
                setSaved(false);
                setError("");
              }}
            />
            <span>
              <strong>{tr("使用自定义 TMDB API Key 覆盖内置配置")}</strong>
              <small>
                {tr("当前版本已内置默认 TMDB Key，无需配置即可直接刮削电影与剧集；开启后将优先使用你自己的 Key。")}
              </small>
            </span>
          </label>
        )}

        {(!hasBuiltinKey || useCustomKey) && (
          <label>
            <span
              style={{
                display: "flex",
                alignItems: "center",
                justifyContent: "space-between",
                gap: 12,
                flexWrap: "wrap",
              }}
            >
              <span>{tr("TMDB API Key / Read Access Token")}</span>
              <a
                href={TMDB_API_SETTINGS_URL}
                target="_blank"
                rel="noopener noreferrer"
                style={{
                  display: "inline-flex",
                  alignItems: "center",
                  gap: 4,
                  fontSize: 13,
                  fontWeight: 500,
                }}
              >
                {tr("前往 TMDB 申请 API Key")}
                <ExternalLink size={13} />
              </a>
            </span>
            <div style={{ display: "flex", gap: 8 }}>
              <input
                type={showKey ? "text" : "password"}
                value={apiKey}
                disabled={busy}
                placeholder={tr("输入 TMDB v3 API Key 或 v4 Read Access Token")}
                onChange={(e) => {
                  setApiKey(e.target.value);
                  setSaved(false);
                  setError("");
                }}
              />
              <button
                type="button"
                className="btn"
                aria-label={showKey ? tr("隐藏密钥") : tr("显示密钥")}
                onClick={() => setShowKey((v) => !v)}
              >
                {showKey ? <EyeOff size={15} /> : <Eye size={15} />}
              </button>
            </div>
            <small>
              {hasBuiltinKey
                ? tr("保存后将覆盖内置 Key；清空或关闭覆盖即可恢复使用内置 Key。")
                : tr("用于电影与剧集手动刮削（片名、简介、演职员、海报与背景图）。剧集也可免 Key 使用 TVMaze。")}
            </small>
          </label>
        )}

        <label>
          {tr("默认影视刮削语言")}
          <select
            value={language}
            disabled={busy}
            onChange={(e) => {
              setLanguage(e.target.value);
              setSaved(false);
              setError("");
            }}
          >
            {TMDB_LANGUAGES.map((l) => (
              <option key={l.value} value={l.value}>
                {l.label}
              </option>
            ))}
          </select>
        </label>

        <label className="token-perm-option">
          <input
            type="checkbox"
            checked={autoMedia}
            disabled={busy}
            onChange={(e) => {
              setAutoMedia(e.target.checked);
              setSaved(false);
              setError("");
            }}
          />
          <span>
            <strong>{tr("新增影视自动增量刮削")}</strong>
            <small>
              {tr("扫描到新增且无本地 NFO 的电影或剧集时自动刮削并下载海报；存在多个相近候选时保留到待确认队列。")}
            </small>
          </span>
        </label>

        <label className="token-perm-option">
          <input
            type="checkbox"
            checked={autoMusic}
            disabled={busy}
            onChange={(e) => {
              setAutoMusic(e.target.checked);
              setSaved(false);
              setError("");
            }}
          />
          <span>
            <strong>{tr("新增音乐自动增量刮削")}</strong>
            <small>
              {tr("扫描到缺少标签或封面的新曲目时自动匹配元数据并保存封面；存在多个候选时保留到待确认队列。")}
            </small>
          </span>
        </label>

        {error && (
          <p role="alert" className="error-text">
            {tr.message(error)}
          </p>
        )}
        {saved && <p role="status">{tr("已保存影视刮削配置。")}</p>}
        <div className="inline-actions">
          <button
            type="submit"
            className="btn primary"
            disabled={busy || !dirty}
          >
            <Save size={15} />
            {mutation.isPending ? tr("正在保存…") : tr("保存配置")}
          </button>
          {hasBuiltinKey && hasSavedCustomKey && (
            <button
              type="button"
              className="btn"
              disabled={busy}
              onClick={() => {
                setUseCustomKey(false);
                setApiKey("");
                setError("");
                mutation.mutate({
                  tmdbApiKey: "",
                  tmdbLanguage: language,
                  autoScrapeMedia: autoMedia,
                  autoScrapeMusic: autoMusic,
                });
              }}
            >
              <RotateCcw size={15} />
              {tr("恢复使用内置 Key")}
            </button>
          )}
        </div>

        <div
          style={{
            borderTop: "1px solid var(--line)",
            paddingTop: 14,
            display: "flex",
            alignItems: "center",
            gap: 12,
            flexWrap: "wrap",
          }}
        >
          <a
            href={TMDB_HOME_URL}
            target="_blank"
            rel="noopener noreferrer"
            aria-label="The Movie Database (TMDB)"
            style={{ display: "inline-flex", alignItems: "center" }}
          >
            <TmdbLogo />
          </a>
          <small>
            {tr("本产品使用 TMDB API，但未获得 TMDB 的认可或认证。")}
          </small>
        </div>
      </form>
    </section>
  );
}

export function ScraperSettings() {
  const tr = useTranslation();
  const setting = useQuery(scraperSettingQuery);
  const providers = useQuery(mediaScrapeProvidersQuery);
  const tmdbProvider = providers.data?.find((p) => p.id === "tmdb");
  const hasBuiltinKey = Boolean(tmdbProvider?.hasBuiltinKey);
  const keySource =
    tmdbProvider?.keySource ??
    (setting.data?.tmdbApiKey?.trim() ? "custom" : "none");

  return (
    <>
      <PageHeading
        title={tr("影视刮削")}
        description={tr("配置 TMDB API Key 与默认影视刮削语言。")}
      />
      {setting.isPending ? (
        <Loading />
      ) : setting.isError ? (
        <QueryError error={setting.error} retry={setting.refetch} />
      ) : (
        <ScraperForm
          key={`${setting.data.tmdbApiKey}|${setting.data.tmdbLanguage}|${setting.data.autoScrapeMedia}|${setting.data.autoScrapeMusic}|${hasBuiltinKey}`}
          tmdbApiKey={setting.data.tmdbApiKey}
          tmdbLanguage={setting.data.tmdbLanguage}
          autoScrapeMedia={setting.data.autoScrapeMedia}
          autoScrapeMusic={setting.data.autoScrapeMusic}
          hasBuiltinKey={hasBuiltinKey}
          keySource={keySource}
          raw={setting.data.raw}
        />
      )}
    </>
  );
}
