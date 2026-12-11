"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Database, Plus } from "lucide-react";
import Link from "next/link";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { bucketsQuery } from "@/features/buckets/api";
import { setSource, sourcesQuery } from "./api";

export function PhotoSources() {
  const client = useQueryClient();
  const buckets = useQuery(bucketsQuery);
  const sources = useQuery(sourcesQuery);
  const save = useMutation({
    mutationFn: ({ id, enabled }: { id: number; enabled: boolean }) => setSource(id, enabled),
    onSuccess: async (ids) => {
      await client.cancelQueries({ queryKey: sourcesQuery.queryKey });
      client.setQueryData(sourcesQuery.queryKey, ids);
      await Promise.all([
        client.invalidateQueries({ queryKey: ["photo-library"] }),
        client.invalidateQueries({ queryKey: ["people"] }),
      ]);
    },
  });

  return (
    <>
      <PageHeading
        title="照片来源"
        description="勾选要收录的存储桶。取消勾选会隐藏桶内照片，磁盘原件会保留。"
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
            className="photo-source-list"
            aria-label="照片来源存储桶"
            disabled={save.isPending}
          >
            {buckets.data.length === 0 && (
              <p>还没有存储桶。先关联一个服务器目录，即可添加照片来源。</p>
            )}
            {buckets.data.map((bucket) => (
              <label className="photo-source" key={bucket.id}>
                <span className="file-icon">
                  <Database size={17} />
                </span>
                <span>
                  <strong>{bucket.name}</strong>
                  <small>{bucket.location}</small>
                </span>
                <input
                  type="checkbox"
                  aria-label={bucket.name}
                  checked={
                    save.isPending && save.variables.id === bucket.id
                      ? save.variables.enabled
                      : sources.data.includes(bucket.id)
                  }
                  onChange={(e) => save.mutate({ id: bucket.id, enabled: e.target.checked })}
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
        <div className="actions photo-source-actions">
          <Link className="btn" href="/buckets?create=1">
            <Plus size={15} />
            新建存储桶
          </Link>
          <Link className="btn primary" href="/photos">
            浏览照片
          </Link>
        </div>
      </section>
    </>
  );
}
