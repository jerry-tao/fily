"use client";

import { useTranslation } from "@/i18n/provider";
import { useState, type ReactNode } from "react";
import { useMutation, useQuery, type UseQueryResult } from "@tanstack/react-query";
import { Database, Plus } from "lucide-react";
import Link from "next/link";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { bucketsQuery, type Bucket } from "@/features/buckets/api";
import { pendingSourceChanges, saveSourceChanges, type SetSource, type SourceChanges } from "./source-changes";

const libraries = {
  照片: {
    title: "照片来源",
    href: "/photos",
    browse: "浏览照片",
    description: "勾选存储桶，确认后在后台扫描照片和视频。移除来源会隐藏其中的照片和视频，保留原文件。",
  },
  音乐: {
    title: "音乐来源",
    href: "/music",
    browse: "浏览音乐",
    description: "勾选存储桶，确认后在后台扫描音乐。移除来源会隐藏其中的音乐，保留原文件。",
  },
  媒体: {
    title: "媒体来源",
    href: "/media",
    browse: "浏览媒体",
    description: "勾选存储桶并选择电影或剧集，确认后在后台扫描。移除来源会清除媒体索引，保留原文件。",
  },
} as const;

type Props<T> = {
  kind: keyof typeof libraries;
  sources: UseQueryResult<T[]>;
  setSource: SetSource;
  refresh: () => Promise<unknown>;
  onCancel?: () => void;
  selected: (id: number) => boolean;
  scope?: (id: number) => string | undefined;
  row?: (bucket: Bucket) => { option?: ReactNode; details?: ReactNode; disabled?: boolean };
  children?: ReactNode;
};

export function BucketSources<T>({
  kind, sources, setSource, refresh, onCancel, selected, scope, row, children,
}: Props<T>) {
  const tr = useTranslation();
  const buckets = useQuery(bucketsQuery);
  const [draft, setDraft] = useState<SourceChanges>(() => new Map());
  const library = libraries[kind];
  const { isPending: loadingSources } = sources;
  const { isPending: loadingBuckets } = buckets;
  const rows = (buckets.data ?? []).map((bucket) => ({
    ...bucket, current: selected(bucket.id), ...row?.(bucket),
  }));
  const save = useMutation({
    mutationFn: (changes: SourceChanges) => saveSourceChanges(changes, setSource),
    onSuccess: async (failed) => {
      await refresh();
      setDraft(failed);
    },
  });
  const changes = save.isPending ? save.variables : pendingSourceChanges(rows, draft);
  const additions = [...changes.values()].filter((change) => change.enabled).length;
  const removals = changes.size - additions;
  const ready = buckets.isSuccess && sources.isSuccess;
  return (
    <>
      <PageHeading title={tr(library.title)} description={tr(library.description)} />
      <section className="panel source-settings">
        {buckets.isError ? (
          <QueryError error={buckets.error} retry={buckets.refetch} />
        ) : sources.isError ? (
          <QueryError error={sources.error} retry={sources.refetch} />
        ) : loadingBuckets || loadingSources ? (
          <Loading />
        ) : (
          <fieldset
            className="bucket-source-list"
            aria-label={tr("来源存储桶")}
            disabled={save.isPending}
          >
            {buckets.data.length === 0 && (
              <p>{tr("还没有存储桶。先关联一个服务器目录，即可添加来源。")}</p>
            )}
            {rows.map((bucket) => {
              const change = changes.get(bucket.id);
              const inputId = "source-" + bucket.id;
              const path = scope?.(bucket.id);
              return (
                <div className="bucket-source-item" key={bucket.id}>
                  <div className="bucket-source">
                    <label htmlFor={inputId}>
                      <span className="file-icon">
                        <Database size={17} />
                      </span>
                      <span>
                        <strong>
                          {bucket.name}
                          {change && (
                            <span className={change.enabled ? "source-add" : "source-remove"}>
                              {change.enabled ? tr("待添加") : tr("待移除")}
                            </span>
                          )}
                        </strong>
                        <small>{bucket.location}</small>
                        {path && <small>{tr("仅收录 ")}{path}</small>}
                      </span>
                    </label>
                    {bucket.option}
                    <input
                      id={inputId}
                      type="checkbox"
                      aria-label={bucket.name}
                      disabled={bucket.disabled}
                      checked={change?.enabled ?? bucket.current}
                      onChange={(e) => {
                        const next = new Map(changes);
                        if (change) next.delete(bucket.id);
                        else next.set(bucket.id, { enabled: e.target.checked });
                        save.reset();
                        setDraft(next);
                      }}
                    />
                  </div>
                  {!save.isPending && change?.error && (
                    <p role="alert" className="error-text">{tr.message(change.error)}</p>
                  )}
                  {!change && bucket.details}
                </div>
              );
            })}
          </fieldset>
        )}
        {save.error && (
          <p role="alert" className="error-text">
            {tr.message(save.error.message)}
          </p>
        )}
        {changes.size > 0 ? (
          <div className="actions bucket-source-confirm">
            <span role="status">
              {save.isPending ? tr("正在保存…") : [
                additions > 0 && tr("添加 {0} 个来源", additions),
                removals > 0 && tr("移除 {0} 个来源", removals),
              ].filter(Boolean).join(" · ")}
            </span>
            <button
              className="btn"
              disabled={save.isPending}
              onClick={() => {
                setDraft(new Map());
                save.reset();
                onCancel?.();
              }}
            >
              {tr("取消")}
            </button>
            <button
              className="btn primary"
              disabled={!ready || save.isPending}
              onClick={() => save.mutate(changes)}
            >
              {additions ? tr("确认并扫描") : tr("确认移除")}
            </button>
          </div>
        ) : (
          <div className="actions bucket-source-actions">
            <Link className="btn" href="/buckets?create=1">
              <Plus size={15} />
              {tr("新建存储桶")}
            </Link>
            {ready && save.isSuccess && <span role="status">{tr("已保存")}</span>}
            {children}
            <Link className="btn primary" href={library.href}>
              {tr(library.browse)}
            </Link>
          </div>
        )}
      </section>
    </>
  );
}
