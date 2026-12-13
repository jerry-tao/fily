"use client";

import { useTranslation } from "@/i18n/provider";
import { useQuery } from "@tanstack/react-query";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import type { ReactNode } from "react";
import { BucketPicker, EmptyBuckets, Loading, QueryError } from "@/components/workspace";
import { bucketsQuery, type Bucket } from "./api";

export function BucketWorkspace({ children }: { children: (bucket: Bucket) => ReactNode }) {
  const tr = useTranslation();
  const buckets = useQuery(bucketsQuery);
  const params = useSearchParams();
  const pathname = usePathname();
  const router = useRouter();

  if (buckets.isPending) return <Loading />;
  if (buckets.isError) return <QueryError error={buckets.error} retry={buckets.refetch} />;
  if (!buckets.data.length)
    return (
      <section className="panel">
        <EmptyBuckets />
      </section>
    );
  const id = params.get("bucket");
  const selected = id ? buckets.data.find((b) => b.id === Number(id)) : buckets.data[0];
  if (!selected)
    return (
      <div className="error-box" role="alert">
        {tr("找不到该存储桶。")}
        <button className="btn" onClick={() => router.replace(pathname)}>
          {tr("返回存储桶选择")}
        </button>
      </div>
    );

  return (
    <>
      <div className="context-bar">
        <BucketPicker
          buckets={buckets.data}
          selected={selected.id}
          change={(next) => router.push(`${pathname}?bucket=${next}`)}
        />
        <span className="location">{selected.location}</span>
      </div>
      {children(selected)}
    </>
  );
}
