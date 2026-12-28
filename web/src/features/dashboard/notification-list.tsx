"use client";

import { useTranslation } from "@/i18n/provider";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ChevronRight, FolderOpen, Search } from "lucide-react";
import Link from "next/link";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import { request } from "@/lib/api-client";
import { formatTime } from "@/lib/format";
import { DuplicateNotification } from "./duplicate-notification";
import { SimilarImageNotification } from "./similar-image-notification";
import type { NotificationDetail, TaskNotification } from "./tasks";
import { directoryUrl } from "@/features/files/file-table";

const pageSize = 25;

function NotificationStamp({ item }: { item: TaskNotification }) {
  const tr = useTranslation();
  return (
    <span className="notification-stamp">
      {item.createdAt && <time dateTime={item.createdAt}>{formatTime(item.createdAt, tr.locale)} · </time>}
      #{item.id}
    </span>
  );
}

function IssueList({ details }: { details: NotificationDetail[] }) {
  const tr = useTranslation();
  const [filter, setFilter] = useState("");
  const [page, setPage] = useState(0);
  const term = filter.trim().toLocaleLowerCase();
  const matches = term
    ? details.filter(({ bucket, path, reason }) =>
        [bucket, path, tr.message(reason)].some((text) => text?.toLocaleLowerCase().includes(term)),
      )
    : details;
  const start = page * pageSize;
  return (
    <>
      <div className="issue-toolbar">
        <label className="search">
          <Search size={16} />
          <input
            type="search"
            aria-label={tr("搜索文件或原因")}
            placeholder={tr("搜索文件或原因")}
            value={filter}
            onChange={(e) => {
              setFilter(e.target.value);
              setPage(0);
            }}
          />
        </label>
        <span role="status">{term ? tr("匹配 {0} 条", matches.length) : tr("共 {0} 条", matches.length)}</span>
      </div>
      {matches.length === 0 ? (
        <p className="empty compact">{tr("没有符合条件的明细")}</p>
      ) : (
        <ol className="notification-issues" key={page + ":" + term} start={start + 1} aria-label={tr("问题明细")}>
          {matches.slice(start, start + pageSize).map(({ bucketId, bucket, path, reason }, index) => (
            <li key={index}>
              <strong>{bucket}{path}</strong>
              <p>{tr.message(reason)}</p>
              {bucketId && path && (
                <Link
                  prefetch={false}
                  className="section-link"
                  href={directoryUrl(bucketId, path.slice(0, path.lastIndexOf("/")) || "/")}
                >
                  <FolderOpen size={14} />{tr("打开所在目录")}
                </Link>
              )}
            </li>
          ))}
        </ol>
      )}
      {matches.length > pageSize && (
        <div className="issue-pages">
          <button className="btn" disabled={page === 0} onClick={() => setPage(page - 1)}>{tr("上一页")}</button>
          <span>{page + 1} / {Math.ceil(matches.length / pageSize)}</span>
          <button className="btn" disabled={start + pageSize >= matches.length} onClick={() => setPage(page + 1)}>{tr("下一页")}</button>
        </div>
      )}
    </>
  );
}

function NotificationDialog({ item, close }: { item: TaskNotification; close: () => void }) {
  const tr = useTranslation();
  const details = useQuery({
    queryKey: ["notification-details", item.id],
    queryFn: ({ signal }) => request<NotificationDetail[]>(`/api/system/notifications/${item.id}`, { signal }),
    enabled: !!item.detailCount,
    retry: false,
    staleTime: Infinity,
  });
  return (
    <Dialog title={tr.message(item.title)} className="notification-dialog" close={close} busy={false}>
      <NotificationStamp item={item} />
      <p>{tr.message(item.content)}</p>
      {item.detailCount ? (
        details.isPending ? <Loading /> : details.isError ? (
          <QueryError error={details.error} retry={details.refetch} />
        ) : (
          <IssueList details={details.data} />
        )
      ) : !item.createdAt && (
        <div className="notification-legacy">
          <p>{tr("这条历史通知只保存了摘要，无法还原当次明细。")}</p>
          {item.title === "音乐索引有错误" && (
            <>
              <p>{tr("音乐库的「来源提示」显示最近一次扫描的问题。重新扫描后，新通知会保留当次明细。")}</p>
              <div className="inline-actions">
                <Link className="btn" href="/music">{tr("打开音乐库")}</Link>
                <Link className="btn" href="/settings/music">{tr("管理音乐来源")}</Link>
              </div>
            </>
          )}
        </div>
      )}
    </Dialog>
  );
}

export function NotificationList({ items }: { items: TaskNotification[] }) {
  const tr = useTranslation();
  const [selected, setSelected] = useState<TaskNotification | null>(null);
  return (
    <>
      <ul className="task-list notification-list" aria-label={tr("任务通知")}>
        {items.map((item) => (
          <li key={item.id} className="task-row">
            {item.duplicateState || item.hasSimilarImages ? (
              <div>
                <strong>{tr.message(item.title)}</strong>
                <NotificationStamp item={item} />
                <p>{tr.message(item.content)}</p>
                {item.duplicateState && <DuplicateNotification id={item.id} state={item.duplicateState} />}
                {item.hasSimilarImages && <SimilarImageNotification id={item.id} />}
              </div>
            ) : (
              <button className="notification-open" aria-haspopup="dialog" onClick={() => setSelected(item)}>
                <span>
                  <strong>{tr.message(item.title)}</strong>
                  <NotificationStamp item={item} />
                  <span className="notification-summary">{tr.message(item.content)}</span>
                </span>
                <span className="section-link">{item.detailCount ? tr("查看明细") : tr("查看详情")}<ChevronRight size={16} /></span>
              </button>
            )}
          </li>
        ))}
      </ul>
      {selected && <NotificationDialog item={selected} close={() => setSelected(null)} />}
    </>
  );
}
