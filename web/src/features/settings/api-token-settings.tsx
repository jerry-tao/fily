"use client";

import { useTranslation } from "@/i18n/provider";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Copy, ExternalLink, KeySquare, Plus, ShieldCheck, Terminal, Trash2 } from "lucide-react";
import { useRef, useState } from "react";
import { Dialog, Loading, PageHeading, QueryError } from "@/components/workspace";
import { formatTime } from "@/lib/format";
import {
  apiTokensQuery,
  createAPIToken,
  revokeAPIToken,
  type APIToken,
  type APITokenPermission,
  type CreateAPITokenResult,
} from "./api-tokens-api";

const expiryOptions = [
  { value: 30, label: "30 天" },
  { value: 90, label: "90 天" },
  { value: 365, label: "1 年" },
  { value: 0, label: "永不过期" },
] as const;

function CreateTokenDialog({ close }: { close: () => void }) {
  const tr = useTranslation();
  const client = useQueryClient();
  const tokenInput = useRef<HTMLInputElement>(null);
  const [name, setName] = useState("");
  const [permission, setPermission] = useState<APITokenPermission>("read");
  const [expiresInDays, setExpiresInDays] = useState<number>(90);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [created, setCreated] = useState<CreateAPITokenResult | null>(null);
  const [copied, setCopied] = useState(false);
  const [notice, setNotice] = useState("");

  async function submit() {
    if (saving || !name.trim()) return;
    setError("");
    setSaving(true);
    try {
      const result = await createAPIToken({
        name: name.trim(),
        permission,
        expiresInDays: expiresInDays || undefined,
      });
      setCreated(result);
      await client.invalidateQueries({ queryKey: apiTokensQuery.queryKey });
    } catch (err) {
      setError(err instanceof Error ? err.message : "创建 API 密钥失败");
    } finally {
      setSaving(false);
    }
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setNotice("已复制 API 密钥。");
    } catch {
      tokenInput.current?.focus();
      tokenInput.current?.select();
      setNotice("密钥已选中，请使用系统复制命令。");
    }
  }

  if (created) {
    const origin = typeof window !== "undefined" ? window.location.origin : "http://127.0.0.1:8000";
    const sample = `curl -H "Authorization: Bearer ${created.token}" ${origin}/api/buckets`;
    return (
      <Dialog title={tr("API 密钥已创建")} close={close} busy={false}>
        <div className="form save-key">
          <p className="key-warning">
            {tr("此密钥仅显示这一次，关闭后无法再次查看，请立即复制并妥善保存。")}
          </p>
          <label>
            {tr("访问密钥")}
            <input
              ref={tokenInput}
              value={created.token}
              readOnly
              spellCheck={false}
              onFocus={(e) => e.currentTarget.select()}
            />
          </label>
          <div className="inline-actions">
            <button type="button" className="btn primary" onClick={() => void copy(created.token)}>
              {copied ? <Check size={15} /> : <Copy size={15} />}
              {copied ? tr("已复制") : tr("复制密钥")}
            </button>
          </div>
          {notice && <p role="status">{tr.message(notice)}</p>}
          <div className="token-snippet">
            <strong>{tr("调用示例")}</strong>
            <pre>
              <code>{sample}</code>
            </pre>
          </div>
        </div>
        <div className="actions">
          <button type="button" className="btn" onClick={close}>
            {tr("完成")}
          </button>
        </div>
      </Dialog>
    );
  }

  return (
    <Dialog title={tr("新建 API 密钥")} close={close} busy={saving}>
      <form
        className="form"
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
      >
        <label>
          {tr("密钥名称")}
          <input
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder={tr("例如：MCP 客户端、备份脚本")}
            maxLength={64}
            autoFocus
            disabled={saving}
          />
        </label>
        <fieldset className="token-perm-group" disabled={saving}>
          <legend>{tr("访问权限")}</legend>
          <label className="token-perm-option">
            <input
              type="radio"
              name="token-permission"
              value="read"
              checked={permission === "read"}
              onChange={() => setPermission("read")}
            />
            <span>
              <strong>{tr("只读")}</strong>
              <small>{tr("列出存储桶、浏览目录、搜索和下载文件。")}</small>
            </span>
          </label>
          <label className="token-perm-option">
            <input
              type="radio"
              name="token-permission"
              value="write"
              checked={permission === "write"}
              onChange={() => setPermission("write")}
            />
            <span>
              <strong>{tr("读写")}</strong>
              <small>{tr("在只读基础上允许上传、新建目录、复制、移动和删除文件。")}</small>
            </span>
          </label>
        </fieldset>
        <label>
          {tr("有效期")}
          <select
            value={expiresInDays}
            onChange={(e) => setExpiresInDays(Number(e.target.value))}
            disabled={saving}
          >
            {expiryOptions.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {tr(opt.label)}
              </option>
            ))}
          </select>
        </label>
        {error && (
          <p className="error-text" role="alert">
            {tr.message(error)}
          </p>
        )}
        <div className="actions">
          <button type="button" className="btn" onClick={close} disabled={saving}>
            {tr("取消")}
          </button>
          <button className="btn primary" disabled={saving || !name.trim()}>
            {saving ? tr("正在创建…") : tr("创建密钥")}
          </button>
        </div>
      </form>
    </Dialog>
  );
}

function RevokeTokenDialog({ token, close }: { token: APIToken; close: () => void }) {
  const tr = useTranslation();
  const client = useQueryClient();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  async function confirm() {
    if (saving) return;
    setSaving(true);
    setError("");
    try {
      await revokeAPIToken(token.id);
      await client.invalidateQueries({ queryKey: apiTokensQuery.queryKey });
      close();
    } catch (err) {
      setError(err instanceof Error ? err.message : "吊销 API 密钥失败");
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog title={tr("吊销 API 密钥")} close={close} busy={saving}>
      <div className="form save-key">
        <p className="key-warning">
          {tr("确认吊销密钥「{0}」（{1}…）？吊销后立即失效，使用该密钥的脚本或客户端将无法继续访问。", token.name, token.prefix)}
        </p>
        {error && (
          <p className="error-text" role="alert">
            {tr.message(error)}
          </p>
        )}
      </div>
      <div className="actions">
        <button type="button" className="btn" onClick={close} disabled={saving}>
          {tr("取消")}
        </button>
        <button type="button" className="btn danger" onClick={() => void confirm()} disabled={saving}>
          {saving ? tr("正在吊销…") : tr("确认吊销")}
        </button>
      </div>
    </Dialog>
  );
}

export function APITokenSettings() {
  const tr = useTranslation();
  const tokens = useQuery(apiTokensQuery);
  const [creating, setCreating] = useState(false);
  const [revoking, setRevoking] = useState<APIToken | null>(null);
  const now = tokens.dataUpdatedAt;
  const items = tokens.data ?? [];

  return (
    <>
      <PageHeading
        title={tr("API 密钥")}
        description={tr("供脚本和 MCP 客户端通过 Bearer 密钥访问文件接口，不包含系统设置与其他媒体库。")}
        action={
          <button type="button" className="btn primary" onClick={() => setCreating(true)}>
            <Plus size={16} />
            {tr("新建 API 密钥")}
          </button>
        }
      />
      {tokens.isPending ? (
        <Loading />
      ) : tokens.isError ? (
        <QueryError error={tokens.error} retry={tokens.refetch} />
      ) : (
        <div className="token-settings-grid">
          <section className="panel">
            <div className="panel-bar">
              <h2>
                <KeySquare size={19} />
                {tr("已创建的密钥")}
              </h2>
            </div>
            {items.length === 0 ? (
              <div className="empty compact" role="status">
                <KeySquare size={28} />
                <h3>{tr("还没有 API 密钥")}</h3>
                <p>{tr("创建密钥后，脚本或 MCP 客户端即可使用 Authorization: Bearer 访问文件接口。")}</p>
                <button type="button" className="btn" onClick={() => setCreating(true)}>
                  <Plus size={15} />
                  {tr("新建 API 密钥")}
                </button>
              </div>
            ) : (
              <div className="token-list">
                {items.map((item) => {
                  const expired = Boolean(item.expiresAt && new Date(item.expiresAt).getTime() <= now);
                  return (
                    <div className="token-row" key={item.id}>
                      <div className="token-main">
                        <div className="token-title">
                          <strong>{item.name}</strong>
                          <code className="token-prefix">{item.prefix}…</code>
                          <span className={item.permission === "write" ? "token-perm write" : "token-perm"}>
                            {item.permission === "write" ? tr("读写") : tr("只读")}
                          </span>
                          <span className={expired ? "task-state problem" : "task-state active"}>
                            {expired ? tr("已过期") : tr("有效")}
                          </span>
                        </div>
                        <div className="token-meta">
                          <span>
                            {tr("创建于")}{" "}
                            <time dateTime={item.createdAt}>{formatTime(item.createdAt, tr.locale)}</time>
                          </span>
                          <span>
                            {tr("最近使用")}{" "}
                            {item.lastUsedAt ? (
                              <time dateTime={item.lastUsedAt}>{formatTime(item.lastUsedAt, tr.locale)}</time>
                            ) : (
                              tr("从未使用")
                            )}
                          </span>
                          <span>
                            {tr("有效期")}{" "}
                            {item.expiresAt ? (
                              <time dateTime={item.expiresAt}>{formatTime(item.expiresAt, tr.locale)}</time>
                            ) : (
                              tr("永不过期")
                            )}
                          </span>
                        </div>
                      </div>
                      <button
                        type="button"
                        className="btn danger"
                        onClick={() => setRevoking(item)}
                      >
                        <Trash2 size={15} />
                        {tr("吊销")}
                      </button>
                    </div>
                  );
                })}
              </div>
            )}
          </section>

          <section className="panel">
            <div className="panel-bar">
              <h2>
                <Terminal size={19} />
                {tr("接口范围与调用方式")}
              </h2>
              <div className="inline-actions">
                <a className="btn" href="/api/docs" target="_blank" rel="noreferrer">
                  <ExternalLink size={15} />
                  {tr("查看接口文档")}
                </a>
                <a className="btn" href="/api/openapi.json" target="_blank" rel="noreferrer">
                  OpenAPI JSON
                </a>
                <a className="btn" href="/api/docs.md" target="_blank" rel="noreferrer">
                  Markdown
                </a>
              </div>
            </div>
            <div className="settings-body token-usage">
              <p>
                <ShieldCheck size={16} />
                {tr("API 密钥仅限访问文件接口，无法修改存储桶配置、系统设置、同步密钥、审计日志或其他媒体库。")}
              </p>
              <div className="token-usage-list">
                <div>
                  <strong>{tr("请求头格式")}</strong>
                  <code>Authorization: Bearer &lt;API_TOKEN&gt;</code>
                </div>
                <div>
                  <strong>{tr("只读接口（read / write）")}</strong>
                  <code>
                    GET /api/buckets · GET /api/buckets/&#123;id&#125;/file · GET /api/files/&#123;id&#125; · GET /api/search/files · GET /file/&#123;bucket&#125;/&#123;path&#125;
                  </code>
                </div>
                <div>
                  <strong>{tr("写入接口（仅 write）")}</strong>
                  <code>
                    POST /file/?file=/&#123;bucket&#125;/&#123;path&#125; · POST /file/?dir&amp;file=... · POST /file/?copy|move|rename&amp;source=...&amp;file=... · DELETE /file/&#123;bucket&#125;/&#123;path&#125;
                  </code>
                </div>
              </div>
            </div>
          </section>
        </div>
      )}
      {creating && <CreateTokenDialog close={() => setCreating(false)} />}
      {revoking && <RevokeTokenDialog token={revoking} close={() => setRevoking(null)} />}
    </>
  );
}
