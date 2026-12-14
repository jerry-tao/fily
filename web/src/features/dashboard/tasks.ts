import { queryOptions } from "@tanstack/react-query";
import { ArchiveRestore, Files, Film, FolderSearch, Images, Music2, ScanFace } from "lucide-react";
import { request } from "@/lib/api-client";

export const taskTypes = {
  indexBucket: { title: "存储桶索引", icon: FolderSearch },
  syncBucket: { title: "备份同步", icon: ArchiveRestore },
  indexPhoto: { title: "照片索引", icon: Images },
  indexMedia: { title: "媒体索引", icon: Film },
  indexMusic: { title: "音乐索引", icon: Music2 },
  detectDuplicates: { title: "重复文件检测", icon: Files },
  recognizeFaces: { title: "人脸识别", icon: ScanFace },
} as const;

export type BackgroundTask = {
  name: Exclude<keyof typeof taskTypes, "recognizeFaces">;
  running: number;
  pending: number;
  nextRun: string | null;
};

export type TaskRun = {
  id: number;
  name: keyof typeof taskTypes;
  startedAt: string;
  finishedAt: string;
  status: "success" | "warning" | "failed" | "deferred" | "canceled";
  summary: string;
};

export const tasksQuery = queryOptions({
  queryKey: ["background-tasks"],
  queryFn: ({ signal }) => request<BackgroundTask[]>("/api/system/tasks", { signal }),
  refetchInterval: 10_000,
});

export type TaskNotification = {
  id: number;
  title: string;
  content: string;
  createdAt?: string;
  detailCount?: number;
  duplicateState?: string;
  hasSimilarImages?: boolean;
};

export type NotificationDetail = {
  bucketId?: number;
  bucket?: string;
  path?: string;
  reason: string;
};

export const notificationsQuery = queryOptions({
  queryKey: ["task-notifications"],
  queryFn: ({ signal }) => request<TaskNotification[]>("/api/system/notifications", { signal }),
  refetchInterval: 10_000,
});
