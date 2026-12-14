"use client";

import { useState } from "react";
import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, Download, FileClock, RefreshCw, Settings2 } from "lucide-react";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { TextPreview, useTextPreview } from "@/features/files/file-preview";
import { useTranslation } from "@/i18n/provider";
import { request, RequestError } from "@/lib/api-client";
import { formatBytes, formatTime } from "@/lib/format";

const endpoint = "/api/system/audit-logs";
type LogFile = { name: string; size: number; modTime: string };
type LogList = { enabled: boolean; files: LogFile[] };

function LogPreview({ file, version }: { file: LogFile; version: number }) {
  const tr = useTranslation();
  const [pages, setPages] = useState<string[]>([]);
  const before = pages.at(-1);
  // Keep the newest page stable while the active log grows. Refresh gets a new size.
  const end = before ?? file.size;
  const url = endpoint + "?file=" + encodeURIComponent(file.name);
  const query = useTextPreview(url + "&preview=1" + (end ? "&before=" + end : ""), version);
  const older = query.data?.before;
  const changed = query.error instanceof RequestError && [404, 409].includes(query.error.status);
  return (
    <>
      <div className="file-preview-stage">
        {changed ? (
          <p role="alert">{tr("日志文件已变化，请刷新后重新查看。")}</p>
        ) : (
          <TextPreview key={before ?? "latest"} query={query} name={file.name} newestFirst />
        )}
      </div>
      <div className="audit-controls">
        <span>{formatBytes(file.size)} · {tr("修改时间")} <time dateTime={file.modTime}>{formatTime(file.modTime, tr.locale)}</time></span>
        {(older || pages.length > 0) && (
          <div className="inline-actions">
            <button className="btn" disabled={!pages.length} onClick={() => setPages(pages.slice(0, -1))}>
              <ChevronLeft size={15} />{tr("较新记录")}
            </button>
            <button className="btn" disabled={!older} onClick={() => older && setPages([...pages, older])}>
              {tr("较早记录")}<ChevronRight size={15} />
            </button>
          </div>
        )}
        <a className="btn" href={url} download={file.name}><Download size={15} />{tr("下载原文件")}</a>
      </div>
    </>
  );
}

export default function AuditPage() {
  const tr = useTranslation();
  const [selected, setSelected] = useState("");
  const logs = useQuery({
    queryKey: ["audit-logs"],
    queryFn: ({ signal }) => request<LogList>(endpoint, { signal }),
    refetchOnWindowFocus: false,
    staleTime: 0,
    gcTime: 0,
  });
  const files = logs.data?.files ?? [];
  const file = files.find((f) => f.name === selected) ?? files[0];
  return (
    <>
      <PageHeading
        title={tr("文件审计日志")}
        description={tr("查看上传、修改、删除和扫描记录，下载当前日志或归档。")}
        action={
          <div className="inline-actions">
            <Link href="/settings/schedules#indexBucket" className="btn"><Settings2 size={16} />{tr("日志设置")}</Link>
            <button className="btn" disabled={logs.isFetching} onClick={() => logs.refetch()}>
              <RefreshCw size={16} className={logs.isFetching ? "spin" : ""} />{tr("刷新")}
            </button>
          </div>
        }
      />
      {logs.isPending ? <Loading /> : logs.isError ? <QueryError error={logs.error} retry={logs.refetch} /> : (
        <section className="panel audit-logs">
          <div className="panel-bar">
            {file ? (
              <label className="bucket-picker">
                <FileClock size={17} />
                <select aria-label={tr("选择日志文件")} value={file.name} onChange={(e) => setSelected(e.target.value)}>
                  {files.map((f) => (
                    <option key={f.name} value={f.name}>
                      {f.name === "audit.log" ? tr("当前日志 · audit.log") : f.name}
                    </option>
                  ))}
                </select>
              </label>
            ) : <h2><FileClock size={18} />{tr("日志文件")}</h2>}
            {file && <small>{tr("最新记录在前")}</small>}
            <span className={logs.data.enabled ? "task-state active" : "task-state"}>
              {logs.data.enabled ? tr("正在记录") : tr("记录已关闭")}
            </span>
          </div>
          {file ? (
            <LogPreview key={file.name + logs.dataUpdatedAt} file={file} version={logs.dataUpdatedAt} />
          ) : (
            <div className="empty compact" role="status">
              <FileClock size={28} />
              <h3>{tr("暂无审计日志")}</h3>
              <p>{logs.data.enabled
                ? tr("下次操作文件或扫描存储桶后，点击刷新查看记录。")
                : tr("在日志设置中启用文件审计日志并保存，即可开始记录。")}</p>
            </div>
          )}
        </section>
      )}
    </>
  );
}
