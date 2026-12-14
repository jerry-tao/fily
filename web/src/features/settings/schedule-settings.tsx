"use client";

import { useTranslation } from "@/i18n/provider";
import Link from "next/link";
import { useState } from "react";
import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArchiveRestore, Files, FolderSearch } from "lucide-react";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { notificationsQuery, tasksQuery } from "@/features/dashboard/tasks";
import { fetchResponse, jsonBody, request } from "@/lib/api-client";
import { formatTime } from "@/lib/format";

const tasks = {
  detectDuplicates: { title: "重复文件检测", icon: Files },
  indexBucket: { title: "存储桶文件索引", icon: FolderSearch },
  syncBucket: { title: "备份同步", icon: ArchiveRestore },
} as const;
type TaskName = keyof typeof tasks;
type Schedules = Record<TaskName, string> & {
  duplicatesEnabled: boolean;
  hashAllFiles: boolean;
  auditLog: boolean;
  similarImages: boolean;
};
const endpoint = "/api/system/schedules";
const schedulesQuery = queryOptions({
  queryKey: ["task-schedules"],
  queryFn: ({ signal }) => request<Schedules>(endpoint, { signal }),
  staleTime: 0,
});

const presets = [
  ["* * * * *", "每分钟"],
  ["*/5 * * * *", "每 5 分钟"],
  ["*/15 * * * *", "每 15 分钟"],
  ["*/30 * * * *", "每 30 分钟"],
  ["0 * * * *", "每小时整点"],
] as const;

function readSchedule(schedule: string) {
  const daily = /^(\d{1,2}) (\d{1,2}) \* \* \*$/.exec(schedule);
  if (daily)
    return { mode: "daily", value: daily[2].padStart(2, "0") + ":" + daily[1].padStart(2, "0") };
  if (presets.some(([spec]) => spec === schedule)) return { mode: schedule, value: schedule };
  return { mode: "custom", value: schedule };
}

function toSchedule(mode: string, value: string) {
  if (mode !== "daily") return value.trim();
  if (!value) return "";
  const [hour, minute] = value.split(":").map(Number);
  return `${minute} ${hour} * * *`;
}

function ScheduleForm({
  name,
  current,
  nextRun,
  enabled,
  auditLog,
  similarImages,
}: {
  name: TaskName;
  current: string;
  nextRun?: string | null;
  enabled?: boolean;
  auditLog?: boolean;
  similarImages?: boolean;
}) {
  const tr = useTranslation();
  const { title, icon: Icon } = tasks[name];
  const client = useQueryClient();
  const [draft, setDraft] = useState<ReturnType<typeof readSchedule> | null>(null);
  const { mode, value } = draft ?? readSchedule(current);
  const schedule = toSchedule(mode, value);
  const [enabledDraft, setEnabledDraft] = useState<boolean | null>(null);
  const checked = enabledDraft ?? enabled;
  const [similarDraft, setSimilarDraft] = useState<boolean | null>(null);
  const includeSimilar = similarDraft ?? similarImages;
  const [auditDraft, setAuditDraft] = useState<boolean | null>(null);
  const hasChanges = current !== schedule || checked !== enabled || includeSimilar !== similarImages ||
    (auditDraft !== null && auditDraft !== auditLog);
  const scan = useMutation({
    mutationFn: () => fetchResponse("/api/system/duplicates/scan", { method: "POST" }),
    onSuccess: () => client.invalidateQueries({ queryKey: notificationsQuery.queryKey }),
  });
  const save = useMutation({
    mutationFn: () => {
      const option = name === "indexBucket"
        ? { hashAllFiles: checked, auditLog: auditDraft ?? undefined }
        : { enabled: checked };
      return request(endpoint, jsonBody("PUT", { task: name, schedule, ...option, similarImages: includeSimilar }));
    },
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: schedulesQuery.queryKey }),
        client.invalidateQueries({ queryKey: tasksQuery.queryKey }),
      ]);
      setDraft(null);
      setEnabledDraft(null);
      setAuditDraft(null);
      setSimilarDraft(null);
    },
  });
  function edit(nextMode: string, nextValue: string) {
    save.reset();
    setDraft({ mode: nextMode, value: nextValue });
  }
  return (
    <section className="panel" aria-labelledby={name}>
      <div className="panel-bar">
        <h2 id={name}>
          <Icon size={19} />
          {tr(title)}
        </h2>
      </div>
      <form
        className="form settings-body"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        <fieldset disabled={save.isPending}>
          {enabled !== undefined && (
            <label className="duplicate-switch">
              <input type="checkbox" checked={checked} onChange={(e) => {
                save.reset();
                setEnabledDraft(e.target.checked);
              }} />
              {name === "indexBucket" ? tr("计算所有文件的完整哈希") : tr("启用重复文件检测")}
            </label>
          )}
          {name === "indexBucket" && <>
            <small>{tr("默认按需计算。开启后，下次索引会为所有缺少完整哈希的文件补算。")}</small>
            <label className="duplicate-switch">
              <input type="checkbox" checked={auditDraft ?? auditLog ?? false} onChange={(e) => {
                save.reset();
                setAuditDraft(e.target.checked);
              }} />
              {tr("启用文件审计日志")}
            </label>
            <small>{tr("将文件路径、操作和扫描结果写入数据目录下的 logs/audit.log。每份 10 MB，含当前日志最多保留 10 份。")}</small>
            <Link className="section-link" href="/settings/audit">{tr("查看审计日志")}</Link>
          </>}
          {name === "detectDuplicates" && <>
            <label className="duplicate-switch">
              <input type="checkbox" checked={includeSimilar ?? false} disabled={!checked} onChange={(e) => {
                save.reset();
                setSimilarDraft(e.target.checked);
              }} />
              {tr("同时检测相似图片")}
            </label>
            <small>{tr("比较所有存储桶中已索引图片的画面。相似结果会在首页任务通知中列出，供你逐组核对。")}</small>
          </>}
          <label>
            {tr("运行频率")}
            <select
              value={mode}
              onChange={(e) => {
                const selected = e.target.value;
                edit(
                  selected,
                  selected === "daily" ? "00:00" : selected === "custom" ? schedule : selected,
                );
              }}
            >
              {presets.map(([spec, label]) => (
                <option key={spec} value={spec}>
                  {tr(label)}
                </option>
              ))}
              <option value="daily">{tr("每天")}</option>
              <option value="custom">{tr("自定义 Cron")}</option>
            </select>
          </label>
          {mode === "daily" && (
            <label>
              {tr("运行时刻")}
              <input
                type="time"
                required
                value={value}
                onChange={(e) => edit(mode, e.target.value)}
              />
            </label>
          )}
          {mode === "custom" && (
            <label>
              {tr("Cron 表达式")}
              <input
                required
                value={value}
                spellCheck={false}
                autoCapitalize="none"
                aria-describedby={name + "-hint"}
                onChange={(e) => edit(mode, e.target.value)}
              />
              <small id={name + "-hint"}>
                {tr("依次填写分、时、日、月、星期。例如 0 2 * * 1 表示每周一 02:00。")}
              </small>
            </label>
          )}
          <div className="inline-actions">
            <button className="btn primary" disabled={!schedule || !hasChanges}>
              {save.isPending ? tr("正在保存…") : enabled !== undefined ? tr("保存设置") : tr("保存时间")}
            </button>
            {name === "detectDuplicates" && <button type="button" className="btn" disabled={!enabled || hasChanges || scan.isPending} onClick={() => scan.mutate()}>
              {scan.isPending ? tr("正在检测…") : tr("立即检测")}
            </button>}
            {save.isSuccess && <span role="status">{tr("已保存")}</span>}
          </div>
        </fieldset>
        {scan.isSuccess && <p role="status">{tr("检测完成，明细见首页任务通知。")}</p>}
        {scan.error && <p className="error-text" role="alert">{tr.message(scan.error.message)}</p>}
        {save.error && (
          <p className="error-text" role="alert">
            {tr("保存失败，")}{tr.message(save.error.message)}
          </p>
        )}
        {nextRun !== undefined && (
          <p>{nextRun ? tr("下次调度（本地时间） {0}", formatTime(nextRun, tr.locale)) : tr("未安排定时调度")}</p>
        )}
      </form>
    </section>
  );
}

export function ScheduleSettings() {
  const tr = useTranslation();
  const schedules = useQuery(schedulesQuery);
  const activity = useQuery(tasksQuery);
  return (
    <>
      <PageHeading
        title={tr("任务调度")}
        description={tr("按服务器时间运行。索引适用于所有存储桶，自动备份适用于已绑定备份目标的桶。")}
      />
      {schedules.isPending ? (
        <Loading />
      ) : schedules.isError ? (
        <QueryError error={schedules.error} retry={schedules.refetch} />
      ) : (
        <div className="schedule-settings">
          {(["indexBucket", "syncBucket", "detectDuplicates"] as const).map((name) => (
            <ScheduleForm
              key={name}
              name={name}
              current={schedules.data[name]}
              auditLog={name === "indexBucket" ? schedules.data.auditLog : undefined}
              similarImages={name === "detectDuplicates" ? schedules.data.similarImages : undefined}
              enabled={name === "detectDuplicates" ? schedules.data.duplicatesEnabled : name === "indexBucket" ? schedules.data.hashAllFiles : undefined}
              nextRun={activity.data?.find((task) => task.name === name)?.nextRun}
            />
          ))}
        </div>
      )}
      {activity.isError && <QueryError error={activity.error} retry={activity.refetch} />}
    </>
  );
}
