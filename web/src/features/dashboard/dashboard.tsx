"use client";

import { useQuery } from "@tanstack/react-query";
import {
  Activity,
  ArchiveRestore,
  Bell,
  ArrowUpRight,
  Database,
  Files,
  Film,
  FolderSearch,
  HardDrive,
  Images,
  Layers3,
  Music2,
  RotateCw,
  ScanFace,
  type LucideIcon,
} from "lucide-react";
import Link from "next/link";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { bucketsQuery, type Bucket } from "@/features/buckets/api";
import { DuplicateNotification } from "./duplicate-notification";
import { SimilarImageNotification } from "./similar-image-notification";
import { notificationsQuery, tasksQuery, type BackgroundTask } from "@/features/dashboard/tasks";
import { usePeopleStatus, type PeopleStatus } from "@/features/photos/people-api";
import { request } from "@/lib/api-client";
import { formatBytes, formatTime } from "@/lib/format";

const taskTypes = {
  indexBucket: { title: "存储桶索引", icon: FolderSearch },
  syncBucket: { title: "备份同步", icon: ArchiveRestore },
  detectDuplicates: { title: "重复文件检测", icon: Files },
  indexPhoto: { title: "照片索引", icon: Images },
  indexMedia: { title: "媒体索引", icon: Film },
  indexMusic: { title: "音乐索引", icon: Music2 },
};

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
  return (
    <div className="metric">
      <div className={`metric-icon ${color}`}>
        <Icon size={21} />
      </div>
      <div>
        <span>{label}</span>
        <strong>{value?.toLocaleString("zh-CN") ?? "—"}</strong>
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
  const { running, pending, nextRun } = task;
  const details = [];
  if (running || pending) details.push(`运行 ${running} · 排队 ${pending}`);
  if (task.name === "indexMedia") {
    details.push("随存储桶更新，每小时复查");
  } else {
    details.push(nextRun ? `下次调度 ${formatTime(nextRun)}` : "未安排定时调度");
  }
  return (
    <TaskRow
      {...taskTypes[task.name]}
      detail={details.join(" · ")}
      status={running ? "运行中" : pending ? "排队中" : "空闲"}
      tone={running ? "active" : pending ? "waiting" : ""}
    />
  );
}

function FaceTask({ data }: { data: PeopleStatus }) {
  let status = "空闲";
  let tone = "";
  if (!data.available) status = "不可用";
  else if (data.running) {
    status = "运行中";
    tone = "active";
  } else if (!data.enabled) status = "已暂停";
  else if (data.issue) {
    status = "异常";
    tone = "problem";
  } else if (data.pending) {
    status = "排队中";
    tone = "waiting";
  }
  const progress = `待扫描 ${data.pending} · 已完成 ${data.done} · 失败 ${data.failed}`;
  return <TaskRow title="人脸识别" icon={ScanFace} status={status} tone={tone} detail={progress} />;
}

function StorageUsage({ buckets, total }: { buckets: Bucket[]; total: number }) {
  const largest = [...buckets].sort((a, b) => b.size - a.size || a.id - b.id).slice(0, 5);
  if (!largest.length)
    return (
      <div className="empty compact">
        <Database size={24} />
        <h3>还没有存储桶</h3>
        <Link className="btn" href="/buckets?create=1">
          新建存储桶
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
  const buckets = useQuery({ ...bucketsQuery, refetchInterval: 30_000 });
  const library = useQuery({
    queryKey: ["photo-library", "total"],
    queryFn: ({ signal }) => request<{ total: number }>("/api/photos/photos?limit=1", { signal }),
    refetchInterval: 30_000,
  });
  const tasks = useQuery(tasksQuery);
  const notifications = useQuery(notificationsQuery);
  const faces = usePeopleStatus();
  const bytes = buckets.data?.reduce((sum, bucket) => sum + bucket.size, 0);
  const targets = buckets.data?.reduce((sum, bucket) => sum + (bucket.backups?.length ?? 0), 0);
  const queries = [buckets, library, tasks, faces, notifications];
  const fetching = queries.some((query) => query.isFetching);
  return (
    <>
      <PageHeading
        title="仪表盘"
        description="查看工作空间的存储用量、照片库和后台任务。"
        action={
          <button
            className="btn"
            disabled={fetching}
            onClick={() => queries.forEach((q) => void q.refetch())}
          >
            <RotateCw size={15} className={fetching ? "spin" : ""} />
            刷新
          </button>
        }
      />
      <div className="metrics dashboard-metrics">
        <Metric label="存储桶" value={buckets.data?.length} icon={Database} color="" />
        <Metric
          label="已索引大小"
          value={bytes === undefined ? undefined : formatBytes(bytes)}
          icon={HardDrive}
          color="amber"
        />
        <Metric label="照片与视频" value={library.data?.total} icon={Images} color="blue" />
        <Metric label="备份目标" value={targets} icon={ArchiveRestore} color="violet" />
      </div>
      {library.isError && (
        <QueryError
          error={new Error(`照片库统计：${library.error.message}`)}
          retry={library.refetch}
        />
      )}
      <div className="dashboard-panels">
        <section className="panel">
          <div className="panel-bar">
            <h2>
              <Activity size={19} />
              后台任务
            </h2>
            <small>每 10 秒刷新</small>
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
              error={new Error(`人脸识别：${faces.error.message}`)}
              retry={faces.refetch}
            />
          )}
        </section>
        <section className="panel">
          <div className="panel-bar">
            <h2>
              <Layers3 size={19} />
              存储用量
            </h2>
            <Link className="section-link" href="/buckets">
              全部存储桶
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
            <h2><Bell size={19} />任务通知</h2>
            <small>最近 20 条</small>
          </div>
          {notifications.isPending ? (
            <Loading />
          ) : notifications.isError ? (
            <QueryError error={notifications.error} retry={notifications.refetch} />
          ) : notifications.data.length === 0 ? (
            <p className="empty compact">暂无任务通知</p>
          ) : (
            <ul className="task-list notification-list" aria-label="任务通知">
              {notifications.data.map(({ id, title, content, duplicateState, hasSimilarImages }) => (
                <li key={id} className="task-row">
                  <div>
                    <strong>{title}</strong>
                    <p>{content}</p>
                    {duplicateState && <DuplicateNotification id={id} state={duplicateState} />}
                    {hasSimilarImages && <SimilarImageNotification id={id} />}
                  </div>
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>
    </>
  );
}
