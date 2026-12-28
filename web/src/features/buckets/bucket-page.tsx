"use client";

import { useTranslation } from "@/i18n/provider";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArchiveRestore,
  ArrowUpRight,
  Database,
  FileStack,
  FolderSearch,
  HardDrive,
  HardDriveUpload,
  LockKeyhole,
  Pencil,
  Plus,
  RotateCw,
  Search,
  Trash2,
} from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState, type ReactNode } from "react";
import { Dialog, Loading, PageHeading, QueryError, StorageArt } from "@/components/workspace";
import { tasksQuery } from "@/features/dashboard/tasks";
import { syncKeyQuery } from "@/features/settings/sync-key-api";
import { formatBytes } from "@/lib/format";
import { pathSegments, useBrowserPathname, useUrlParams } from "@/lib/navigation";
import { bindBucketMarker, bucketsQuery, removeBucket, runBucketTask, unbindBucketEncryption, type Bucket } from "./api";
import { BucketForm } from "./bucket-form";

function BucketActions({ bucket, children }: { bucket: Bucket; children: ReactNode }) {
  const tr = useTranslation();
  const client = useQueryClient();
  const task = useMutation({
    mutationFn: (action: "scan" | "sync") => runBucketTask(bucket.id, action),
    onSuccess: () => { void client.invalidateQueries({ queryKey: tasksQuery.queryKey }); },
  });
  const offline = bucket.markerStatus && bucket.markerStatus !== "ready";
  const hasTargets = Boolean(bucket.backups?.length);
  return (
    <>
      <div className="row-actions bucket-actions">
        <button
          className="btn"
          aria-label={tr("立即扫描 {0}", bucket.name)}
          title={offline ? tr("请先连接并核对存储桶目录") : tr("扫描整个存储桶并更新文件索引")}
          disabled={Boolean(offline) || task.isPending}
          onClick={() => task.mutate("scan")}
        >
          <FolderSearch size={15} />{tr("立即扫描")}
        </button>
        <button
          className="btn"
          aria-label={tr("立即备份 {0}", bucket.name)}
          title={!hasTargets ? tr("请先编辑存储桶并添加备份地址") : offline ? tr("请先连接并核对存储桶目录") : tr("同步到已配置的备份地址")}
          disabled={!hasTargets || Boolean(offline) || task.isPending}
          onClick={() => task.mutate("sync")}
        >
          <HardDriveUpload size={15} />{tr("立即备份")}
        </button>
        {children}
      </div>
      {task.isSuccess && <small className="notice" role="status">{task.variables === "scan" ? tr("已提交扫描请求") : tr("已提交备份请求")}</small>}
      {task.isError && <small className="error-text" role="alert">{tr.message(task.error.message)}</small>}
    </>
  );
}

function BucketMarkerStatus({ bucket }: { bucket: Bucket }) {
  const tr = useTranslation();
  const client = useQueryClient();
  const [confirming, setConfirming] = useState(false);
  const bind = useMutation({
    mutationFn: () => bindBucketMarker(bucket),
    onSuccess: async () => {
      setConfirming(false);
      await client.invalidateQueries({ queryKey: bucketsQuery.queryKey });
    },
  });
  if (!bucket.markerStatus || bucket.markerStatus === "ready") return null;
  if (bucket.markerStatus !== "missing") {
    return <p role="status">{tr("同步已暂停 · ")}{bucket.markerStatus === "mismatch" ? tr("目录标记不匹配，请接回原盘。") : tr("无法读取目录标记，请检查挂载和权限。")}</p>;
  }
  return (
    <>
      <p role="status">{tr("同步已暂停 · 缺少目录标记。")}</p>
      <button className="btn" onClick={() => setConfirming(true)}>{tr("核对目录")}</button>
      {confirming && (
        <Dialog title={tr("绑定存储桶目录")} close={() => setConfirming(false)} busy={bind.isPending}>
          <p>{bucket.location}</p>
          <p>{tr("请检查原盘已挂载，目录内容完整。绑定后将恢复索引和同步，备份中独有的文件可能被移除。")}</p>
          {bind.error && <p role="alert" className="error-text">{tr.message(bind.error.message)}</p>}
          <div className="actions">
            <button className="btn" disabled={bind.isPending} onClick={() => setConfirming(false)}>{tr("取消")}</button>
            <button className="btn primary" disabled={bind.isPending} onClick={() => bind.mutate()}>{tr("已核对，绑定此目录")}</button>
          </div>
        </Dialog>
      )}
    </>
  );
}

function DeleteBucket({ bucket, close }: { bucket: Bucket; close: () => void }) {
  const tr = useTranslation();
  const client = useQueryClient();
  const remove = useMutation({
    mutationFn: () => removeBucket(bucket.id),
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: bucketsQuery.queryKey }),
        client.invalidateQueries({ queryKey: ["photo-sources"] }),
        client.invalidateQueries({ queryKey: ["photo-library"] }),
        client.invalidateQueries({ queryKey: ["media"] }),
        client.invalidateQueries({ queryKey: ["music-sources"] }),
        client.invalidateQueries({ queryKey: ["music-library"] }),
      ]);
      close();
    },
  });
  return (
    <Dialog title={tr("移除存储桶")} close={close} busy={remove.isPending}>
      <p>{tr("将「{0}」及其文件索引从 Fily 移除。磁盘文件会保留在原目录。", bucket.name)}</p>
      {remove.error && (
        <p role="alert" className="error-text">
          {tr.message(remove.error.message)}
        </p>
      )}
      <div className="actions">
        <button className="btn" onClick={close} disabled={remove.isPending}>
          {tr("取消")}
        </button>
        <button className="btn danger" disabled={remove.isPending} onClick={() => remove.mutate()}>
          {tr("确认移除")}
        </button>
      </div>
    </Dialog>
  );
}

function BucketEncryption({ bucket, close }: { bucket: Bucket; close: () => void }) {
  const tr = useTranslation();
  const client = useQueryClient();
  const targets = bucket.backups?.filter((target) => target.encrypted) ?? [];
  const unbind = useMutation({
    mutationFn: () => unbindBucketEncryption(bucket.id),
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: bucketsQuery.queryKey }),
        client.invalidateQueries({ queryKey: syncKeyQuery.queryKey }),
      ]);
    },
  });
  return (
    <Dialog title={tr("加密绑定 · {0}", bucket.name)} close={close} busy={unbind.isPending}>
      {targets.length ? (
        <>
          <p>{tr("解除后，此桶将停止向以下目录自动加密同步。已有备份保留在原目录，恢复时仍需原密钥。")}</p>
          <ul className="path-cell">
            {targets.map((target, index) => (
              <li key={index}>{target.location}</li>
            ))}
          </ul>
        </>
      ) : (
        <p role="status">{tr("此存储桶已无加密绑定。")}</p>
      )}
      {unbind.error && (
        <p className="error-text" role="alert">
          {tr.message(unbind.error.message)}
        </p>
      )}
      <div className="actions">
        <button className="btn" onClick={close} disabled={unbind.isPending}>
          {tr("关闭")}
        </button>
        {targets.length ? (
          <button
            className="btn danger"
            disabled={unbind.isPending}
            onClick={() => unbind.mutate()}
          >
            {unbind.isPending ? tr("正在解除…") : tr("解除此桶的加密绑定")}
          </button>
        ) : (
          <Link className="btn primary" href="/settings/keys">
            {tr("返回密钥管理")}
          </Link>
        )}
      </div>
    </Dialog>
  );
}

export function BucketPage() {
  const tr = useTranslation();
  const query = useQuery(bucketsQuery);
  const router = useRouter();
  const pathname = useBrowserPathname();
  const { params } = useUrlParams();
  const relative = pathSegments("/buckets", pathname);
  const [selected, setSelected] = useState<Bucket | null>(null);
  const [filter, setFilter] = useState("");
  const buckets = query.data ?? [];
  const shown = buckets.filter((b) =>
    (b.name + " " + b.location).toLowerCase().includes(filter.trim().toLowerCase()),
  );
  const createFromLink = relative[0] === "new";
  const editingId =
    relative[0] && /^\d+$/.test(relative[0]) && relative[1] === "edit"
      ? Number(relative[0])
      : null;
  const editingBucket = buckets.find((b) => b.id === editingId);
  const encryptionId =
    relative[0] && /^\d+$/.test(relative[0]) && relative[1] === "encryption"
      ? relative[0]
      : params.get("encryption");
  const encryptionBucket = buckets.find((b) => b.id === Number(encryptionId));
  useEffect(() => {
    if (params.get("create") === "1") router.replace("/buckets/new");
    else if (params.get("encryption")) {
      router.replace(`/buckets/${params.get("encryption")}/encryption`);
    }
  }, [params, router]);
  function close() {
    router.replace("/buckets");
  }
  return (
    <>
      <PageHeading
        title={tr("存储桶")}
        description={tr("管理已关联的服务器目录，查看文件和存储用量。")}
        action={
          <button className="btn primary" onClick={() => router.push("/buckets/new")}>
            <Plus size={17} />
            {tr("新建存储桶")}
          </button>
        }
      />
      <div className="metrics">
        <div className="metric">
          <div className="metric-icon">
            <Database />
          </div>
          <div>
            <span>{tr("存储桶总数")}</span>
            <strong>
              {query.data ? buckets.length : "—"}
            </strong>
          </div>
        </div>
        <div className="metric">
          <div className="metric-icon amber">
            <HardDrive />
          </div>
          <div>
            <span>{tr("已索引大小")}</span>
            <strong>
              {query.data ? formatBytes(buckets.reduce((sum, b) => sum + b.size, 0)) : "—"}
            </strong>
          </div>
        </div>
      </div>
      <section className="panel">
        <div className="panel-bar">
          <h2>
            <FileStack size={19} />
            {tr("存储桶列表")}
          </h2>
          <div className="toolbar">
            <label className="search">
              <Search size={15} />
              <input
                aria-label={tr("搜索存储桶")}
                placeholder={tr("搜索名称或目录")}
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
              />
            </label>
            <button
              className="btn square"
              aria-label={tr("刷新存储桶")}
              disabled={query.isFetching}
              onClick={() => query.refetch()}
            >
              <RotateCw size={16} />
            </button>
          </div>
        </div>
        {query.isPending ? (
          <Loading />
        ) : query.isError ? (
          <QueryError error={query.error} retry={query.refetch} />
        ) : buckets.length === 0 ? (
          <div className="empty">
            <StorageArt />
            <h3>{tr("添加第一个存储桶")}</h3>
            <p>{tr("将服务器目录关联到 Fily，即可在这里管理文件。")}</p>
            <button className="btn" onClick={() => router.push("/buckets/new")}>
              <Plus size={16} />
              {tr("新建存储桶")}
            </button>
          </div>
        ) : shown.length === 0 ? (
          <div className="empty compact">
            <Search size={26} />
            <h3>{tr("没有匹配的存储桶")}</h3>
            <button className="btn" onClick={() => setFilter("")}>
              {tr("清除搜索")}
            </button>
          </div>
        ) : (
          <div className="table-wrap">
            <table className="bucket-table">
              <thead>
                <tr>
                  <th>{tr("存储桶名称")}</th>
                  <th>{tr("服务器目录")}</th>
                  <th>{tr("索引大小")}</th>
                  <th>{tr("操作")}</th>
                </tr>
              </thead>
              <tbody>
                {shown.map((b) => (
                  <tr key={b.id}>
                    <td>
                      <Link className="item-link" href={`/files/${b.id}`}>
                        <span className="file-icon">
                          <Database size={18} />
                        </span>
                        <span>
                          <strong>{b.name}</strong>
                          {b.description && <small>{b.description}</small>}
                        </span>
                        <ArrowUpRight size={14} />
                      </Link>
                    </td>
                    <td className="path-cell">{b.location}<BucketMarkerStatus bucket={b} /></td>
                    <td className="numeric">{formatBytes(b.size)}</td>
                    <td>
                      <BucketActions bucket={b}>
                        <Link
                          className="icon-btn"
                          href={`/backups/${b.id}`}
                          title={tr("创建手动快照")}
                          aria-label={tr("为 {0} 创建手动快照", b.name)}
                        >
                          <ArchiveRestore size={15} />
                        </Link>
                        {b.backups?.some((target) => target.encrypted) && (
                          <Link
                            className="icon-btn"
                            href={`/buckets/${b.id}/encryption`}
                            title={tr("管理加密绑定")}
                            aria-label={tr("管理 {0} 的加密绑定", b.name)}
                          >
                            <LockKeyhole size={15} />
                          </Link>
                        )}
                        <button
                          className="icon-btn"
                          title={tr("编辑")}
                          aria-label={tr("编辑 {0}", b.name)}
                          onClick={() => router.push(`/buckets/${b.id}/edit`)}
                        >
                          <Pencil size={15} />
                        </button>
                        <button
                          className="icon-btn"
                          title={tr("移除")}
                          aria-label={tr("移除 {0}", b.name)}
                          onClick={() => setSelected(b)}
                        >
                          <Trash2 size={15} />
                        </button>
                      </BucketActions>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
      {createFromLink && <BucketForm close={close} />}
      {editingId !== null && query.isSuccess && editingBucket && (
        <BucketForm bucket={editingBucket} close={close} />
      )}
      {encryptionId &&
        query.isSuccess &&
        (encryptionBucket ? (
          <BucketEncryption bucket={encryptionBucket} close={() => router.replace("/buckets")} />
        ) : (
          <Dialog title={tr("找不到该存储桶")} busy={false} close={() => router.replace("/buckets")}>
            <Link className="btn" href="/settings/keys">
              {tr("返回密钥管理")}
            </Link>
          </Dialog>
        ))}
      {selected && <DeleteBucket bucket={selected} close={() => setSelected(null)} />}
    </>
  );
}
