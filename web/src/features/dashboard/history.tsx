"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ChevronRight, History, Search } from "lucide-react";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import { useTranslation } from "@/i18n/provider";
import { request } from "@/lib/api-client";
import { formatTime } from "@/lib/format";
import { NotificationList } from "./notification-list";
import { notificationsQuery, tasksQuery, taskTypes, type TaskNotification, type TaskRun } from "./tasks";

const outcomes = {
  success: { label: "已完成", tone: "active" },
  warning: { label: "有警告", tone: "waiting" },
  failed: { label: "失败", tone: "problem" },
  deferred: { label: "已延后", tone: "waiting" },
  canceled: { label: "已取消", tone: "" },
} as const;

function RunRow({ run }: { run: TaskRun }) {
  const tr = useTranslation();
  const { title, icon: Icon } = taskTypes[run.name];
  const { label, tone } = outcomes[run.status];
  const ms = Math.max(0, Date.parse(run.finishedAt) - Date.parse(run.startedAt));
  const duration = ms < 1000
    ? tr("耗时 {0} 毫秒", ms)
    : tr("耗时 {0} 秒", (ms / 1000).toLocaleString(tr.locale, { maximumFractionDigits: 1 }));
  return (
    <li className="task-row run-row">
      <span className="file-icon neutral"><Icon size={17} /></span>
      <div>
        <strong>{tr(title)}</strong>
        <span className="notification-stamp">
          <time dateTime={run.startedAt}>{tr("开始于 {0}", formatTime(run.startedAt, tr.locale))}</time>
          {" · "}<span>{duration}</span>
        </span>
        <p>{tr.message(run.summary)}</p>
      </div>
      <span className={`task-state ${tone}`}>{tr(label)}</span>
    </li>
  );
}

function TaskHistory() {
  const tr = useTranslation();
  const [name, setName] = useState("");
  const history = useQuery({
    queryKey: [...tasksQuery.queryKey, "history"],
    queryFn: ({ signal }) => request<TaskRun[]>("/api/system/tasks/history", { signal }),
    staleTime: 0,
    refetchInterval: 10_000,
  });
  if (history.isPending) return <Loading />;
  if (history.isError) return <QueryError error={history.error} retry={history.refetch} />;
  const runs = history.data.filter((run) => !name || run.name === name);
  return (
    <>
      <div className="issue-toolbar">
        <select aria-label={tr("任务类型")} value={name} onChange={(e) => setName(e.target.value)}>
          <option value="">{tr("全部任务")}</option>
          {Object.entries(taskTypes).map(([key, task]) => (
            <option key={key} value={key}>{tr(task.title)}</option>
          ))}
        </select>
        <span role="status">{tr("共 {0} 条", runs.length)}</span>
      </div>
      {runs.length ? (
        <ul className="task-list" key={name} aria-label={tr("任务执行历史")}>
          {runs.map((run) => <RunRow run={run} key={run.id} />)}
        </ul>
      ) : <p className="empty compact">{tr("暂无执行记录")}</p>}
    </>
  );
}

function AllNotifications() {
  const tr = useTranslation();
  const [filter, setFilter] = useState("");
  const history = useQuery({
    queryKey: [...notificationsQuery.queryKey, "all"],
    queryFn: ({ signal }) => request<TaskNotification[]>("/api/system/notifications?all=1", { signal }),
    staleTime: 0,
    refetchInterval: 10_000,
  });
  if (history.isPending) return <Loading />;
  if (history.isError) return <QueryError error={history.error} retry={history.refetch} />;
  const term = filter.trim().toLocaleLowerCase();
  const items = term ? history.data.filter(({ title, content }) =>
    [title, content].some((value) => tr.message(value).toLocaleLowerCase().includes(term)),
  ) : history.data;
  return (
    <>
      <div className="issue-toolbar">
        <label className="search">
          <Search size={16} />
          <input type="search" aria-label={tr("搜索通知")} placeholder={tr("搜索通知")}
            value={filter} onChange={(e) => setFilter(e.target.value)} />
        </label>
        <span role="status">{term ? tr("匹配 {0} 条", items.length) : tr("共 {0} 条", items.length)}</span>
      </div>
      {items.length ? <NotificationList key={term} items={items} /> : (
        <p className="empty compact">{term ? tr("没有符合条件的通知") : tr("暂无任务通知")}</p>
      )}
    </>
  );
}

export function HistoryButton({ kind }: { kind: "tasks" | "notifications" }) {
  const tr = useTranslation();
  const [open, setOpen] = useState(false);
  const tasks = kind === "tasks";
  return (
    <>
      <button type="button" className="section-link" aria-haspopup="dialog" onClick={() => setOpen(true)}>
        {tasks ? <><History size={14} />{tr("执行历史")}</> : <>{tr("查看全部")}<ChevronRight size={14} /></>}
      </button>
      {open && (
        <Dialog title={tasks ? tr("任务执行历史") : tr("全部任务通知")} className="history-dialog"
          close={() => setOpen(false)} busy={false}>
          {tasks ? <TaskHistory /> : <AllNotifications />}
        </Dialog>
      )}
    </>
  );
}
