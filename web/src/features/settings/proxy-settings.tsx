"use client";

import { useState } from "react";
import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Activity, Globe, Save } from "lucide-react";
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

const proxySettingQuery = queryOptions({
  queryKey: ["system-settings", "Scraper"],
  queryFn: async ({ signal }) => {
    const groups = await request<SettingGroup[]>(systemSettingsEndpoint, { signal });
    const group = groups.find((g) => g.group === "Scraper");
    if (!group) {
      throw new Error("后端未注册网络代理设置项，请确认服务端已更新。");
    }
    const item = group.items.find((i) => i.key === "proxy_url");
    return {
      proxyUrl: String(item?.value ?? ""),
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
  raw,
}: {
  proxyUrl: string;
  raw: SettingGroup;
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const [value, setValue] = useState(proxyUrl);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState("");
  const [testResult, setTestResult] = useState<ScraperTestResponse | null>(null);

  const mutation = useMutation({
    mutationFn: async (nextProxy: string) => {
      const payload: SettingGroup = {
        ...raw,
        items: raw.items.map((item) =>
          item.key === "proxy_url" ? { ...item, value: nextProxy } : item,
        ),
      };
      return request<SettingGroup>(
        systemSettingsEndpoint,
        jsonBody("POST", payload),
      );
    },
    onSuccess: async () => {
      setError("");
      setSaved(true);
      await client.invalidateQueries({ queryKey: proxySettingQuery.queryKey });
    },
    onError: (err) => {
      setSaved(false);
      setError(err instanceof Error ? err.message : "保存网络代理配置失败");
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
  const dirty = value.trim() !== proxyUrl.trim();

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
          {tr("全局网络代理")}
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
          mutation.mutate(trimmed);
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

        {error && (
          <p role="alert" className="error-text">
            {tr.message(error)}
          </p>
        )}
        {saved && <p role="status">{tr("已保存网络代理配置。")}</p>}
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
        title={tr("网络代理")}
        description={tr("配置对外请求使用的全局 HTTP / SOCKS5 代理。")}
      />
      {setting.isPending ? (
        <Loading />
      ) : setting.isError ? (
        <QueryError error={setting.error} retry={setting.refetch} />
      ) : (
        <ProxyForm
          key={setting.data.proxyUrl}
          proxyUrl={setting.data.proxyUrl}
          raw={setting.data.raw}
        />
      )}
    </>
  );
}
