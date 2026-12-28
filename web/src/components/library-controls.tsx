import { ChevronDown, FolderCog, ListOrdered, RotateCw, Search, Sparkles, X } from "lucide-react";
import Link from "next/link";
import { useId, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "@/i18n/provider";
import styles from "./library-controls.module.css";

export function LibraryHeading({
  title,
  description,
  sourcesHref,
  reviewCount,
  reviewing,
  onReview,
  onRefresh,
}: {
  title: string;
  description: ReactNode;
  sourcesHref: string;
  reviewCount: number;
  reviewing?: boolean;
  onReview: () => void;
  onRefresh: () => Promise<unknown>;
}) {
  const tr = useTranslation();
  const [refreshing, setRefreshing] = useState(false);

  return (
    <header className={styles.heading}>
      <div>
        <h1>{title}</h1>
        <p>{description}</p>
      </div>
      <div className={styles.actions}>
        <button
          type="button"
          className={`btn ${styles.review}`}
          data-pending={reviewCount > 0}
          onClick={onReview}
        >
          <Sparkles size={16} aria-hidden="true" />
          {reviewing
            ? tr("自动刮削中…")
            : reviewCount > 0
              ? tr("待确认 ({0})", reviewCount)
              : tr("自动刮削")}
        </button>
        <button
          type="button"
          className="btn"
          disabled={refreshing}
          aria-busy={refreshing}
          onClick={async () => {
            setRefreshing(true);
            try {
              await onRefresh();
            } finally {
              setRefreshing(false);
            }
          }}
        >
          <RotateCw size={16} className={refreshing ? styles.spinning : undefined} aria-hidden="true" />
          {tr("刷新")}
        </button>
        <Link className="btn" href={sourcesHref}>
          <FolderCog size={16} aria-hidden="true" />
          {tr("管理来源")}
        </Link>
      </div>
    </header>
  );
}

export function LibraryToolbar<View extends string>({
  label,
  views,
  currentView,
  onViewChange,
  search,
  children,
}: {
  label: string;
  views: readonly (readonly [View, string])[];
  currentView: View;
  onViewChange: (view: View) => void;
  search?: { label: string; placeholder: string; value: string; onChange: (value: string) => void };
  children?: ReactNode;
}) {
  const tr = useTranslation();
  const input = useRef<HTMLInputElement>(null);

  return (
    <div className={styles.toolbar}>
      <div className={styles.browse}>
        <nav className={styles.views} aria-label={label}>
          {views.map(([view, name]) => (
            <button
              key={view}
              type="button"
              aria-pressed={currentView === view}
              onClick={() => onViewChange(view)}
            >
              {name}
            </button>
          ))}
        </nav>
        {search && (
          <div className={styles.search} role="search" aria-label={search.label}>
            <Search size={17} aria-hidden="true" />
            <input
              ref={input}
              type="search"
              aria-label={search.label}
              placeholder={search.placeholder}
              value={search.value}
              onChange={(event) => search.onChange(event.target.value)}
            />
            {search.value && (
              <button
                type="button"
                className="icon-btn"
                aria-label={tr("清除搜索")}
                onClick={() => {
                  search.onChange("");
                  input.current?.focus();
                }}
              >
                <X size={16} aria-hidden="true" />
              </button>
            )}
          </div>
        )}
      </div>
      {children && <div className={styles.filters}>{children}</div>}
    </div>
  );
}

export function LibrarySelect<Value extends string>({
  label,
  value,
  onChange,
  children,
  sort = false,
}: {
  label: string;
  value: Value;
  onChange: (value: Value) => void;
  children: ReactNode;
  sort?: boolean;
}) {
  const labelId = useId();
  return (
    <label className={styles.select} data-sort={sort} data-active={!sort && !!value}>
      {sort && <ListOrdered size={16} aria-hidden="true" />}
      <span id={labelId}>{label}</span>
      <select
        aria-labelledby={labelId}
        value={value}
        onChange={(event) => onChange(event.target.value as Value)}
      >
        {children}
      </select>
      <ChevronDown size={14} aria-hidden="true" />
    </label>
  );
}

export function ResetLibraryFilters({ onClick }: { onClick: () => void }) {
  const tr = useTranslation();
  return (
    <button type="button" className={`btn ${styles.reset}`} onClick={onClick}>
      <X size={15} aria-hidden="true" />
      {tr("重置筛选")}
    </button>
  );
}
