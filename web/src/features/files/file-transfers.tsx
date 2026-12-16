"use client";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, Ban, CheckCircle2, FolderInput, LoaderCircle, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "@/i18n/provider";
import { formatBytes } from "@/lib/format";
import {
  cancelFileTransfer,
  dismissFileTransfer,
  fileTransfersQuery,
  isActiveTransfer,
  type FileTransferTask,
} from "./api";
import { invalidateFileQueries } from "./file-dialogs";

const emptyTasks: FileTransferTask[] = [];

function displayVirtualPath(vpath: string) {
  return vpath.replace(/^\/+/, "");
}

function progressPercent(task: FileTransferTask): number | undefined {
  if (task.status === "committing" || task.status === "completed") return 100;
  if (task.bytesTotal <= 0) return undefined;
  return Math.min(100, Math.floor((task.bytesCopied / task.bytesTotal) * 100));
}

export function FileTransferBar() {
  const tr = useTranslation();
  const client = useQueryClient();
  const prevActiveRef = useRef<Set<string>>(new Set());
  const [cancelling, setCancelling] = useState<Set<string>>(() => new Set());
  const [actionErrors, setActionErrors] = useState<Record<string, string>>({});

  const query = useQuery({
    ...fileTransfersQuery,
    refetchInterval: (q) => {
      const list = q.state.data?.tasks ?? [];
      return list.some(isActiveTransfer) ? 500 : false;
    },
  });

  const tasks = query.data?.tasks ?? emptyTasks;

  useEffect(() => {
    const prevActive = prevActiveRef.current;
    const completedNow = tasks.some(
      (task) => prevActive.has(task.id) && task.status === "completed",
    );
    const nextActive = new Set(tasks.filter(isActiveTransfer).map((task) => task.id));
    prevActiveRef.current = nextActive;
    if (completedNow) {
      void invalidateFileQueries(client);
    }
  }, [client, tasks]);

  if (tasks.length === 0) return null;

  async function handleCancel(task: FileTransferTask) {
    setCancelling((prev) => new Set(prev).add(task.id));
    setActionErrors((prev) => {
      if (!(task.id in prev)) return prev;
      const next = { ...prev };
      delete next[task.id];
      return next;
    });
    try {
      await cancelFileTransfer(task.id);
      await client.invalidateQueries({ queryKey: fileTransfersQuery.queryKey });
    } catch (error) {
      const message = error instanceof Error ? error.message : "取消失败";
      setActionErrors((prev) => ({ ...prev, [task.id]: message }));
      void client.invalidateQueries({ queryKey: fileTransfersQuery.queryKey });
    } finally {
      setCancelling((prev) => {
        const next = new Set(prev);
        next.delete(task.id);
        return next;
      });
    }
  }

  async function handleDismiss(id: string) {
    client.setQueryData<{ tasks: FileTransferTask[] }>(fileTransfersQuery.queryKey, (prev) => ({
      tasks: (prev?.tasks ?? []).filter((t) => t.id !== id),
    }));
    setActionErrors((prev) => {
      if (!(id in prev)) return prev;
      const next = { ...prev };
      delete next[id];
      return next;
    });
    try {
      await dismissFileTransfer(id);
    } catch {
      void client.invalidateQueries({ queryKey: fileTransfersQuery.queryKey });
    }
  }

  return (
    <aside className="transfer-dock-bar" aria-label={tr("文件移动进度")}>
      {tasks.map((task) => {
        const active = isActiveTransfer(task);
        const percent = progressPercent(task);
        const isCancelling = cancelling.has(task.id);
        const targetLabel = displayVirtualPath(task.targetDir);
        const inlineError = actionErrors[task.id];

        let statusText: string;
        if (task.status === "copying") {
          if (task.bytesTotal > 0) {
            const base = tr(
              "正在复制 {0} / {1}",
              formatBytes(task.bytesCopied),
              formatBytes(task.bytesTotal),
            );
            const pct = percent !== undefined ? ` · ${percent}%` : "";
            const filesPart =
              task.isDir && task.filesTotal > 1
                ? ` · ${tr("{0} / {1} 个文件", task.filesCopied, task.filesTotal)}`
                : "";
            statusText = `${base}${pct}${filesPart}`;
          } else {
            statusText = tr("正在准备移动…");
          }
        } else if (task.status === "committing") {
          statusText = tr("复制完成，正在写入目标位置…");
        } else if (task.status === "completed") {
          statusText = tr("移动完成");
        } else if (task.status === "cancelled") {
          statusText = tr("已取消，已清理临时文件");
        } else {
          statusText = tr.message(task.error || "移动失败");
        }

        return (
          <div key={task.id} className={`transfer-item ${task.status}`}>
            <span className={`transfer-icon ${task.status}`} aria-hidden="true">
              {task.status === "copying" ? (
                <FolderInput size={18} />
              ) : task.status === "committing" ? (
                <LoaderCircle size={18} className="spin" />
              ) : task.status === "completed" ? (
                <CheckCircle2 size={18} />
              ) : task.status === "cancelled" ? (
                <Ban size={18} />
              ) : (
                <AlertCircle size={18} />
              )}
            </span>
            <div className="transfer-body">
              <div className="transfer-head">
                <strong>{task.name}</strong>
                <span className="transfer-target">→ {targetLabel}</span>
              </div>
              <small className={task.status === "failed" || inlineError ? "error-text" : undefined} role="status">
                {inlineError ? tr.message(inlineError) : statusText}
              </small>
              {active && (
                <progress
                  className="transfer-progress"
                  aria-label={tr("{0} 移动进度", task.name)}
                  max={100}
                  value={percent}
                />
              )}
            </div>
            <div className="transfer-actions">
              {task.status === "copying" ? (
                <button
                  type="button"
                  className="btn"
                  disabled={isCancelling}
                  onClick={() => void handleCancel(task)}
                >
                  {isCancelling ? tr("取消中…") : tr("取消")}
                </button>
              ) : task.status === "committing" ? (
                <button type="button" className="btn" disabled>
                  {tr("即将完成")}
                </button>
              ) : (
                <button
                  type="button"
                  className="icon-btn"
                  aria-label={tr("关闭")}
                  onClick={() => void handleDismiss(task.id)}
                >
                  <X size={16} />
                </button>
              )}
            </div>
          </div>
        );
      })}
    </aside>
  );
}
