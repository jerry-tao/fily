"use client";

import { useTranslation } from "@/i18n/provider";
import { useQuery } from "@tanstack/react-query";
import {
  Activity,
  ArchiveRestore,
  Bell,
  ArrowUpRight,
  BookOpen,
  Database,
  HardDrive,
  Images,
  Layers3,
  RotateCw,
  type LucideIcon,
} from "lucide-react";
import Link from "next/link";
import { useEffect, useState } from "react";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { bucketsQuery, type Bucket } from "@/features/buckets/api";
import { HistoryButton } from "./history";
import { NotificationList } from "./notification-list";
import {
  OnboardingGuide,
  readOnboardingDismissed,
  writeOnboardingDismissed,
} from "./onboarding-guide";
import { notificationsQuery, tasksQuery, taskTypes, type BackgroundTask } from "./tasks";
import { usePeopleStatus, type PeopleStatus } from "@/features/photos/people-api";
import { request } from "@/lib/api-client";
import { formatBytes, formatTime } from "@/lib/format";

function Metric({
  label,
  value,
  icon: Icon,
  color,
}: {
  label: string;
  value: string | number | undefined;
  icon: LucideIcon;
  color: string;
}) {
  const tr = useTranslation();
  return (
    <div className="metric">
      <div className={`metric-icon ${color}`}>
        <Icon size={21} />
      </div>
      <div>
        <span>{label}</span>
        <strong>{value?.toLocaleString(tr.locale) ?? "—"}</strong>
      </div>
    </div>
  );
}

function TaskRow({
  title,
  icon: Icon,
  status,
  tone,
  detail,
}: {
  title: string;
  icon: LucideIcon;
  status: string;
  tone: string;
  detail: string;
}) {
  return (
    <li className="task-row">
      <span className="file-icon neutral">
        <Icon size={17} />
      </span>
      <div>
        <strong>{title}</strong>
        <p>{detail}</p>
      </div>
      <span className={`task-state ${tone}`}>{status}</span>
    </li>
  );
}

function ScheduledTask({ task }: { task: BackgroundTask }) {
  const tr = useTranslation();
  const { running, pending, nextRun } = task;
  const details = [];
  if (running || pending) details.push(tr("运行 {0} · 排队 {1}", running, pending));
  details.push(nextRun ? tr("下次调度 {0}", formatTime(nextRun, tr.locale)) : tr("未安排定时调度"));
  return (
    <TaskRow
      icon={taskTypes[task.name].icon}
      title={tr(taskTypes[task.name].title)}
      detail={details.join(" · ")}
      status={running ? tr("运行中") : pending ? tr("排队中") : tr("空闲")}
      tone={running ? "active" : pending ? "waiting" : ""}
    />
  );
}

function FaceTask({ data }: { data: PeopleStatus }) {
  const tr = useTranslation();
  let status = tr("空闲");
  let tone = "";
  if (!data.available) status = tr("不可用");
  else if (data.running) {
    status = tr("运行中");
    tone = "active";
  } else if (!data.enabled) status = tr("已暂停");
  else if (data.issue) {
    status = tr("异常");
    tone = "problem";
  } else if (data.pending) {
    status = tr("排队中");
    tone = "waiting";
  }
  const progress = tr("待扫描 {0} · 已完成 {1} · 失败 {2}", data.pending, data.done, data.failed);
  const { title, icon } = taskTypes.recognizeFaces;
  return <TaskRow title={tr(title)} icon={icon} status={status} tone={tone} detail={progress} />;
}

function StorageUsage({ buckets, total }: { buckets: Bucket[]; total: number }) {
  const tr = useTranslation();
  const largest = [...buckets].sort((a, b) => b.size - a.size || a.id - b.id).slice(0, 5);
  if (!largest.length)
    return (
      <div className="empty compact">
        <Database size={24} />
        <h3>{tr("还没有存储桶")}</h3>
        <Link className="btn" href="/buckets?create=1">
          {tr("新建存储桶")}
        </Link>
      </div>
    );
  return (
    <ol className="usage-list">
      {largest.map((bucket) => (
        <li key={bucket.id}>
          <Link href={`/files?bucket=${bucket.id}`}>
            <span>{bucket.name}</span>
            <strong>{formatBytes(bucket.size)}</strong>
            <span className="usage-track" aria-hidden="true">
              <i style={{ width: `${total ? (100 * bucket.size) / total : 0}%` }} />
            </span>
          </Link>
        </li>
      ))}
    </ol>
  );
}

export function Dashboard() {
  const tr = useTranslation();
  const buckets = useQuery(bucketsQuery);
  const library = useQuery({
    queryKey: ["photo-library", "total"],
    queryFn: ({ signal }) => request<{ total: number }>("/api/photos/photos?limit=1", { signal }),
  });
  const tasks = useQuery(tasksQuery);
  const notifications = useQuery(notificationsQuery);
  const faces = usePeopleStatus();
  const bytes = buckets.data?.reduce((sum, bucket) => sum + bucket.size, 0);
  const targets = buckets.data?.reduce((sum, bucket) => sum + (bucket.backups?.length ?? 0), 0);
  const queries = [buckets, library, tasks, faces, notifications];
  const fetching = queries.some((query) => query.isFetching);
  const [guideState, setGuideState] = useState<"auto" | "open" | "dismissed">("auto");

  useEffect(() => {
    if (readOnboardingDismissed()) {
      setGuideState("dismissed");
    }
  }, []);

  const bucketCount = buckets.data?.length ?? 0;
  const showGuide =
    guideState === "open" || (guideState === "auto" && buckets.isSuccess && bucketCount === 0);

  function toggleGuide() {
    if (showGuide) {
      writeOnboardingDismissed(true);
      setGuideState("dismissed");
    } else {
      writeOnboardingDismissed(false);
      setGuideState("open");
    }
  }

  return (
    <>
      <PageHeading
        title={tr("仪表盘")}
        description={tr("查看工作空间的存储用量、照片库和后台任务。")}
        action={
          <div className="inline-actions">
            <button className="btn" type="button" onClick={toggleGuide}>
              <BookOpen size={15} />
              {showGuide ? tr("收起指引") : tr("使用指引")}
            </button>
            <button
              className="btn"
              disabled={fetching}
              onClick={() => queries.forEach((q) => void q.refetch())}
            >
              <RotateCw size={15} className={fetching ? "spin" : ""} />
              {tr("刷新")}
            </button>
          </div>
        }
      />
      {showGuide && (
        <OnboardingGuide
          bucketCount={bucketCount}
          onDismiss={() => {
            writeOnboardingDismissed(true);
            setGuideState("dismissed");
          }}
        />
      )}
      <div className="metrics dashboard-metrics">
        <Metric label={tr("存储桶")} value={buckets.data?.length} icon={Database} color="" />
        <Metric
          label={tr("已索引大小")}
          value={bytes === undefined ? undefined : formatBytes(bytes)}
          icon={HardDrive}
          color="amber"
        />
        <Metric label={tr("照片与视频")} value={library.data?.total} icon={Images} color="blue" />
        <Metric label={tr("备份目标")} value={targets} icon={ArchiveRestore} color="violet" />
      </div>
      {library.isError && (
        <QueryError
          error={new Error(tr("照片库统计：{0}", tr.message(library.error.message)))}
          retry={library.refetch}
        />
      )}
      <div className="dashboard-panels">
        <section className="panel">
          <div className="panel-bar">
            <h2>
              <Activity size={19} />
              {tr("后台任务")}
            </h2>
            <div className="inline-actions">
              <small>{tr("每 10 秒刷新")}</small>
              <HistoryButton kind="tasks" />
            </div>
          </div>
          {tasks.isPending && <Loading />}
          {tasks.isError && <QueryError error={tasks.error} retry={tasks.refetch} />}
          <ul className="task-list">
            {tasks.data?.map((task) => (
              <ScheduledTask task={task} key={task.name} />
            ))}
            {faces.data && <FaceTask data={faces.data} />}
          </ul>
          {faces.isPending && <Loading />}
          {faces.isError && (
            <QueryError
              error={new Error(tr("人脸识别：{0}", tr.message(faces.error.message)))}
              retry={faces.refetch}
            />
          )}
        </section>
        <section className="panel">
          <div className="panel-bar">
            <h2>
              <Layers3 size={19} />
              {tr("存储用量")}
            </h2>
            <Link className="section-link" href="/buckets">
              {tr("全部存储桶")}
              <ArrowUpRight size={14} />
            </Link>
          </div>
          {buckets.isPending ? (
            <Loading />
          ) : buckets.isError ? (
            <QueryError error={buckets.error} retry={buckets.refetch} />
          ) : (
            <StorageUsage buckets={buckets.data} total={bytes ?? 0} />
          )}
        </section>
        <section className="panel notifications-panel">
          <div className="panel-bar">
            <h2><Bell size={19} />{tr("任务通知")}</h2>
            <div className="inline-actions">
              <small>{tr("最近 20 条")}</small>
              <HistoryButton kind="notifications" />
            </div>
          </div>
          {notifications.isPending ? (
            <Loading />
          ) : notifications.isError ? (
            <QueryError error={notifications.error} retry={notifications.refetch} />
          ) : notifications.data.length === 0 ? (
            <p className="empty compact">{tr("暂无任务通知")}</p>
          ) : (
            <NotificationList items={notifications.data} />
          )}
        </section>
      </div>
    </>
  );
}
