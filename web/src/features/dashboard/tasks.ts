import { queryOptions } from "@tanstack/react-query";
import { request } from "@/lib/api-client";

export type BackgroundTask = {
  name: "indexBucket" | "syncBucket" | "indexPhoto" | "indexMedia" | "indexMusic" | "detectDuplicates";
  running: number;
  pending: number;
  nextRun: string | null;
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
