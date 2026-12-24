"use client";

import { useState } from "react";
import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Activity, Eye, EyeOff, Film, Globe, Save } from "lucide-react";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { useTranslation } from "@/i18n/provider";
import { jsonBody, request } from "@/lib/api-client";
import { systemSettingsEndpoint, type SettingGroup } from "./s3-api";

type ProviderTestResult = {
  id: string;
  name: string;
  ok: boolean;
  latencyMs: number;
  error?: string;
};

type ScraperTestResponse = {
  proxyUrl: string;
  results: ProviderTestResult[];
};

const TMDB_LANGUAGES = [
  { value: "zh-CN", label: "简体中文 (zh-CN)" },
  { value: "zh-TW", label: "繁體中文 (zh-TW)" },
  { value: "en-US", label: "English (en-US)" },
  { value: "ja-JP", label: "日本語 (ja-JP)" },
];

const proxySettingQuery = queryOptions({
  queryKey: ["system-settings", "Scraper"],
  queryFn: async ({ signal }) => {
    const groups = await request<SettingGroup[]>(systemSettingsEndpoint, { signal });
    const group = groups.find((g) => g.group === "Scraper");
    if (!group) {
      throw new Error("后端未注册网络代理设置项，请确认服务端已更新。");
    }
    const get = (key: string, fallback = "") =>
      String(group.items.find((item) => item.key === key)?.value ?? fallback);
    return {
      proxyUrl: get("proxy_url"),
      tmdbApiKey: get("tmdb_api_key"),
      tmdbLanguage: get("tmdb_language", "zh-CN") || "zh-CN",
      raw: group,
    };
  },
  staleTime: 0,
});

function validateProxy(trimmed: string): string {
  if (trimmed && !/^(https?|socks5h?):\/\/[^/\s]+/i.test(trimmed)) {
    return "无效的代理地址，请使用例如 http://127.0.0.1:7897 或 socks5://127.0.0.1:7897";
  }
  return "";
}

function ProxyForm({
  proxyUrl,
  tmdbApiKey,
  tmdbLanguage,
  raw,
}: {
  proxyUrl: string;
  tmdbApiKey: string;
  tmdbLanguage: string;
  raw: SettingGroup;
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const [value, setValue] = useState(proxyUrl);
  const [apiKey, setApiKey] = useState(tmdbApiKey);
  const [language, setLanguage] = useState(tmdbLanguage);
  const [showKey, setShowKey] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState("");
  const [testResult, setTestResult] = useState<ScraperTestResponse | null>(null);

  const mutation = useMutation({
    mutationFn: async (next: {
      proxyUrl: string;
      tmdbApiKey: string;
      tmdbLanguage: string;
    }) => {
      const payload: SettingGroup = {
        ...raw,
        items: raw.items.map((item) => {
          if (item.key === "proxy_url") return { ...item, value: next.proxyUrl };
          if (item.key === "tmdb_api_key") return { ...item, value: next.tmdbApiKey };
          if (item.key === "tmdb_language") return { ...item, value: next.tmdbLanguage };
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
        client.invalidateQueries({ queryKey: proxySettingQuery.queryKey }),
        client.invalidateQueries({ queryKey: ["media", "scrape-providers"] }),
      ]);
    },
    onError: (err) => {
      setSaved(false);
      setError(err instanceof Error ? err.message : "保存刮削与代理配置失败");
    },
  });

  const testMutation = useMutation({
    mutationFn: (nextProxy: string) =>
      request<ScraperTestResponse>(
        "/api/music/scrape/test",
        jsonBody("POST", { proxyUrl: nextProxy }),
      ),
    onSuccess: (data) => {
      setError("");
      setTestResult(data);
    },
    onError: (err) => {
      setError(err instanceof Error ? err.message : "测试连通性失败");
    },
  });

  const busy = mutation.isPending || testMutation.isPending;
  const dirty =
    value.trim() !== proxyUrl.trim() ||
    apiKey.trim() !== tmdbApiKey.trim() ||
    language !== tmdbLanguage;

  function runTest() {
    const trimmed = value.trim();
    const invalid = validateProxy(trimmed);
    if (invalid) {
      setSaved(false);
      setError(invalid);
      return;
    }
    setError("");
    testMutation.mutate(trimmed);
  }

  return (
    <section className="panel">
      <div className="panel-bar">
        <h2>
          <Globe size={18} />
          {tr("全局网络代理与刮削源")}
        </h2>
        <span className={proxyUrl ? "task-state active" : "task-state"}>
          {proxyUrl ? tr("已配置") : tr("直连")}
        </span>
      </div>
      <form
        className="settings-body form"
        onSubmit={(e) => {
          e.preventDefault();
          const trimmed = value.trim();
          const invalid = validateProxy(trimmed);
          if (invalid) {
            setSaved(false);
            setError(invalid);
            return;
          }
          mutation.mutate({
            proxyUrl: trimmed,
            tmdbApiKey: apiKey.trim(),
            tmdbLanguage: language,
          });
        }}
      >
        <label>
          {tr("代理地址")}
          <input
            value={value}
            disabled={busy}
            placeholder="http://127.0.0.1:7897"
            onChange={(e) => {
              setValue(e.target.value);
              setSaved(false);
              setError("");
            }}
          />
          <small>
            {tr("用于服务端对外请求（元数据刮削、歌词、封面下载等），支持 HTTP / HTTPS / SOCKS5，保存后立即生效。留空则直连或使用环境变量。")}
          </small>
        </label>

        <div
          style={{
            borderTop: "1px solid var(--line)",
            paddingTop: 14,
            display: "flex",
            flexDirection: "column",
            gap: 12,
          }}
        >
          <h3 style={{ display: "flex", alignItems: "center", gap: 6, margin: 0, fontSize: 15 }}>
            <Film size={16} />
            {tr("影视刮削（TMDB）")}
          </h3>
          <label>
            {tr("TMDB API Key / Read Access Token")}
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
              {tr("用于电影与剧集手动刮削（片名、简介、演职员、海报与背景图），可在 themoviedb.org 免费申请。剧集也可免 Key 使用 TVMaze。")}
            </small>
          </label>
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
        </div>

        {error && (
          <p role="alert" className="error-text">
            {tr.message(error)}
          </p>
        )}
        {saved && <p role="status">{tr("已保存代理与刮削配置。")}</p>}
        <div className="inline-actions">
          <button
            type="submit"
            className="btn primary"
            disabled={busy || !dirty}
          >
            <Save size={15} />
            {mutation.isPending ? tr("正在保存…") : tr("保存配置")}
          </button>
          <button
            type="button"
            className="btn"
            disabled={busy}
            onClick={runTest}
          >
            <Activity size={15} />
            {testMutation.isPending ? tr("正在测试…") : tr("测试连通性")}
          </button>
        </div>

        {testResult && (
          <div style={{ borderTop: "1px solid var(--line)", paddingTop: 12, display: "flex", flexDirection: "column", gap: 8 }}>
            <small>
              {testResult.proxyUrl
                ? tr("当前测试路径：通过代理 {0}", testResult.proxyUrl)
                : tr("当前测试路径：直连（未设置代理）")}
            </small>
            {testResult.results.map((item) => (
              <div
                key={item.id}
                style={{
                  display: "flex",
                  flexDirection: "column",
                  gap: 4,
                  padding: "8px 10px",
                  border: "1px solid var(--line)",
                  borderRadius: 8,
                }}
              >
                <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12 }}>
                  <strong>{item.name}</strong>
                  <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                    <small>{item.latencyMs} ms</small>
                    <span className={item.ok ? "task-state active" : "task-state"}>
                      {item.ok ? tr("可访问") : tr("不可访问")}
                    </span>
                  </div>
                </div>
                {item.error && (
                  <small className="error-text" role="alert">
                    {item.error}
                  </small>
                )}
              </div>
            ))}
          </div>
        )}
      </form>
    </section>
  );
}

export function ProxySettings() {
  const tr = useTranslation();
  const setting = useQuery(proxySettingQuery);

  return (
    <>
      <PageHeading
        title={tr("网络代理与刮削")}
        description={tr("配置对外请求使用的全局 HTTP / SOCKS5 代理及 TMDB 影视刮削密钥。")}
      />
      {setting.isPending ? (
        <Loading />
      ) : setting.isError ? (
        <QueryError error={setting.error} retry={setting.refetch} />
      ) : (
        <ProxyForm
          key={`${setting.data.proxyUrl}|${setting.data.tmdbApiKey}|${setting.data.tmdbLanguage}`}
          proxyUrl={setting.data.proxyUrl}
          tmdbApiKey={setting.data.tmdbApiKey}
          tmdbLanguage={setting.data.tmdbLanguage}
          raw={setting.data.raw}
        />
      )}
    </>
  );
}
