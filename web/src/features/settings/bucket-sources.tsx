"use client";

import { useState, type ReactNode } from "react";
import { useQuery, type UseMutationResult, type UseQueryResult } from "@tanstack/react-query";
import { Database, Plus } from "lucide-react";
import Link from "next/link";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { bucketsQuery } from "@/features/buckets/api";

type Toggle = { id: number; enabled: boolean };

type Props<T> = {
  kind: "照片" | "音乐";
  sources: UseQueryResult<T[]>;
  save: UseMutationResult<T[], Error, Toggle>;
  selected: (id: number) => boolean;
  scope?: (id: number) => string | undefined;
  children?: ReactNode;
};

export function BucketSources<T>({ kind, sources, save, selected, scope, children }: Props<T>) {
  const buckets = useQuery(bucketsQuery);
  const [toggle, setToggle] = useState<Toggle | null>(null);
  const music = kind === "音乐";
  return (
    <>
      <PageHeading
        title={kind + "来源"}
        description={music
          ? "勾选存储桶后，Fily 会在后台扫描音乐。取消勾选会隐藏桶内音乐，磁盘原件会保留。"
          : "勾选要收录的存储桶。取消勾选会隐藏桶内照片，磁盘原件会保留。"
        }
      />
      <section className="panel source-settings">
        {buckets.isError ? (
          <QueryError error={buckets.error} retry={buckets.refetch} />
        ) : sources.isError ? (
          <QueryError error={sources.error} retry={sources.refetch} />
        ) : buckets.isPending || sources.isPending ? (
          <Loading />
        ) : (
          <fieldset
            className="bucket-source-list"
            aria-label={kind + "来源存储桶"}
            disabled={!!toggle}
          >
            {buckets.data.length === 0 && (
              <p>还没有存储桶。先关联一个服务器目录，即可添加{kind}来源。</p>
            )}
            {buckets.data.map((bucket) => (
              <label className="bucket-source" key={bucket.id}>
                <span className="file-icon">
                  <Database size={17} />
                </span>
                <span>
                  <strong>{bucket.name}</strong>
                  <small>{bucket.location}</small>
                  {scope?.(bucket.id) && <small>仅收录 {scope(bucket.id)}</small>}
                </span>
                <input
                  type="checkbox"
                  aria-label={bucket.name}
                  checked={toggle?.id === bucket.id ? toggle.enabled : selected(bucket.id)}
                  onChange={(e) => {
                    const change = { id: bucket.id, enabled: e.target.checked };
                    setToggle(change);
                    save.mutate(change, { onSettled: () => setToggle(null) });
                  }}
                />
              </label>
            ))}
          </fieldset>
        )}
        {save.error && (
          <p role="alert" className="error-text">
            {save.error.message}
          </p>
        )}
        <div className="actions bucket-source-actions">
          <Link className="btn" href="/buckets?create=1">
            <Plus size={15} />
            新建存储桶
          </Link>
          {children}
          <Link className="btn primary" href={music ? "/music" : "/photos"}>
            浏览{kind}
          </Link>
        </div>
      </section>
    </>
  );
}
