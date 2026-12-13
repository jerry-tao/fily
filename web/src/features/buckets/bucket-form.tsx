"use client";

import { useTranslation } from "@/i18n/provider";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ExternalLink, LockKeyhole, Plus, Trash2 } from "lucide-react";
import Link from "next/link";
import { useRef, useState, type FormEvent } from "react";
import { Dialog, QueryError } from "@/components/workspace";
import { syncKeyQuery } from "@/features/settings/sync-key-api";
import { RequestError } from "@/lib/api-client";
import { bucketsQuery, saveBucket, type BackupTarget, type Bucket, type BucketFields } from "./api";
import { DirectoryField, DirectoryPicker } from "./directory-picker";

export function BucketForm({ bucket, close }: { bucket?: Bucket; close: () => void }) {
  const tr = useTranslation();
  const client = useQueryClient();
  const [rows, setRows] = useState(() =>
    (bucket?.backups ?? []).map((target, id) => ({ id, target })),
  );
  const [location, setLocation] = useState(bucket?.location ?? "");
  const [picker, setPicker] = useState<"source" | number | null>(null);
  const targetIndex = rows.findIndex((row) => row.id === picker);
  const nextId = useRef(rows.length);
  const needsKey = rows.some(({ target }) => target.encrypted);
  const key = useQuery({
    ...syncKeyQuery,
    enabled: needsKey,
    refetchInterval: (query) => (query.state.data?.fingerprint === "" ? 3000 : false),
  });
  const changesModeInPlace = rows.some(({ target }) =>
    bucket?.backups?.some(
      (existing) =>
        existing.location === target.location && existing.encrypted !== target.encrypted,
    ),
  );
  const canSave =
    !!location &&
    rows.every(({ target }) => !!target.location) &&
    !changesModeInPlace &&
    (!needsKey || (key.isSuccess && !!key.data.fingerprint));
  const save = useMutation({
    mutationFn: ({ fields, confirmation }: { fields: BucketFields; confirmation?: string }) =>
      saveBucket(fields, bucket, confirmation),
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: bucketsQuery.queryKey }),
        client.invalidateQueries({ queryKey: syncKeyQuery.queryKey }),
      ]);
      close();
    },
    onError: () => {
      if (needsKey) void key.refetch();
    },
  });
  const token = save.error instanceof RequestError ? save.error.details.markerConfirmation : null;
  const pendingConfirmation = typeof token === "string" && save.variables && save.error
    ? { token, fields: save.variables.fields, message: save.error.message }
    : null;

  function update(id: number, fields: Partial<BackupTarget>) {
    setRows((previous) =>
      previous.map((row) => (row.id === id ? { id, target: { ...row.target, ...fields } } : row)),
    );
  }
  function add() {
    const id = nextId.current++;
    setRows((previous) => [
      ...previous,
      {
        id,
        target: { location: "", encrypted: false, compressed: false, version: 0 },
      },
    ]);
  }
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!canSave || save.isPending) return;
    const form = event.currentTarget;
    const input = form.elements.namedItem("name") as HTMLInputElement;
    const name = input.value.trim();
    if (!name || name === "." || name === ".." || /[/\\:*?"<>|]/.test(name)) {
      input.setCustomValidity(tr("请输入有效的目录名称"));
      input.reportValidity();
      return;
    }
    const data = new FormData(form);
    const fields = {
      name,
      location,
      description: String(data.get("description")).trim(),
      backups: rows.map(({ target }) => target),
    };
    save.mutate({ fields });
  }

  return (
    <>
      <Dialog
        title={bucket ? tr("编辑存储桶") : tr("新建存储桶")}
        className="bucket-form-dialog"
        busy={save.isPending}
        close={close}
      >
        <form onSubmit={submit} className="form">
          <fieldset disabled={save.isPending}>
            <label>
              {tr("名称")}
              <input
                name="name"
                required
                autoFocus
                defaultValue={bucket?.name}
                placeholder={tr("例如：项目文档")}
                onInput={(e) => e.currentTarget.setCustomValidity("")}
              />
            </label>
            <div>
              <DirectoryField
                label={tr("服务器目录")}
                value={location}
                browse={() => setPicker("source")}
              />
              {bucket && location !== bucket.location && (
                <small role="status">
                  {tr("新目录的 .fily-bucket-id 须与此桶匹配，索引和同步才会继续。")}
                  {rows.length > 0 &&
                    tr("备份将与新目录同步，只在旧目录中存在的文件可能从备份中移除。")}
                </small>
              )}
            </div>
            <label>
              {tr("描述 ")}<span className="optional">{tr("（选填）")}</span>
              <textarea name="description" rows={2} defaultValue={bucket?.description} />
            </label>
            <section aria-label={tr("备份")} className="bucket-backups">
              <div className="bucket-backups-heading">
                <h3>{tr("备份")}</h3>
                <button type="button" className="btn" onClick={add}>
                  <Plus size={15} />
                  {tr("添加备份地址")}
                </button>
              </div>
              {rows.length === 0 ? (
                <p>{tr("尚未配置备份地址。")}</p>
              ) : (
                <>
                  <p>{tr("保存后自动同步到以下目录。每个地址可单独启用加密。")}</p>
                  {rows.map(({ id, target }, index) => (
                    <div key={id} className="backup-target">
                      <DirectoryField
                        label={tr("备份地址 {0}", index + 1)}
                        value={target.location}
                        browse={() => setPicker(id)}
                      />
                      <label className="backup-encryption">
                        <input
                          type="checkbox"
                          checked={target.encrypted}
                          aria-label={tr("加密备份地址 {0}", index + 1)}
                          onChange={(e) => update(id, { encrypted: e.target.checked })}
                        />
                        {tr("加密")}
                      </label>
                      <button
                        type="button"
                        className="icon-btn"
                        aria-label={tr("移除备份地址 {0}", index + 1)}
                        title={tr("移除备份地址")}
                        onClick={() =>
                          setRows((previous) => previous.filter((row) => row.id !== id))
                        }
                      >
                        <Trash2 size={16} />
                      </button>
                    </div>
                  ))}
                </>
              )}
              {changesModeInPlace && (
                <p className="error-text" role="alert">
                  {tr("更改加密方式时，请选择新的备份地址。原目录中的备份会保留。")}
                </p>
              )}
              {needsKey &&
                (key.isError ? (
                  <QueryError error={key.error} retry={key.refetch} />
                ) : (
                  <div
                    role="status"
                    className={`backup-key-status${key.isSuccess && !key.data.fingerprint ? " missing" : ""}`}
                  >
                    <LockKeyhole size={16} />
                    <div>
                      {key.isPending ? (
                        tr("正在检查全局密钥…")
                      ) : key.data.fingerprint ? (
                        tr("加密备份将使用全局 Sync.key。")
                      ) : (
                        <>
                          {tr("尚未配置全局密钥。")}
                          <Link target="_blank" rel="noopener noreferrer" href="/settings/keys">
                            {tr("前往密钥管理新建或导入 ")}<ExternalLink size={12} />
                          </Link>
                          <small>{tr("密钥管理将在新标签页打开，配置后回到这里即可继续。")}</small>
                        </>
                      )}
                    </div>
                  </div>
                ))}
            </section>
          </fieldset>
          {save.error && !pendingConfirmation && (
            <p role="alert" className="error-text">
              {tr.message(save.error.message)}
            </p>
          )}
          <div className="actions">
            <button className="btn" type="button" disabled={save.isPending} onClick={close}>
              {tr("取消")}
            </button>
            <button className="btn primary" disabled={save.isPending || !canSave}>
              {save.isPending ? tr("保存中…") : tr("保存存储桶")}
            </button>
          </div>
        </form>
      </Dialog>
      {pendingConfirmation && (
        <Dialog title={tr("确认重新添加存储桶")} close={() => save.reset()} busy={false}>
          <p>{pendingConfirmation.fields.location}</p>
          <p>{tr.message(pendingConfirmation.message)}</p>
          <div className="actions">
            <button type="button" className="btn" onClick={() => save.reset()}>{tr("返回")}</button>
            <button type="button" className="btn primary" onClick={() => save.mutate({
              fields: pendingConfirmation.fields,
              confirmation: pendingConfirmation.token,
            })}>
              {tr("确认重新添加")}
            </button>
          </div>
        </Dialog>
      )}
      {picker !== null && (
        <DirectoryPicker
          label={picker === "source" ? tr("服务器目录") : tr("备份地址 {0}", targetIndex + 1)}
          initialPath={picker === "source" ? location : rows[targetIndex].target.location}
          allowNewPath={picker !== "source" || !bucket}
          close={() => setPicker(null)}
          select={(path) => {
            if (picker === "source") {
              setLocation(path);
              save.reset();
            } else update(picker, { location: path });
            setPicker(null);
          }}
        />
      )}
    </>
  );
}
