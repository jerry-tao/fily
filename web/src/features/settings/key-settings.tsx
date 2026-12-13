"use client";

import { useTranslation } from "@/i18n/provider";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Copy, Download, FolderInput, KeyRound, Plus, Trash2 } from "lucide-react";
import Link from "next/link";
import { useRef, useState } from "react";
import { Dialog, Loading, PageHeading, QueryError } from "@/components/workspace";
import { downloadRecoveryKey, generateRecoveryKey, readRecoveryFile } from "@/features/backups/api";
import { fetchResponse } from "@/lib/api-client";
import { clearSyncKey, setSyncKey, syncKeyEndpoint, syncKeyQuery } from "./sync-key-api";

function InstallKeyDialog({
  candidate,
  close,
  blocked,
}: {
  candidate: string;
  close: () => void;
  blocked: boolean;
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const input = useRef<HTMLInputElement>(null);
  const [saving, setSaving] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");

  async function copy() {
    try {
      await navigator.clipboard.writeText(candidate);
      setNotice("已复制密钥。");
    } catch {
      input.current?.focus();
      input.current?.select();
      setNotice("密钥已选中，请使用系统复制命令。");
    }
  }

  async function save() {
    setError("");
    setSaving(true);
    try {
      await setSyncKey(candidate);
      await client.invalidateQueries({ queryKey: syncKeyQuery.queryKey });
      close();
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存失败");
      void client.invalidateQueries({ queryKey: syncKeyQuery.queryKey });
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog title={tr("启用全局密钥")} close={close} busy={saving}>
      <div className="form save-key">
        <p className="key-warning">
          {tr("请将这把密钥与备份盘分开保存。恢复已有备份时，需要使用创建该备份时的密钥。")}
        </p>
        <label>
          {tr("Base64 恢复密钥")}
          <input
            ref={input}
            value={candidate}
            readOnly
            spellCheck={false}
            onFocus={(e) => e.currentTarget.select()}
          />
        </label>
        <div className="inline-actions">
          <button className="btn" onClick={copy}>
            <Copy size={15} />
            {tr("复制密钥")}
          </button>
          <button className="btn" onClick={() => downloadRecoveryKey(candidate)}>
            <Download size={15} />
            {tr("下载密钥")}
          </button>
        </div>
        {blocked && (
          <p role="alert" className="error-text">
            {tr("当前无法启用密钥，请返回检查密钥状态。")}
          </p>
        )}
        {notice && <p role="status">{tr.message(notice)}</p>}
        {error && (
          <p role="alert" className="error-text">
            {tr.message(error)}
          </p>
        )}
      </div>
      <div className="actions">
        <button className="btn" disabled={saving} onClick={close}>
          {tr("取消")}
        </button>
        <button className="btn primary" disabled={saving || blocked} onClick={save}>
          {saving ? tr("正在保存…") : tr("已保存密钥，确认启用")}
        </button>
      </div>
    </Dialog>
  );
}

function ClearKeyDialog({
  fingerprint,
  close,
  blocked,
}: {
  fingerprint: string;
  close: () => void;
  blocked: boolean;
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const confirmText = tr("确认删除");
  const [confirmation, setConfirmation] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  async function clear() {
    if (blocked || saving || confirmation !== confirmText) return;
    setSaving(true);
    try {
      await clearSyncKey(fingerprint, confirmation);
      await client.invalidateQueries({ queryKey: syncKeyQuery.queryKey });
      close();
    } catch (err) {
      setError(err instanceof Error ? err.message : "清空密钥失败");
      void client.invalidateQueries({ queryKey: syncKeyQuery.queryKey });
    } finally {
      setSaving(false);
    }
  }
  return (
    <Dialog title={tr("清空当前密钥")} close={close} busy={saving}>
      <form
        className="form save-key"
        onSubmit={(event) => {
          event.preventDefault();
          void clear();
        }}
      >
        <p className="key-warning">
          {tr("将从服务器删除指纹为 ")}<code>{fingerprint.slice(0, 16)}</code>{tr(" 的密钥。 如果没有导出的副本，使用它加密的备份将永久无法恢复。清空后，加密备份将暂停。")}
        </p>
        <label>
          {tr("输入“{0}”以继续", confirmText)}
          <input
            value={confirmation}
            onChange={(e) => setConfirmation(e.target.value)}
            autoComplete="off"
            spellCheck={false}
            disabled={saving}
          />
        </label>
        {blocked && (
          <p className="error-text" role="alert">
            {tr("密钥状态已变更，请返回检查存储桶绑定和运行中的任务。")}
          </p>
        )}
        {error && (
          <p className="error-text" role="alert">
            {tr.message(error)}
          </p>
        )}
        <div className="actions">
          <button className="btn" type="button" onClick={close} disabled={saving}>
            {tr("取消")}
          </button>
          <button
            className="btn danger"
            disabled={blocked || saving || confirmation !== confirmText}
          >
            {saving ? tr("正在清空…") : tr("永久清空密钥")}
          </button>
        </div>
      </form>
    </Dialog>
  );
}

export function KeySettings() {
  const tr = useTranslation();
  const info = useQuery({ ...syncKeyQuery, refetchInterval: 5000 });
  const fileInput = useRef<HTMLInputElement>(null);
  const [candidate, setCandidate] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const [clearing, setClearing] = useState("");
  const hasKey = !!info.data?.fingerprint;
  const bound = info.data?.encryptedBuckets ?? [];
  const running = info.data?.activeBackups ?? 0;
  const canClear = hasKey && !info.isError && !bound.length && running === 0;

  async function importKey(file: File) {
    setBusy(true);
    setError("");
    try {
      setCandidate(await readRecoveryFile(file));
    } catch {
      setError("密钥无效，请选择 Base64 密钥文本文件或旧版恢复 JSON。");
    } finally {
      setBusy(false);
    }
  }

  async function exportKey() {
    setBusy(true);
    setError("");
    try {
      const response = await fetchResponse(syncKeyEndpoint + "/export");
      if (!response.headers.get("content-type")?.includes("text/plain"))
        throw new Error("导出密钥失败");
      downloadRecoveryKey(await response.text());
    } catch (err) {
      setError(err instanceof Error ? err.message : "导出密钥失败");
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeading
        title={tr("密钥管理")}
        description={tr("所有存储桶的手动备份和自动加密同步共用服务器上的 Sync.key。")}
      />
      {info.isPending ? (
        <Loading />
      ) : info.isError ? (
        <QueryError error={info.error} retry={info.refetch} />
      ) : (
        <section className="panel">
          <div className="panel-bar">
            <h2>
              <KeyRound size={19} />
              {tr("全局备份密钥")}
            </h2>
          </div>
          <div className="settings-body">
            <div aria-live="polite">
              {hasKey ? (
                <>
                  <strong>
                    {tr("当前密钥指纹　")}<code>{info.data.fingerprint.slice(0, 16)}</code>
                  </strong>
                  <p id="key-rule">{tr("系统只使用一把全局密钥。必须先清空当前密钥，才能新建或导入。")}</p>
                </>
              ) : (
                <>
                  <strong>{tr("尚未配置全局密钥")}</strong>
                  <p id="key-rule">{tr("首次使用可新建密钥。已有加密备份请选择导入原密钥。")}</p>
                </>
              )}
            </div>
            <fieldset className="inline-actions" disabled={busy} aria-describedby="key-rule">
              {hasKey && (
                <button className="btn primary" onClick={exportKey}>
                  <Download size={15} />
                  {tr("导出当前密钥")}
                </button>
              )}
              <button
                className="btn"
                disabled={hasKey}
                onClick={() => {
                  setError("");
                  setCandidate(generateRecoveryKey());
                }}
              >
                <Plus size={15} />
                {tr("新建密钥")}
              </button>
              <button className="btn" disabled={hasKey} onClick={() => fileInput.current?.click()}>
                <FolderInput size={15} />
                {tr("导入密钥文件")}
              </button>
              <input
                type="file"
                ref={fileInput}
                hidden
                disabled={hasKey}
                accept=".txt,text/plain,.json,application/json"
                aria-label={tr("选择密钥文件")}
                onChange={(e) => {
                  const file = e.currentTarget.files?.[0];
                  e.currentTarget.value = "";
                  if (file && !hasKey) void importKey(file);
                }}
              />
            </fieldset>
            {hasKey && (
              <section className="key-danger">
                <h3>{tr("危险操作")}</h3>
                <p>{tr("请先导出并单独保存当前密钥。清空后，已有备份只能用原密钥恢复。")}</p>
                {bound.length > 0 && (
                  <>
                    <strong>{tr("密钥正在使用中，必须先去以下存储桶解除加密绑定。")}</strong>
                    <ul>
                      {bound.map((bucket) => (
                        <li key={bucket.id}>
                          <Link href={`/buckets?encryption=${bucket.id}`}>
                            {bucket.name}{tr(" · 管理加密绑定")}
                          </Link>
                        </li>
                      ))}
                    </ul>
                  </>
                )}
                {running > 0 && (
                  <p role="status">{tr("有 {0} 个加密备份任务正在运行，请在结束后清空。", running)}</p>
                )}
                <div>
                  <button
                    className="btn danger"
                    disabled={!canClear || busy}
                    onClick={() => {
                      setError("");
                      setClearing(info.data.fingerprint);
                    }}
                  >
                    <Trash2 size={15} />
                    {tr("清空当前密钥")}
                  </button>
                </div>
              </section>
            )}
            {error && (
              <p className="error-text" role="alert">
                {tr.message(error)}
              </p>
            )}
          </div>
        </section>
      )}
      {candidate && (
        <InstallKeyDialog
          candidate={candidate}
          blocked={!info.isSuccess || hasKey}
          close={() => setCandidate(null)}
        />
      )}
      {clearing && (
        <ClearKeyDialog
          fingerprint={clearing}
          close={() => setClearing("")}
          blocked={!canClear || info.data?.fingerprint !== clearing}
        />
      )}
    </>
  );
}
