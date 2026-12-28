"use client";

import { useTranslation } from "@/i18n/provider";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Archive, CheckCircle2, KeyRound, LoaderCircle } from "lucide-react";
import Link from "next/link";
import { useEffect } from "react";
import { useRouter } from "next/navigation";
import { useBackupDestination } from "./backup-session";
import { syncKeyQuery } from "@/features/settings/sync-key-api";
import { PageHeading, QueryError } from "@/components/workspace";
import { BucketWorkspace } from "@/features/buckets/bucket-workspace";
import type { Bucket } from "@/features/buckets/api";
import { formatTime } from "@/lib/format";
import { pathSegments, useBrowserPathname, useUrlParams } from "@/lib/navigation";
import { createBackup } from "./api";

function BackupForm({ bucket }: { bucket: Bucket }) {
  const tr = useTranslation();
  const { destination, setDestination } = useBackupDestination(bucket.id);
  const key = useQuery(syncKeyQuery);
  const ready = key.isSuccess && !!key.data.fingerprint;
  const backup = useMutation({
    mutationFn: () => createBackup(bucket.id, destination.trim()),
  });

  return (
    <section className="panel backup-panel">
      <div className="panel-bar">
        <h2>
          <Archive size={19} />
          {tr("创建加密快照")}
        </h2>
      </div>
      <form
        className="form backup-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (ready && destination.trim() && !backup.isPending) backup.mutate();
        }}
      >
        <fieldset disabled={backup.isPending}>
          <label>
            {tr("备份目录")}
            <input
              required
              value={destination}
              placeholder={tr("服务器目录")}
              onChange={(e) => setDestination(e.target.value)}
            />
            <small>{tr("选择服务器上已有的目录。每次备份都会在其中生成独立的快照目录。")}</small>
          </label>
          <div className="key-section">
            <h3>
              <KeyRound size={16} />
              {tr("恢复密钥")}
            </h3>
            {key.isError ? (
              <QueryError error={key.error} retry={key.refetch} />
            ) : (
              <p>
                {key.isPending
                  ? tr("正在检查全局密钥…")
                  : ready
                    ? tr("此快照使用服务器的全局 Sync.key 加密。")
                    : tr("尚未配置全局密钥，请先在设置中新建或导入。")}
              </p>
            )}
            <Link className="btn" href="/settings/keys">
              {tr("管理密钥")}
            </Link>
          </div>
        </fieldset>
        <div>
          <button
            className="btn primary"
            disabled={!ready || !destination.trim() || backup.isPending}
          >
            {backup.isPending ? <LoaderCircle className="spin" size={16} /> : <Archive size={16} />}
            {backup.isPending ? tr("正在备份…") : tr("开始备份")}
          </button>
        </div>
        {backup.error && (
          <p className="error-text" role="alert">
            {tr.message(backup.error.message)}
          </p>
        )}
        {backup.data && (
          <div className="backup-result" role="status">
            <CheckCircle2 size={20} />
            <div>
              <strong>{tr("备份已完成")}</strong>
              <p>{formatTime(backup.data.time, tr.locale)}</p>
              <code>{backup.data.location}</code>
            </div>
          </div>
        )}
      </form>
    </section>
  );
}

export function BackupPage() {
  const tr = useTranslation();
  const router = useRouter();
  const pathname = useBrowserPathname();
  const { params } = useUrlParams();
  const relative = pathSegments("/backups", pathname);
  const bucketId = relative.length && /^\d+$/.test(relative[0]) ? Number(relative[0]) : null;
  const legacyBucket = params.get("bucket");
  useEffect(() => {
    if (!relative.length && legacyBucket) {
      router.replace(`/backups/${legacyBucket}`);
    }
  }, [legacyBucket, relative.length, router]);
  return (
    <>
      <PageHeading
        title={tr("手动快照")}
        description={tr("为存储桶创建加密快照。恢复时，点击右上角的「解密」并选择快照目录。")}
      />
      <BucketWorkspace bucketId={bucketId} bucketHref={(id) => `/backups/${id}`}>
        {(bucket) => <BackupForm bucket={bucket} key={bucket.id} />}
      </BucketWorkspace>
    </>
  );
}
