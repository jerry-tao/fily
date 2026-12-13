"use client";

import { useTranslation } from "@/i18n/provider";
import { useQuery } from "@tanstack/react-query";
import {
  Archive,
  CheckCircle2,
  Download,
  FileKey2,
  FileUp,
  FolderOpen,
  FolderTree,
  KeyRound,
  LoaderCircle,
  LockKeyholeOpen,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { PageHeading, QueryError } from "@/components/workspace";
import { DirectoryPicker } from "@/features/buckets/directory-picker";
import { syncKeyQuery } from "@/features/settings/sync-key-api";
import { formatBytes } from "@/lib/format";
import {
  closeBackupIndex,
  decryptBackup,
  decryptEntry,
  decryptUpload,
  readBackupIndex,
  readRecoveryFile,
  type CatalogPage,
  type DecryptResult,
} from "./api";
import { BackupCatalog } from "./backup-catalog";
import "./decrypt.css";

function DownloadResult({ result }: { result: DecryptResult }) {
  const tr = useTranslation();
  const element = useRef<HTMLDivElement>(null);
  const [status, setStatus] = useState<"ready" | "started" | "expired">("ready");
  useEffect(() => {
    if (status !== "ready") return;
    element.current?.scrollIntoView({ block: "nearest" });
    const timer = setTimeout(() => setStatus("expired"), result.expiresIn * 1000);
    return () => clearTimeout(timer);
  }, [result.expiresIn, status]);

  return (
    <div className="backup-result" ref={element} role="status">
      <CheckCircle2 size={20} />
      <div>
        <strong>{result.name}</strong>
        <p>
          {tr("共 {0} 个文件 · {1}", result.files, formatBytes(result.size))}
        </p>
        {status === "ready" ? (
          <small>{tr("请在 {0} 分钟内下载，链接仅可使用一次。", result.expiresIn / 60)}</small>
        ) : (
          <small>
            {status === "started" ? tr("已发起下载") : tr("链接已过期")}{tr("，如需再次下载，请重新解密。")}
          </small>
        )}
      </div>
      {status === "ready" && (
        <a
          className="btn primary"
          href={`/api/system/decrypt?token=${encodeURIComponent(result.token)}`}
          download={result.name}
          onClick={() => setStatus("started")}
        >
          <Download size={16} />{tr(" 下载")}
        </a>
      )}
    </div>
  );
}

export function DecryptPage() {
  const tr = useTranslation();
  const info = useQuery(syncKeyQuery);
  const [upload, setUpload] = useState(false);
  const [file, setFile] = useState<File | null>(null);
  const [percent, setPercent] = useState(0);
  const [dragging, setDragging] = useState(false);
  const encryptedInput = useRef<HTMLInputElement>(null);
  const [catalog, setCatalog] = useState<CatalogPage | null>(null);
  const [source, setSource] = useState("");
  const [picker, setPicker] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const [key, setKey] = useState<string | null>(null);
  const [keyFile, setKeyFile] = useState("");
  const [busy, setBusy] = useState<"reading" | "index" | "decrypting" | null>(null);
  const [result, setResult] = useState<DecryptResult | null>(null);
  const [error, setError] = useState("");

  const fingerprint = info.data?.fingerprint;
  const useGlobal = key === null && !!fingerprint;
  const directory = !upload && !/\.bin$/i.test(source.trim());
  const ready = !busy && (upload ? file : source.trim()) && (useGlobal || key?.trim());

  useEffect(() => {
    if (!catalog) return;
    const timer = setTimeout(() => {
      setCatalog(null);
      setKey(null);
      setKeyFile("");
      setError("目录已过期，请重新读取目录。");
    }, catalog.expiresIn * 1000);
    return () => {
      clearTimeout(timer);
      // Catalogs also expire on the server if the browser disconnects.
      void closeBackupIndex(catalog.token).catch(() => {});
    };
  }, [catalog]);

  function selectFile(files: FileList | null) {
    if (!files?.length || busy) return;
    clearFeedback();
    setFile(files.length === 1 ? files[0] : null);
    if (files.length > 1) setError("请每次选择一个加密文件。");
  }

  function clearFeedback() {
    setResult(null);
    setError("");
  }

  function updateSource(value: string) {
    clearFeedback();
    setSource(value);
  }

  function changeKey(value: string | null) {
    clearFeedback();
    setKeyFile("");
    setKey(value);
  }

  async function loadKey(file: File) {
    changeKey("");
    setBusy("reading");
    try {
      setKey(await readRecoveryFile(file));
      setKeyFile(file.name);
    } catch {
      setError("无法读取密钥，请选择 Base64 密钥文本文件或含 encrypt.key 的 JSON 配置。");
    } finally {
      setBusy(null);
    }
  }

  async function readDirectory() {
    if (!ready) return;
    clearFeedback();
    setBusy("index");
    try {
      setCatalog(await readBackupIndex({ source: source.trim(), key: key?.trim() }));
    } catch (err) {
      setError(err instanceof Error ? err.message : "读取目录失败。");
    } finally {
      setBusy(null);
    }
  }

  async function decrypt(path?: string) {
    if (busy) return;
    clearFeedback();
    setBusy("decrypting");
    setPercent(0);
    try {
      const secret = key?.trim();
      if (catalog && path) {
        setResult(await decryptEntry(catalog.token, path, secret));
        return;
      }
      if (upload && file) {
        setResult(await decryptUpload(file, secret, setPercent));
      } else {
        setResult(await decryptBackup(source.trim(), secret));
      }
      setKey(null);
      setKeyFile("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "解密失败，请重试。");
    } finally {
      setBusy(null);
    }
  }

  const feedback = (
    <>
      {error && (
        <p className="error-text" role="alert">
          {tr.message(error)}
        </p>
      )}
      {result && <DownloadResult key={result.token} result={result} />}
    </>
  );

  if (catalog) {
    return (
      <>
        <PageHeading title={tr("解密备份")} description={source} />
        <BackupCatalog
          firstPage={catalog}
          busy={!!busy}
          close={() => {
            setCatalog(null);
            changeKey(null);
          }}
          decrypt={decrypt}
        >
          {busy && (
            <p role="status">
              <LoaderCircle className="spin" size={16} />{tr(" 正在解密并校验…")}
            </p>
          )}
          {feedback}
        </BackupCatalog>
      </>
    );
  }

  return (
    <>
      <PageHeading
        title={tr("解密备份")}
        description={tr("从 Fily v2 备份中查找原文件，或上传单个加密文件解密下载。")}
      />
      <form
        className="panel form backup-form decrypt-form"
        onSubmit={(event) => {
          event.preventDefault();
          if (ready) void (directory ? readDirectory() : decrypt());
        }}
      >
        <fieldset disabled={!!busy}>
          <div className="decrypt-modes" role="group" aria-label={tr("解密方式")}>
            {[false, true].map((local) => (
              <button
                type="button"
                key={String(local)}
                aria-pressed={local === upload}
                onClick={() => {
                  if (local === upload) return;
                  clearFeedback();
                  setUpload(local);
                  setFile(null);
                }}
              >
                {local ? <FileUp size={17} /> : <FolderTree size={17} />}
                {local ? tr("上传文件解密") : tr("服务器备份")}
              </button>
            ))}
          </div>
          {upload ? (
            <div
              className={dragging ? "dropzone dragging" : "dropzone"}
              onDragOver={(event) => {
                event.preventDefault();
                if (!busy) setDragging(true);
              }}
              onDragLeave={() => setDragging(false)}
              onDrop={(event) => {
                event.preventDefault();
                setDragging(false);
                selectFile(event.dataTransfer.files);
              }}
            >
              <span className="upload-icon">
                <FileUp size={18} />
              </span>
              <div>
                <strong>{file?.name || tr("拖入一个 .bin 文件")}</strong>
                <p>{file ? formatBytes(file.size) : tr("上传至 Fily 服务器，按原文件名下载。")}</p>
              </div>
              <input
                type="file"
                accept=".bin,application/octet-stream"
                hidden
                ref={encryptedInput}
                aria-label={tr("选择本机加密文件")}
                onChange={(event) => {
                  selectFile(event.currentTarget.files);
                  event.currentTarget.value = "";
                }}
              />
              <button className="btn" type="button" onClick={() => encryptedInput.current?.click()}>
                {file ? tr("更换文件") : tr("选择文件")}
              </button>
            </div>
          ) : (
            <div>
              <label htmlFor="source">{tr("备份目录或加密文件")}</label>
              <div className="decrypt-input">
                <input
                  id="source"
                  required
                  spellCheck={false}
                  value={source}
                  title={source || undefined}
                  placeholder={tr("服务器绝对路径")}
                  onChange={(event) => updateSource(event.target.value)}
                />
                <button
                  type="button"
                  className="btn"
                  aria-label={tr("浏览备份目录或加密文件")}
                  aria-haspopup="dialog"
                  onClick={() => setPicker(true)}
                >
                  <FolderOpen size={16} />{tr(" 浏览")}
                </button>
              </div>
              <small>{tr("选择包含 .sync 的备份根目录，或直接选择服务器上的 .bin 文件。")}</small>
            </div>
          )}
          <section className="key-section">
            <div className="decrypt-key-heading">
              <h3>
                <KeyRound size={16} />{tr(" 解密密钥")}
              </h3>
              {fingerprint && (
                <button
                  className="btn"
                  type="button"
                  onClick={() => changeKey(useGlobal ? "" : null)}
                >
                  {useGlobal ? tr("使用其他密钥") : tr("使用全局密钥")}
                </button>
              )}
            </div>
            {info.isPending ? (
              <p>{tr("正在检查全局密钥…")}</p>
            ) : useGlobal ? (
              <p className="key-status">
                {tr("使用全局密钥，指纹 ")}<code>{fingerprint.slice(0, 16)}</code>
              </p>
            ) : (
              <>
                {info.isError && <QueryError error={info.error} retry={info.refetch} />}
                <p>
                  {!fingerprint && !info.isError && tr("尚未配置全局密钥。") + " "}
                  {tr("请提供备份时的密钥，不会更改全局密钥。")}
                </p>
                <div className="decrypt-input">
                  <input
                    aria-label={tr("Base64 恢复密钥")}
                    type="password"
                    autoComplete="off"
                    placeholder={tr("粘贴 Base64 密钥")}
                    value={key ?? ""}
                    onChange={(event) => changeKey(event.target.value)}
                  />
                  <button type="button" className="btn" onClick={() => fileInput.current?.click()}>
                    <FileKey2 size={16} />{tr(" 选择密钥文件")}
                  </button>
                  <input
                    type="file"
                    ref={fileInput}
                    hidden
                    aria-label={tr("读取恢复密钥")}
                    accept=".txt,text/plain,.json,application/json"
                    onChange={(event) => {
                      const file = event.currentTarget.files?.[0];
                      event.currentTarget.value = "";
                      if (file) void loadKey(file);
                    }}
                  />
                </div>
                <small role="status">
                  {busy === "reading" ? tr("读取中…") : keyFile || tr("支持密钥文本文件和 JSON 配置。")}
                </small>
              </>
            )}
          </section>
          <div className="inline-actions">
            {directory ? (
              <>
                <button className="btn primary" disabled={!ready}>
                  {busy === "index" ? (
                    <LoaderCircle className="spin" size={16} />
                  ) : (
                    <FolderTree size={16} />
                  )}
                  {busy === "index" ? tr("正在读取…") : tr("读取目录")}
                </button>
                <button
                  type="button"
                  className="btn"
                  disabled={!ready}
                  onClick={() => void decrypt()}
                >
                  {busy === "decrypting" ? (
                    <LoaderCircle className="spin" size={16} />
                  ) : (
                    <Archive size={16} />
                  )}
                  {busy === "decrypting" ? tr("正在解密并打包…") : tr("整份解密为 ZIP")}
                </button>
              </>
            ) : (
              <button className="btn primary" disabled={!ready}>
                {busy === "decrypting" ? (
                  <LoaderCircle className="spin" size={16} />
                ) : (
                  <LockKeyholeOpen size={16} />
                )}
                {busy === "decrypting"
                  ? upload && percent < 100
                    ? tr("正在上传…")
                    : tr("正在解密并校验…")
                  : tr("开始解密")}
              </button>
            )}
          </div>
          {upload && busy === "decrypting" && (
            <div className="upload-progress" role="status">
              <span>{file?.name}</span>
              <strong>{percent}%</strong>
              <progress max="100" value={percent} aria-label={tr("上传进度")} />
            </div>
          )}
        </fieldset>
        {feedback}
        <small>{tr("解密结果暂存于服务器，传输结束或链接过期后自动清理。")}</small>
      </form>
      {picker && (
        <DirectoryPicker
          label={tr("备份目录或加密文件")}
          initialPath={source.trim()}
          allowNewPath={false}
          includeEncryptedFiles
          select={(value) => {
            updateSource(value);
            setPicker(false);
          }}
          close={() => setPicker(false)}
        />
      )}
    </>
  );
}
