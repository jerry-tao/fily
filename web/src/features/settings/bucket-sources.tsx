"use client";

import { useTranslation } from "@/i18n/provider";
import { useState, type ReactNode } from "react";
import { useQuery, type UseMutationResult, type UseQueryResult } from "@tanstack/react-query";
import { Database, Plus } from "lucide-react";
import Link from "next/link";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { bucketsQuery, type Bucket } from "@/features/buckets/api";

type Toggle = { id: number; enabled: boolean };

const libraries = {
  照片: {
    href: "/photos",
    description: "勾选要收录的存储桶。取消勾选会隐藏桶内照片，磁盘原件会保留。",
  },
  音乐: {
    href: "/music",
    description: "勾选存储桶后，Fily 会在后台扫描音乐。取消勾选会隐藏桶内音乐，磁盘原件会保留。",
  },
  媒体: {
    href: "/media",
    description: "选择电影或剧集，再勾选存储桶。Fily 会在后台扫描，取消勾选会移除媒体索引，保留原文件。",
  },
} as const;

type Props<T, Result> = {
  kind: keyof typeof libraries;
  sources: UseQueryResult<T[]>;
  save: UseMutationResult<Result, Error, Toggle>;
  selected: (id: number) => boolean;
  scope?: (id: number) => string | undefined;
  row?: (bucket: Bucket) => { option?: ReactNode; details?: ReactNode; disabled?: boolean };
  children?: ReactNode;
};

export function BucketSources<T, Result>({
  kind, sources, save, selected, scope, row, children,
}: Props<T, Result>) {
  const tr = useTranslation();
  const buckets = useQuery(bucketsQuery);
  const [toggle, setToggle] = useState<Toggle | null>(null);
  const library = libraries[kind];
  // Read both query states on the first render so either completion triggers an update.
  const { isPending: loadingSources } = sources;
  const { isPending: loadingBuckets } = buckets;
  return (
    <>
      <PageHeading
        title={kind === "媒体" ? tr("媒体库来源") : kind === "音乐" ? tr("音乐来源") : tr("照片来源")}
        description={tr(library.description)}
      />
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
            disabled={!!toggle}
          >
            {buckets.data.length === 0 && (
              <p>{tr("还没有存储桶。先关联一个服务器目录，即可添加来源。")}</p>
            )}
            {buckets.data.map((bucket) => {
              const extra = row?.(bucket);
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
                        <strong>{bucket.name}</strong>
                        <small>{bucket.location}</small>
                        {path && <small>{tr("仅收录 ")}{path}</small>}
                      </span>
                    </label>
                    {extra?.option}
                    <input
                      id={inputId}
                      type="checkbox"
                      aria-label={bucket.name}
                      disabled={extra?.disabled}
                      checked={toggle?.id === bucket.id ? toggle.enabled : selected(bucket.id)}
                      onChange={(e) => {
                        const change = { id: bucket.id, enabled: e.target.checked };
                        setToggle(change);
                        save.mutate(change, { onSettled: () => setToggle(null) });
                      }}
                    />
                  </div>
                  {extra?.details}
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
        <div className="actions bucket-source-actions">
          <Link className="btn" href="/buckets?create=1">
            <Plus size={15} />
            {tr("新建存储桶")}
          </Link>
          {children}
          <Link className="btn primary" href={library.href}>
            {kind === "照片" ? tr("浏览照片") : kind === "音乐" ? tr("浏览音乐") : tr("浏览媒体")}
          </Link>
        </div>
      </section>
    </>
  );
}
