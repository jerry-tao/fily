"use client";

import { useTranslation } from "@/i18n/provider";
import {
  ArrowLeft,
  ChevronRight,
  File,
  Folder,
  LoaderCircle,
  LockKeyholeOpen,
  Search,
} from "lucide-react";
import { useState, type ReactNode } from "react";
import { formatBytes, formatTime } from "@/lib/format";
import { readBackupIndex, type CatalogPage } from "./api";

export function BackupCatalog({
  firstPage,
  close,
  decrypt,
  busy,
  children,
}: {
  firstPage: CatalogPage;
  close: () => void;
  decrypt: (path: string) => void;
  busy: boolean;
  children: ReactNode;
}) {
  const tr = useTranslation();
  const [view, setView] = useState({ page: firstPage, folder: "", query: "", offset: 0 });
  const { page, folder, query, offset } = view;
  const [draft, setDraft] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const parts = folder ? folder.split("/") : [];

  async function browse(folder: string, query = "", offset = 0) {
    setLoading(true);
    setError("");
    try {
      const page = await readBackupIndex({ token: firstPage.token, folder, query, offset });
      setView({ page, folder, query, offset });
      setDraft(query);
    } catch (err) {
      setError(err instanceof Error ? err.message : "读取目录失败");
    } finally {
      setLoading(false);
    }
  }

  return (
    <section className="panel backup-catalog" aria-label={tr("备份内容")}>
      <div className="panel-bar">
        <button type="button" className="btn" onClick={close} disabled={busy || loading}>
          <ArrowLeft size={16} />{tr(" 返回选择")}
        </button>
        <span>{tr("备份时间　")}{formatTime(firstPage.time, tr.locale)}</span>
      </div>
      <fieldset disabled={loading || busy}>
        <form
          className="catalog-search"
          onSubmit={(event) => {
            event.preventDefault();
            void browse("", draft.trim());
          }}
        >
          <label className="search">
            <Search size={16} />
            <input
              type="search"
              placeholder={tr("搜索整个备份中的原文件名或路径")}
              aria-label={tr("搜索原文件名或路径")}
              value={draft}
              onChange={(event) => setDraft(event.target.value)}
            />
          </label>
          <button className="btn primary">
            {loading && <LoaderCircle size={16} className="spin" />}{tr(" 搜索")}
          </button>
        </form>
        <nav className="crumbs" aria-label={tr("备份目录")}>
          <button type="button" onClick={() => void browse("")}>
            {tr("根目录")}
          </button>
          {parts.map((part, index) => (
            <span key={index}>
              <ChevronRight size={14} />
              <button
                type="button"
                onClick={() => void browse(parts.slice(0, index + 1).join("/"))}
              >
                {part}
              </button>
            </span>
          ))}
          {query && (
            <span>
              <ChevronRight size={14} /> {tr("“{0}” 的搜索结果", query)}
            </span>
          )}
          <small>{tr("{0} 项", page.total)}</small>
        </nav>
        {error && (
          <p role="alert" className="error-text">
            {tr.message(error)}
          </p>
        )}
        {children}
        <ul className="catalog-items" key={JSON.stringify([folder, query, offset])}>
          {page.entries.map((entry) => {
            const name = query ? entry.path : entry.path.split("/").at(-1);
            return (
              <li key={entry.path}>
                {entry.isDir ? (
                  <button className="catalog-folder" onClick={() => void browse(entry.path)}>
                    <Folder size={18} /> {name} <ChevronRight size={15} />
                  </button>
                ) : (
                  <>
                    <File size={18} />
                    <div>
                      <strong>{name}</strong>
                      <small>
                        {formatBytes(entry.size)} · {formatTime(entry.modTime, tr.locale)}
                      </small>
                    </div>
                    <button
                      className="btn"
                      onClick={() => decrypt(entry.path)}
                      aria-label={tr("解密 {0}", entry.path)}
                    >
                      <LockKeyholeOpen size={15} />{tr(" 解密")}
                    </button>
                  </>
                )}
              </li>
            );
          })}
        </ul>
        {!page.entries.length && (
          <p className="catalog-empty">{query ? tr("未找到匹配的文件或文件夹。") : tr("此目录为空。")}</p>
        )}
        {page.total > page.pageSize && (
          <div className="catalog-pages">
            <button
              className="btn"
              disabled={offset === 0}
              onClick={() => void browse(folder, query, offset - page.pageSize)}
            >
              {tr("上一页")}
            </button>
            <span>
              {offset + 1}–{offset + page.entries.length} / {page.total}
            </span>
            <button
              className="btn"
              disabled={offset + page.pageSize >= page.total}
              onClick={() => void browse(folder, query, offset + page.pageSize)}
            >
              {tr("下一页")}
            </button>
          </div>
        )}
      </fieldset>
    </section>
  );
}
