"use client";

import { useTranslation } from "@/i18n/provider";
import { directoryUrl } from "@/features/files/file-table";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { QueryError } from "@/components/workspace";
import { request } from "@/lib/api-client";

type SimilarImage = { id: number; bucketId: number; bucket: string; path: string };

export function SimilarImageNotification({ id }: { id: number }) {
  const tr = useTranslation();
  const [open, setOpen] = useState(false);
  const report = useQuery({
    queryKey: ["similar-image-report", id],
    queryFn: ({ signal }) => request<SimilarImage[][]>(`/api/system/duplicates/similar-images/${id}`, { signal }),
    enabled: open,
  });
  return (
    <details className="duplicate-details" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>{tr("查看相似图片")}</summary>
      {open && (report.isPending ? <p role="status">{tr("正在读取图片分组…")}</p> : report.isError ? (
        <QueryError error={report.error} retry={report.refetch} />
      ) : report.data.map((files, i) => (
        <section key={files[0].id}>
          <strong>{tr("第 {0} 组 · {1} 张图片", i + 1, files.length)}</strong>
          <ul>
            {files.map((file) => (
              <li key={file.id}>
                <Link href={directoryUrl(file.bucketId, file.path.slice(0, file.path.lastIndexOf("/")) || "/")}
                  title={tr("打开所在目录")}>{file.bucket}{file.path}</Link>
              </li>
            ))}
          </ul>
        </section>
      )))}
    </details>
  );
}
