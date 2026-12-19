"use client";

import { useTranslation } from "@/i18n/provider";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Copy, Database, KeySquare, Plus, Save, ShieldCheck, Terminal, Trash2 } from "lucide-react";
import { useRef, useState } from "react";
import { Dialog, Loading, PageHeading, QueryError } from "@/components/workspace";
import { formatTime } from "@/lib/format";
import {
  createS3Credential,
  revokeS3Credential,
  s3CredentialsQuery,
  s3SettingQuery,
  saveS3Setting,
  type CreateS3CredentialResult,
  type S3Credential,
  type S3Permission,
  type S3ServerConfig,
} from "./s3-api";

const expiryOptions = [
  { value: 0, label: "永不过期" },
  { value: 30, label: "30 天" },
  { value: 90, label: "90 天" },
  { value: 365, label: "1 年" },
] as const;

function guessEndpoint(listenAddr: string): string {
  const trimmed = listenAddr.trim() || "127.0.0.1:9000";
  if (trimmed.startsWith("http://") || trimmed.startsWith("https://")) return trimmed;
  if (typeof window !== "undefined") {
    const portMatch = trimmed.match(/:(\d+)$/);
    if (trimmed.startsWith("0.0.0.0:") || trimmed.startsWith(":")) {
      const port = portMatch ? portMatch[1] : "9000";
      return `${window.location.protocol}//${window.location.hostname}:${port}`;
    }
  }
  return `http://${trimmed}`;
}

function S3ConfigPanel({ config }: { config: S3ServerConfig }) {
  const tr = useTranslation();
  const client = useQueryClient();
  const [enabled, setEnabled] = useState(config.enabled);
  const [listenAddr, setListenAddr] = useState(config.listenAddr);
  const [corsOrigins, setCorsOrigins] = useState(config.corsOrigins);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [savedNotice, setSavedNotice] = useState("");

  const dirty =
    enabled !== config.enabled ||
    listenAddr.trim() !== config.listenAddr ||
    (corsOrigins.trim() || "*") !== config.corsOrigins;

  async function save() {
    if (saving) return;
    setError("");
    setSavedNotice("");
    if (enabled && !listenAddr.trim()) {
      setError("启用 S3 服务时监听地址不能为空。");
      return;
    }
    setSaving(true);
    try {
      await saveS3Setting(config.raw, { enabled, listenAddr, corsOrigins });
      await client.invalidateQueries({ queryKey: s3SettingQuery.queryKey });
      setSavedNotice(enabled ? "已保存并应用 S3 服务配置。" : "已保存并停止 S3 服务。");
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存 S3 配置失败");
    } finally {
      setSaving(false);
    }
  }

  return (
    <section className="panel">
      <div className="panel-bar">
        <h2>
          <Database size={19} />
          {tr("S3 服务配置")}
        </h2>
        <span className={config.enabled ? "task-state active" : "task-state"}>
          {config.enabled ? tr("已启用") : tr("未启用")}
        </span>
      </div>
      <form
        className="settings-body form"
        onSubmit={(event) => {
          event.preventDefault();
          void save();
        }}
      >
        <label className="token-perm-option">
          <input
            type="checkbox"
            checked={enabled}
            onChange={(e) => {
              setEnabled(e.target.checked);
              setSavedNotice("");
            }}
            disabled={saving}
          />
          <span>
            <strong>{tr("启用 S3 兼容接口")}</strong>
            <small>{tr("在独立端口提供 S3 风格对象存储服务，修改保存后立即生效。")}</small>
          </span>
        </label>

        <label>
          {tr("监听地址")}
          <input
            value={listenAddr}
            onChange={(e) => {
              setListenAddr(e.target.value);
              setSavedNotice("");
            }}
            placeholder="127.0.0.1:9000"
            spellCheck={false}
            disabled={saving}
          />
          <small>
            {tr("本地反代填 127.0.0.1:9000；需要局域网设备直接访问时可填 0.0.0.0:9000。")}
          </small>
        </label>

        <label>
          {tr("CORS 允许来源")}
          <input
            value={corsOrigins}
            onChange={(e) => {
              setCorsOrigins(e.target.value);
              setSavedNotice("");
            }}
            placeholder="*"
            spellCheck={false}
            disabled={saving}
          />
          <small>
            {tr("多个来源用英文逗号分隔（如 app://obsidian.md,http://localhost:3000），* 表示允许全部来源。")}
          </small>
        </label>

        {error && (
          <p className="error-text" role="alert">
            {tr.message(error)}
          </p>
        )}
        {savedNotice && <p role="status">{tr.message(savedNotice)}</p>}

        <div className="inline-actions">
          <button className="btn primary" disabled={saving || !dirty}>
            <Save size={15} />
            {saving ? tr("正在保存…") : tr("保存配置")}
          </button>
        </div>
      </form>
    </section>
  );
}

function CreateS3CredentialDialog({
  listenAddr,
  close,
}: {
  listenAddr: string;
  close: () => void;
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const accessInput = useRef<HTMLInputElement>(null);
  const secretInput = useRef<HTMLInputElement>(null);
  const [name, setName] = useState("");
  const [permission, setPermission] = useState<S3Permission>("write");
  const [expiresInDays, setExpiresInDays] = useState<number>(0);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [created, setCreated] = useState<CreateS3CredentialResult | null>(null);
  const [copiedField, setCopiedField] = useState<"" | "access" | "secret">("");
  const [notice, setNotice] = useState("");

  async function submit() {
    if (saving || !name.trim()) return;
    setError("");
    setSaving(true);
    try {
      const result = await createS3Credential({
        name: name.trim(),
        permission,
        expiresInDays: expiresInDays || undefined,
      });
      setCreated(result);
      await client.invalidateQueries({ queryKey: s3CredentialsQuery.queryKey });
    } catch (err) {
      setError(err instanceof Error ? err.message : "创建 S3 密钥失败");
    } finally {
      setSaving(false);
    }
  }

  async function copy(field: "access" | "secret", text: string) {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedField(field);
      setNotice(field === "access" ? "已复制 Access Key ID。" : "已复制 Secret Access Key。");
    } catch {
      const ref = field === "access" ? accessInput.current : secretInput.current;
      ref?.focus();
      ref?.select();
      setNotice("密钥已选中，请使用系统复制命令。");
    }
  }

  if (created) {
    const endpoint = guessEndpoint(listenAddr);
    const sample = `AWS_ACCESS_KEY_ID=${created.accessKeyId} \\\nAWS_SECRET_ACCESS_KEY=${created.secretAccessKey} \\\naws --endpoint-url ${endpoint} s3 ls`;
    return (
      <Dialog title={tr("S3 密钥已创建")} close={close} busy={false}>
        <div className="form save-key">
          <p className="key-warning">
            {tr("Secret Access Key 仅显示这一次，关闭后无法再次查看，请立即复制并妥善保存。")}
          </p>
          <label>
            Access Key ID
            <input
              ref={accessInput}
              value={created.accessKeyId}
              readOnly
              spellCheck={false}
              onFocus={(e) => e.currentTarget.select()}
            />
          </label>
          <div className="inline-actions">
            <button
              type="button"
              className="btn"
              onClick={() => void copy("access", created.accessKeyId)}
            >
              {copiedField === "access" ? <Check size={15} /> : <Copy size={15} />}
              {copiedField === "access" ? tr("已复制") : tr("复制 Access Key")}
            </button>
          </div>
          <label>
            Secret Access Key
            <input
              ref={secretInput}
              value={created.secretAccessKey}
              readOnly
              spellCheck={false}
              onFocus={(e) => e.currentTarget.select()}
            />
          </label>
          <div className="inline-actions">
            <button
              type="button"
              className="btn primary"
              onClick={() => void copy("secret", created.secretAccessKey)}
            >
              {copiedField === "secret" ? <Check size={15} /> : <Copy size={15} />}
              {copiedField === "secret" ? tr("已复制") : tr("复制 Secret Key")}
            </button>
          </div>
          {notice && <p role="status">{tr.message(notice)}</p>}
          <div className="token-snippet">
            <strong>{tr("连接示例")}</strong>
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
    <Dialog title={tr("新建 S3 密钥")} close={close} busy={saving}>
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
            placeholder={tr("例如：备份脚本、同步客户端")}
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
              name="s3-permission"
              value="write"
              checked={permission === "write"}
              onChange={() => setPermission("write")}
            />
            <span>
              <strong>{tr("读写")}</strong>
              <small>{tr("允许列出、读取、上传、分片上传、复制和删除对象。")}</small>
            </span>
          </label>
          <label className="token-perm-option">
            <input
              type="radio"
              name="s3-permission"
              value="read"
              checked={permission === "read"}
              onChange={() => setPermission("read")}
            />
            <span>
              <strong>{tr("只读")}</strong>
              <small>{tr("仅允许列出存储桶、列举对象和下载文件。")}</small>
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

function RevokeS3CredentialDialog({
  credential,
  close,
}: {
  credential: S3Credential;
  close: () => void;
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  async function confirm() {
    if (saving) return;
    setSaving(true);
    setError("");
    try {
      await revokeS3Credential(credential.id);
      await client.invalidateQueries({ queryKey: s3CredentialsQuery.queryKey });
      close();
    } catch (err) {
      setError(err instanceof Error ? err.message : "吊销 S3 密钥失败");
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog title={tr("吊销 S3 密钥")} close={close} busy={saving}>
      <div className="form save-key">
        <p className="key-warning">
          {tr(
            "确认吊销 S3 密钥「{0}」（{1}）？吊销后立即失效，使用该密钥的客户端将无法继续访问。",
            credential.name,
            credential.accessKeyId,
          )}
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

export function S3Settings() {
  const tr = useTranslation();
  const config = useQuery(s3SettingQuery);
  const credentials = useQuery(s3CredentialsQuery);
  const [creating, setCreating] = useState(false);
  const [revoking, setRevoking] = useState<S3Credential | null>(null);
  const [copiedId, setCopiedId] = useState<number | null>(null);

  const now = credentials.dataUpdatedAt;
  const items = credentials.data ?? [];
  const listenAddr = config.data?.listenAddr ?? "127.0.0.1:9000";

  async function copyAccessKey(item: S3Credential) {
    try {
      await navigator.clipboard.writeText(item.accessKeyId);
      setCopiedId(item.id);
      setTimeout(() => setCopiedId((prev) => (prev === item.id ? null : prev)), 2000);
    } catch {
      // Ignore clipboard failure in non-secure contexts
    }
  }

  const isLoading = config.isPending || credentials.isPending;
  const loadError = config.error ?? credentials.error;

  return (
    <>
      <PageHeading
        title={tr("S3 对象存储")}
        description={tr("开启 S3 兼容接口并管理访问密钥。")}
        action={
          <button type="button" className="btn primary" onClick={() => setCreating(true)}>
            <Plus size={16} />
            {tr("新建 S3 密钥")}
          </button>
        }
      />
      {isLoading ? (
        <Loading />
      ) : loadError ? (
        <QueryError
          error={loadError}
          retry={() => {
            void config.refetch();
            void credentials.refetch();
          }}
        />
      ) : (
        <div className="token-settings-grid">
          {config.data && (
            <S3ConfigPanel
              key={`${config.data.enabled}:${config.data.listenAddr}:${config.data.corsOrigins}`}
              config={config.data}
            />
          )}

          <section className="panel">
            <div className="panel-bar">
              <h2>
                <KeySquare size={19} />
                {tr("S3 访问密钥")}
              </h2>
            </div>
            {items.length === 0 ? (
              <div className="empty compact" role="status">
                <KeySquare size={28} />
                <h3>{tr("还没有 S3 密钥")}</h3>
                <p>{tr("创建 Access Key 和 Secret Key 后，即可在 S3 客户端中使用 AWS SigV4 认证访问 Fily 存储桶。")}</p>
                <button type="button" className="btn" onClick={() => setCreating(true)}>
                  <Plus size={15} />
                  {tr("新建 S3 密钥")}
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
                          <code className="token-prefix">{item.accessKeyId}</code>
                          <button
                            type="button"
                            className="btn"
                            onClick={() => void copyAccessKey(item)}
                            title={tr("复制 Access Key")}
                          >
                            {copiedId === item.id ? <Check size={14} /> : <Copy size={14} />}
                          </button>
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
                {tr("客户端配置参考")}
              </h2>
            </div>
            <div className="settings-body token-usage">
              <p>
                <ShieldCheck size={16} />
                {tr("S3 接口直接映射到 Fily 已有的存储桶，不支持通过 S3 创建或删除宿主机存储桶。")}
              </p>
              <div className="token-usage-list">
                <div>
                  <strong>Endpoint</strong>
                  <code>{guessEndpoint(listenAddr)}</code>
                </div>
                <div>
                  <strong>{tr("路径风格（Path-Style）")}</strong>
                  <code>{tr("请启用 Path-Style（forcePathStyle = true / url_style = path）")}</code>
                </div>
                <div>
                  <strong>Region</strong>
                  <code>{tr("服务端不限制 Region，填 auto 或 us-east-1 均可")}</code>
                </div>
              </div>
            </div>
          </section>
        </div>
      )}
      {creating && (
        <CreateS3CredentialDialog listenAddr={listenAddr} close={() => setCreating(false)} />
      )}
      {revoking && (
        <RevokeS3CredentialDialog credential={revoking} close={() => setRevoking(null)} />
      )}
    </>
  );
}
