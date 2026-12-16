"use client";

import { useTranslation } from "@/i18n/provider";
import { Database, LoaderCircle, RotateCw, X } from "lucide-react";
import { useId, useLayoutEffect, useRef, type ReactNode } from "react";
import Link from "next/link";
import type { Bucket } from "@/features/buckets/api";

export function PageHeading({
  title,
  description,
  action,
}: {
  title: string;
  description: string;
  action?: ReactNode;
}) {
  return (
    <div className="page-heading">
      <div>
        <h1>{title}</h1>
        <p>{description}</p>
      </div>
      {action}
    </div>
  );
}

export function Loading() {
  const tr = useTranslation();
  return (
    <div className="loading" role="status">
      <LoaderCircle className="spin" size={20} />
      {tr("正在加载…")}
    </div>
  );
}

export function QueryError({ error, retry }: { error: Error; retry: () => void }) {
  const tr = useTranslation();
  return (
    <div role="alert" className="error-box">
      {tr.message(error.message)}
      <button type="button" className="btn" onClick={retry}>
        <RotateCw size={15} />
        {tr("重试")}
      </button>
    </div>
  );
}

export function EmptyBuckets() {
  const tr = useTranslation();
  return (
    <div className="empty">
      <StorageArt />
      <h3>{tr("还没有存储桶")}</h3>
      <p>{tr("先关联一个服务器目录，即可浏览文件和创建备份。")}</p>
      <Link className="btn" href="/buckets?create=1">
        {tr("新建存储桶")}
      </Link>
    </div>
  );
}

export function StorageArt() {
  return (
    <div className="storage-art" aria-hidden="true">
      <div className="art-grid" />
      <div className="drawer drawer-top">
        <i />
        <b />
      </div>
      <div className="drawer drawer-bottom">
        <i />
        <b />
      </div>
    </div>
  );
}

export function BucketPicker({
  buckets,
  selected,
  change,
}: {
  buckets: Bucket[];
  selected: number;
  change: (id: number) => void;
}) {
  const tr = useTranslation();
  return (
    <label className="bucket-picker">
      <Database size={16} />
      <select aria-label={tr("选择存储桶")} value={selected} onChange={(e) => change(Number(e.target.value))}>
        {buckets.map((b) => (
          <option value={b.id} key={b.id}>
            {b.name}
          </option>
        ))}
      </select>
    </label>
  );
}

function isOutsideDialog(dialog: HTMLDialogElement, clientX: number, clientY: number) {
  const rect = dialog.getBoundingClientRect();
  return clientX < rect.left || clientX > rect.right || clientY < rect.top || clientY > rect.bottom;
}

export function Dialog({
  title,
  close,
  busy,
  className,
  children,
}: {
  title: string;
  close: () => void;
  busy: boolean;
  className?: string;
  children: ReactNode;
}) {
  const tr = useTranslation();
  const ref = useRef<HTMLDialogElement>(null);
  const backdropPointerDown = useRef(false);
  const titleId = useId();
  useLayoutEffect(() => {
    const dialog = ref.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);
  return (
    <dialog
      ref={ref}
      className={className}
      aria-labelledby={titleId}
      onPointerDown={(e) => {
        backdropPointerDown.current =
          e.button === 0 &&
          e.isPrimary &&
          e.target === e.currentTarget &&
          isOutsideDialog(e.currentTarget, e.clientX, e.clientY);
      }}
      onPointerCancel={() => {
        backdropPointerDown.current = false;
      }}
      onClick={(e) => {
        const startedOnBackdrop = backdropPointerDown.current;
        backdropPointerDown.current = false;
        if (
          startedOnBackdrop &&
          !busy &&
          e.target === e.currentTarget &&
          isOutsideDialog(e.currentTarget, e.clientX, e.clientY)
        ) {
          e.stopPropagation();
          close();
        }
      }}
      onCancel={(e) => {
        // Escape should dismiss only the innermost dialog.
        e.stopPropagation();
        e.preventDefault();
        if (!busy) close();
      }}
    >
      <div className="dialog-heading">
        <h2 id={titleId}>{title}</h2>
        <button className="icon-btn" aria-label={tr("关闭")} disabled={busy} onClick={close}>
          <X size={18} />
        </button>
      </div>
      {children}
    </dialog>
  );
}
