"use client";

import { useTranslation } from "@/i18n/provider";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { QueryError } from "@/components/workspace";
import { request } from "@/lib/api-client";
import { formatBytes } from "@/lib/format";
import { notificationsQuery } from "./tasks";

type Copy = { id: number; bucket: string; path: string; result?: string };
type Report = { state: string; groups: { size: number; files: Copy[] }[] };

export function DuplicateNotification({ id, state }: { id: number; state: string }) {
  const tr = useTranslation();
  const [open, setOpen] = useState(false);
  const client = useQueryClient();
  const key = ["duplicate-report", id] as const;
  const url = `/api/system/duplicates/${id}`;
  const report = useQuery({
    queryKey: key,
    queryFn: ({ signal }) => request<Report>(url, { signal }),
    enabled: open,
  });
  const clean = useMutation({
    mutationFn: () => request<Report>(url, { method: "POST" }),
    onSuccess: (updated) => {
      client.setQueryData(key, updated);
      void client.invalidateQueries({ queryKey: notificationsQuery.queryKey });
      // File and photo lists may already be cached in this workspace.
      void client.invalidateQueries({ predicate: (query) => ["directory", "photo-library", "people", "buckets"].includes(String(query.queryKey[0])) });
    },
  });
  const status = report.data?.state ?? state;
  return (
    <details className="duplicate-details" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>{tr("查看重复明细")}{status === "done" ? tr(" · 已处理") : status === "partial" ? tr(" · 部分已跳过") : ""}</summary>
      {open && (report.isPending ? <p role="status">{tr("正在读取明细…")}</p> : report.isError ? (
        <QueryError error={report.error} retry={report.refetch} />
      ) : (
        <>
          {report.data.groups.map(({ size, files }) => (
            <section key={files[0].id}>
              <strong>{tr("{0} 个文件 · 每个 {1}", files.length, formatBytes(size))}</strong>
              <ul>
                {files.map((file, index) => (
                  <li key={file.id}><span>{index === 0 ? tr("保留") : (file.result && tr.message(file.result)) || tr("待删除")}</span> {file.bucket}{file.path}</li>
                ))}
              </ul>
            </section>
          ))}
          {status !== "done" && (
            <button type="button" className="btn danger" disabled={clean.isPending} onClick={() => clean.mutate()}>
              {clean.isPending ? tr("正在校验并删除…") : status === "partial" ? tr("重试跳过的副本") : tr("一键删除后加入的副本")}
            </button>
          )}
          {clean.error && <p role="alert">{tr.message(clean.error.message)}</p>}
        </>
      ))}
    </details>
  );
}
