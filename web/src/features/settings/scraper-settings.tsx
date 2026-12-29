"use client";

import { useState } from "react";
import Image from "next/image";
import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Activity, ExternalLink, Eye, EyeOff, Film, Globe, Music2, Save } from "lucide-react";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { mediaScrapeProvidersQuery, type ScraperProvider } from "@/features/media/api";
import { subtitleProvidersKey } from "@/features/media/subtitle-search";
import { useTranslation } from "@/i18n/provider";
import type { Message } from "@/i18n/translate";
import { jsonBody, request } from "@/lib/api-client";
import { systemSettingsEndpoint, type SettingGroup } from "./s3-api";
import "./scraper-settings.css";

const subtitleKeys = [
  { key: "assrt_token", label: "ASSRT Token", website: "https://secure.assrt.net/user/register.xml" },
  { key: "opensubtitles_api_key", label: "OpenSubtitles API Key", website: "https://www.opensubtitles.com/consumers" },
];

const musicProvidersQuery = queryOptions({
  queryKey: ["music", "scrape-providers"],
  queryFn: ({ signal }) => request<ScraperProvider[]>("/api/music/scrape/providers", { signal }),
});

const scraperSettingQuery = queryOptions({
  queryKey: ["system-settings", "Scraper"],
  queryFn: async ({ signal }) => {
    const groups = await request<SettingGroup[]>(systemSettingsEndpoint, { signal });
    const group = groups.find((entry) => entry.group === "Scraper");
    if (!group) throw new Error("后端未注册刮削来源设置项，请确认服务端已更新。");
    return group;
  },
});

const languages = [
  { value: "zh-CN", label: "简体中文 (zh-CN)" },
  { value: "zh-TW", label: "繁體中文 (zh-TW)" },
  { value: "en-US", label: "English (en-US)" },
  { value: "ja-JP", label: "日本語 (ja-JP)" },
];

const musicGroups = [
  { label: "专辑与曲目信息", capability: "metadata" },
  { label: "歌词", capability: "lyrics" },
  { label: "专辑封面", capability: "artwork", kind: "album" },
  { label: "艺术家照片", capability: "artwork", kind: "artist" },
] satisfies ProviderGroup[];

const mediaGroups = [
  { label: "电影与剧集信息", capability: "metadata" },
  { label: "海报与剧照", capability: "artwork" },
] satisfies ProviderGroup[];

const icons: Record<string, string> = {
  itunes: "itunes.ico",
  musicbrainz: "musicbrainz.svg",
  lrclib: "lrclib.ico",
  wikimedia: "wikimedia.svg",
  wikidata: "wikidata.svg",
  coverartarchive: "coverartarchive.svg",
  tmdb: "tmdb.svg",
  tvmaze: "tvmaze.ico",
};

type ProviderGroup = { label: Message; capability: string; kind?: string };
type SettingsValues = Record<string, string | boolean>;
type ConnectivityResult = {
  results: { id: string; name: string; ok: boolean; latencyMs: number; error?: string }[];
};

function Website({ id, url, name }: { id: string; url: string; name: string }) {
  const icon = icons[id];
  return (
    <div className="provider-website">
      <span className="provider-icon" aria-hidden>
        {icon ? <Image src={`/providers/${icon}`} width={24} height={24} alt="" unoptimized /> : <Globe size={18} />}
      </span>
      <div className="provider-website-text">
        <strong>{name}</strong>
        {url && (
          <a href={url} target="_blank" rel="noopener noreferrer">
            {url.replace(/\/$/, "")} <ExternalLink size={12} aria-hidden />
          </a>
        )}
      </div>
    </div>
  );
}

function ProviderGroups({
  groups,
  providers,
  disabledProviders,
  onToggle,
  busy,
}: {
  groups: ProviderGroup[];
  providers: ScraperProvider[];
  disabledProviders: Set<string>;
  onToggle: (id: string) => void;
  busy: boolean;
}) {
  const tr = useTranslation();
  return groups.map((group) => {
    const matches = providers.filter((provider) =>
      provider.capabilities.includes(group.capability) && (!group.kind || provider.kinds.includes(group.kind)),
    );
    if (matches.length === 0) return null;
    return (
      <section className="provider-group" key={group.label}>
        <h3>{tr(group.label)}</h3>
        <ul>
          {matches.map((provider) => {
            const enabled = !disabledProviders.has(provider.id);
            const coverArchive = group.kind === "album" && provider.id === "musicbrainz";
            return (
              <li className="provider-row" key={provider.id}>
                <div className="provider-sites">
                  {coverArchive ? (
                    <>
                      <Website id="coverartarchive" name="Cover Art Archive" url="https://coverartarchive.org/" />
                      <small>{tr("由 {0} 的开关控制", provider.name)}</small>
                    </>
                  ) : (
                    <Website id={provider.id} name={provider.name} url={provider.website ?? ""} />
                  )}
                  {provider.id === "wikimedia" && (
                    <>
                      <Website id="wikidata" name="Wikidata" url="https://www.wikidata.org/" />
                      <small>{tr("查找艺术家照片需要启用 MusicBrainz。")}</small>
                    </>
                  )}
                </div>
                <label className="provider-toggle">
                  <span>{enabled ? tr("已启用") : tr("已停用")}</span>
                  <input
                    type="checkbox"
                    role="switch"
                    aria-label={`${provider.name} · ${tr(group.label)}`}
                    checked={enabled}
                    onChange={() => onToggle(provider.id)}
                    disabled={busy}
                  />
                </label>
              </li>
            );
          })}
        </ul>
      </section>
    );
  });
}

function ScraperForm({
  raw,
  music,
  media,
}: {
  raw: SettingGroup;
  music: ScraperProvider[];
  media: ScraperProvider[];
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const initial = Object.fromEntries(raw.items.map(({ key, value }) => [key, value])) as SettingsValues;
  const [edits, setEdits] = useState<SettingsValues>({});
  const values = { ...initial, ...edits };
  const [customKeyOverride, setCustomKeyOverride] = useState<boolean>();
  const useCustomKey = customKeyOverride ?? Boolean(String(initial.tmdb_api_key ?? "").trim());
  const [showKey, setShowKey] = useState(false);
  const [visibleKeys, setVisibleKeys] = useState<Record<string, boolean>>({});
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);
  const tmdb = media.find((provider) => provider.id === "tmdb");
  const hasBuiltinKey = Boolean(tmdb?.hasBuiltinKey);
  const tmdbKey = String(values.tmdb_api_key ?? "");
  const proxyUrl = String(values.proxy_url ?? "");
  const disabledProviders = new Set(String(values.disabled_providers ?? "").split(/[\s,]+/).filter(Boolean));
  const disabledValue = [...disabledProviders].sort().join(",");
  const changedProviders = disabledValue !== String(initial.disabled_providers ?? "");
  const changes: SettingsValues = {
    ...values,
    disabled_providers: disabledValue,
    proxy_url: proxyUrl.trim(),
    assrt_token: String(values.assrt_token ?? "").trim(),
    opensubtitles_api_key: String(values.opensubtitles_api_key ?? "").trim(),
    tmdb_api_key: hasBuiltinKey && !useCustomKey ? "" : tmdbKey.trim(),
  };
  const dirty = raw.items.some(({ key }) => changes[key] !== initial[key]);

  const save = useMutation({
    mutationFn: () => request<SettingGroup>(systemSettingsEndpoint, jsonBody("POST", {
      ...raw,
      items: raw.items.filter(({ key }) => changes[key] !== initial[key])
        .map((item) => ({ ...item, value: changes[item.key] })),
    })),
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: scraperSettingQuery.queryKey }),
        client.invalidateQueries({ queryKey: mediaScrapeProvidersQuery.queryKey }),
        client.invalidateQueries({ queryKey: musicProvidersQuery.queryKey }),
        client.invalidateQueries({ queryKey: subtitleProvidersKey }),
      ]);
      setEdits({});
      setCustomKeyOverride(undefined);
      setSaved(true);
    },
    onError: (err) => setError(err instanceof Error ? err.message : tr("保存刮削来源配置失败")),
  });

  const test = useMutation({
    mutationFn: () => request<ConnectivityResult>(
      "/api/music/scrape/test",
      jsonBody("POST", { proxyUrl: proxyUrl.trim() }),
    ),
    onError: (err) => setError(err instanceof Error ? err.message : tr("测试连通性失败")),
  });

  const busy = save.isPending || test.isPending;
  const validProxy = !proxyUrl.trim() || /^(https?|socks5h?):\/\/[^/\s]+/i.test(proxyUrl.trim());

  function change(key: string, value: string | boolean) {
    setEdits((current) => ({ ...current, [key]: value }));
    setSaved(false);
    setError("");
    if (key === "proxy_url" || key === "disabled_providers") test.reset();
  }

  function toggleProvider(id: string) {
    if (disabledProviders.has(id)) disabledProviders.delete(id);
    else disabledProviders.add(id);
    change("disabled_providers", [...disabledProviders].sort().join(","));
  }

  function checkProxy() {
    if (validProxy) return true;
    setError("无效的代理地址，请使用例如 http://127.0.0.1:7897 或 socks5://127.0.0.1:7897");
    return false;
  }

  const providerProps = { disabledProviders, onToggle: toggleProvider, busy };

  return (
    <form className="provider-settings" onSubmit={(event) => {
      event.preventDefault();
      if (!checkProxy()) return;
      if (hasBuiltinKey && useCustomKey && !tmdbKey.trim()) {
        setError("请输入自定义 TMDB API Key，或关闭覆盖以使用内置 Key。");
        return;
      }
      setError("");
      save.mutate();
    }}>
      <p className="provider-order">{tr("同一用途有多个来源时，按列表顺序尝试。")}</p>
      <section className="panel">
        <div className="panel-bar"><h2><Music2 size={18} />{tr("音乐")}</h2></div>
        <div className="settings-body form">
          <ProviderGroups groups={musicGroups} providers={music} {...providerProps} />
          <label className="token-perm-option">
            <input type="checkbox" checked={Boolean(values.auto_scrape_music)} disabled={busy}
              onChange={(event) => change("auto_scrape_music", event.target.checked)} />
            <span>
              <strong>{tr("新增音乐自动增量刮削")}</strong>
              <small>{tr("扫描到缺少标签或封面的新曲目时自动匹配元数据并保存封面；存在多个候选时保留到待确认队列。")}</small>
            </span>
          </label>
        </div>
      </section>

      <section className="panel">
        <div className="panel-bar"><h2><Film size={18} />{tr("媒体")}</h2></div>
        <div className="settings-body form">
          <ProviderGroups groups={mediaGroups} providers={media} {...providerProps} />
          {tmdb && (
            <details className="provider-key">
              <summary>
                <span className="provider-key-title">
                  <strong>{tr("TMDB API Key / Read Access Token")}</strong>
                  <span className={(hasBuiltinKey || Boolean(tmdbKey.trim())) ? "task-state active" : "task-state"}>
                    {hasBuiltinKey
                      ? (useCustomKey ? tr("已使用自定义 Key") : tr("已使用内置 Key"))
                      : (tmdbKey.trim() ? tr("已使用自定义 Key") : tr("未配置"))}
                  </span>
                </span>
              </summary>
              <div className="form provider-key-fields">
                {hasBuiltinKey && (
                  <div className="provider-key-modes" role="radiogroup" aria-label={tr("TMDB API Key / Read Access Token")}>
                    <label className={`provider-key-mode${!useCustomKey ? " active" : ""}`}>
                      <input
                        type="radio"
                        name="tmdb-key-mode"
                        checked={!useCustomKey}
                        disabled={busy}
                        onChange={() => {
                          setCustomKeyOverride(false);
                          setSaved(false);
                          setError("");
                        }}
                      />
                      <span>
                        <strong>{tr("使用内置 Key（默认）")}</strong>
                        <small>{tr("当前版本已内置默认 TMDB Key，无需配置即可直接刮削电影与剧集。")}</small>
                      </span>
                    </label>
                    <label className={`provider-key-mode${useCustomKey ? " active" : ""}`}>
                      <input
                        type="radio"
                        name="tmdb-key-mode"
                        checked={useCustomKey}
                        disabled={busy}
                        onChange={() => {
                          setCustomKeyOverride(true);
                          setSaved(false);
                          setError("");
                        }}
                      />
                      <span>
                        <strong>{tr("使用自定义 Key")}</strong>
                        <small>{tr("保存后将覆盖内置 Key；切回内置即可恢复默认配置。")}</small>
                      </span>
                    </label>
                  </div>
                )}
                {(!hasBuiltinKey || useCustomKey) && (
                  <div className="provider-key-fields">
                    <label htmlFor="tmdb-api-key">{tr("TMDB API Key / Read Access Token")}</label>
                    <div className="provider-key-input">
                      <input id="tmdb-api-key" type={showKey ? "text" : "password"} value={tmdbKey} disabled={busy}
                        placeholder={tr("输入 TMDB v3 API Key 或 v4 Read Access Token")}
                        onChange={(event) => change("tmdb_api_key", event.target.value)} />
                      <button type="button" className="btn" aria-label={showKey ? tr("隐藏密钥") : tr("显示密钥")}
                        onClick={() => setShowKey((visible) => !visible)}>
                        {showKey ? <EyeOff size={15} /> : <Eye size={15} />}
                      </button>
                    </div>
                    <a href="https://www.themoviedb.org/settings/api" target="_blank" rel="noopener noreferrer">
                      {tr("前往 TMDB 申请 API Key")} <ExternalLink size={12} aria-hidden />
                    </a>
                  </div>
                )}
                <small>{tr("本产品使用 TMDB API，但未获得 TMDB 的认可或认证。")}</small>
              </div>
            </details>
          )}
          {subtitleKeys.some(({ key }) => key in initial) && (
            <section className="provider-group">
              <h3>{tr("字幕")}</h3>
              <div className="provider-key-fields">
                {subtitleKeys.filter(({ key }) => key in initial).map(({ key, label, website }) => {
                  const val = String(values[key] ?? "");
                  const configured = String(initial[key] ?? "").trim() !== "";
                  const visible = Boolean(visibleKeys[key]);
                  return (
                    <details className="provider-key" key={key}>
                      <summary>
                        <span className="provider-key-title">
                          <strong>{label}</strong>
                          <span className={configured ? "task-state active" : "task-state"}>
                            {configured ? tr("已配置") : tr("未配置")}
                          </span>
                        </span>
                      </summary>
                      <div className="form provider-key-fields">
                        <label htmlFor={`subtitle-key-${key}`}>{label}</label>
                        <div className="provider-key-input">
                          <input
                            id={`subtitle-key-${key}`}
                            type={visible ? "text" : "password"}
                            autoComplete="off"
                            value={val}
                            disabled={busy}
                            onChange={(event) => change(key, event.target.value)}
                          />
                          <button
                            type="button"
                            className="btn"
                            aria-label={visible ? tr("隐藏密钥") : tr("显示密钥")}
                            onClick={() => setVisibleKeys((curr) => ({ ...curr, [key]: !curr[key] }))}
                          >
                            {visible ? <EyeOff size={15} /> : <Eye size={15} />}
                          </button>
                        </div>
                        <a href={website} target="_blank" rel="noopener noreferrer">
                          {tr("获取字幕源密钥")} <ExternalLink size={12} aria-hidden />
                        </a>
                      </div>
                    </details>
                  );
                })}
              </div>
            </section>
          )}
          <label>
            {tr("默认影视刮削语言")}
            <select value={String(values.tmdb_language || "zh-CN")} disabled={busy}
              onChange={(event) => change("tmdb_language", event.target.value)}>
              {languages.map(({ value, label }) => <option key={value} value={value}>{label}</option>)}
            </select>
          </label>
          <label className="token-perm-option">
            <input type="checkbox" checked={Boolean(values.auto_scrape_media)} disabled={busy}
              onChange={(event) => change("auto_scrape_media", event.target.checked)} />
            <span>
              <strong>{tr("新增影视自动增量刮削")}</strong>
              <small>{tr("扫描到新增且无本地 NFO 的电影或剧集时自动刮削并下载海报；存在多个相近候选时保留到待确认队列。")}</small>
            </span>
          </label>
        </div>
      </section>

      <section className="panel" id="proxy">
        <div className="panel-bar"><h2><Globe size={18} />{tr("全局网络代理")}</h2></div>
        <div className="settings-body form">
          <label>
            {tr("代理地址")}
            <input value={proxyUrl} disabled={busy} placeholder="http://127.0.0.1:7897"
              onChange={(event) => change("proxy_url", event.target.value)} />
            <small>{tr("用于服务端对外请求（元数据刮削、歌词、封面下载等），支持 HTTP / HTTPS / SOCKS5，保存后立即生效。留空则直连或使用环境变量。")}</small>
          </label>
          <div className="inline-actions">
            <button type="button" className="btn" disabled={busy || changedProviders ||
              [...music, ...media].every((provider) => disabledProviders.has(provider.id))}
              onClick={() => {
                if (!checkProxy()) return;
                setError("");
                test.mutate();
              }}>
              <Activity size={15} />
              {test.isPending ? tr("正在测试…") : tr("测试已启用的来源")}
            </button>
            {changedProviders && <small>{tr("保存来源开关后可测试连通性。")}</small>}
          </div>
          {test.data?.results.map((result) => (
            <div className="provider-test" key={result.id}>
              <strong>{result.name}</strong>
              <span className={result.ok ? "task-state active" : "task-state"}>
                {result.ok ? tr("可访问") : tr("不可访问")}
              </span>
              <small>{result.latencyMs} ms</small>
              {result.error && <small className="error-text">{tr.message(result.error)}</small>}
            </div>
          ))}
        </div>
      </section>

      <div className="provider-actions inline-actions">
        <button type="submit" className="btn primary" disabled={busy || !dirty}>
          <Save size={15} />{save.isPending ? tr("正在保存…") : tr("保存配置")}
        </button>
        {error && <span role="alert" className="error-text">{tr.message(error)}</span>}
        {saved && !error && <span role="status">{tr("已保存刮削来源配置。")}</span>}
      </div>
    </form>
  );
}

export function ScraperSettings() {
  const tr = useTranslation();
  const setting = useQuery(scraperSettingQuery);
  const music = useQuery(musicProvidersQuery);
  const media = useQuery(mediaScrapeProvidersQuery);
  const failed = [setting, music, media].find((query) => query.isError);

  return (
    <>
      <PageHeading title={tr("刮削来源")} description={tr("管理音乐与影视会访问的外部来源，以及刮削使用的网络代理。")} />
      {failed ? <QueryError error={failed.error} retry={failed.refetch} /> :
        setting.data && music.data && media.data ? (
          <ScraperForm raw={setting.data} music={music.data} media={media.data} />
        ) : <Loading />}
    </>
  );
}
