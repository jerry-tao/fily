"use client";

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
  return (
    <div className="loading" role="status">
      <LoaderCircle className="spin" size={20} />
      正在加载…
    </div>
  );
}

export function QueryError({ error, retry }: { error: Error; retry: () => void }) {
  return (
    <div role="alert" className="error-box">
      {error.message}
      <button type="button" className="btn" onClick={retry}>
        <RotateCw size={15} />
        重试
      </button>
    </div>
  );
}

export function EmptyBuckets() {
  return (
    <div className="empty">
      <StorageArt />
      <h3>还没有存储桶</h3>
      <p>先关联一个服务器目录，即可浏览文件和创建备份。</p>
      <Link className="btn" href="/buckets?create=1">
        新建存储桶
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
  return (
    <label className="bucket-picker">
      <Database size={16} />
      <select aria-label="选择存储桶" value={selected} onChange={(e) => change(Number(e.target.value))}>
        {buckets.map((b) => (
          <option value={b.id} key={b.id}>
            {b.name}
          </option>
        ))}
      </select>
    </label>
  );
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
  const ref = useRef<HTMLDialogElement>(null);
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
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) close();
      }}
    >
      <div className="dialog-heading">
        <h2 id={titleId}>{title}</h2>
        <button className="icon-btn" aria-label="关闭" disabled={busy} onClick={close}>
          <X size={18} />
        </button>
      </div>
      {children}
    </dialog>
  );
}
