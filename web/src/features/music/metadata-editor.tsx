"use client";

import { useTranslation } from "@/i18n/provider";
import { useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import {
  applyMetadata,
  trackTitle,
  libraryQuery,
  previewMetadata,
  tagLabels,
  useCollection,
  type Changes,
  type EditResult,
  type Preview,
  type TagKey,
  type Track,
} from "./api";

type Props = {
  items: Track[];
  album: boolean;
  songs: Track[];
  close: (message?: string | number) => void;
};
const keys = Object.keys(tagLabels) as TagKey[];

export function MetadataEditor({ items, album, songs, close }: Props) {
  const tr = useTranslation();
  const client = useQueryClient();
  const label = (v?: string | null) => v || tr("未填写");
  const coll = useCollection();
  const [personal, setPersonal] = useState(false);
  const [group, setGroup] = useState<string>();
  const [coverId, setCoverId] = useState<number>();
  const [draft, setDraft] = useState<Changes>({});
  const [excluded, setExcluded] = useState<string[]>([]);
  const [results, setResults] = useState<Record<string, EditResult>>({});
  const [choices, setChoices] = useState<Record<string, "mine" | "disk">>({});
  const [confirmSave, setConfirmSave] = useState(false);
  const ids = [...new Map(items.map((t) => [t.fileId, t.id])).values()];
  const acknowledged = coll.data.metadataWriteAcknowledged === true;
  const preview = useQuery({
    queryKey: ["metadata-preview", album, ids],
    enabled: acknowledged && !personal,
    queryFn: ({ signal }) => previewMetadata(ids, album, signal),
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  });
  const save = useMutation({ mutationFn: applyMetadata, retry: false });
  const busy = save.isPending || coll.busy || preview.isRefetching;
  const all = preview.data || [];
  const editable = all.filter((p) => p.values);
  const fields = keys.filter((k) =>
    editable.some((p) => p.values?.[k] !== undefined),
  );
  const common = (k: TagKey) => new Set(editable.map((p) => p.values?.[k]));
  const legacy =
    items.length === 1 ? coll.data.edits?.[items[0].id] : undefined;
  const completed = Object.values(results).filter((r) => r.tracks).length;
  const fileName = (p: Preview) =>
    p.path || items.find((t) => t.id === p.trackId)?.path;
  function diff(p: Preview) {
    const changes: Changes = {};
    const result = results[p.trackId];
    if (!p.values || result?.tracks) return changes;
    for (const k of fields) {
      const v = draft[k];
      if (
        v === undefined ||
        p.values[k] === undefined ||
        p.values[k] === (v ?? "")
      )
        continue;
      if (result?.conflicts?.includes(k) && choices[p.trackId + k] !== "mine")
        continue;
      changes[k] = v;
    }
    return changes;
  }
  const pending = editable.filter(
    (p) => !excluded.includes(p.trackId) && !results[p.trackId]?.tracks,
  );
  const unresolved = pending.some((p) =>
    results[p.trackId]?.conflicts?.some(
      (k) => draft[k] !== undefined && !choices[p.trackId + k],
    ),
  );
  const patches = pending
    .map((p) => ({
      trackId: p.trackId,
      base: results[p.trackId]?.current?.base || p.base,
      changes: diff(p),
    }))
    .filter((x) => Object.keys(x.changes).length > 0);
  const affected = patches.reduce(
    (n, x) => n + (all.find((p) => p.trackId === x.trackId)?.affected || 1),
    0,
  );
  const invalid = fields.some((k) => {
    const v = draft[k];
    return (
      typeof v === "string" &&
      !v.trim() &&
      [...common(k)].some((value) => !!value)
    );
  });
  const keepDisk =
    !unresolved &&
    !patches.length &&
    pending.some((p) =>
      results[p.trackId]?.conflicts?.some(
        (k) => choices[p.trackId + k] === "disk",
      ),
    );
  const deleting = patches.some((p) =>
    Object.values(p.changes).some((v) => v === null),
  );
  function update(k: TagKey, value?: string | null) {
    setDraft((old) => ({ ...old, [k]: value }));
    setConfirmSave(false);
    setChoices((old) =>
      Object.fromEntries(Object.entries(old).filter(([id]) => !id.endsWith(k))),
    );
  }
  async function write(writeSource: boolean) {
    if (!patches.length || invalid || busy || unresolved) return;
    setConfirmSave(false);
    try {
      const payload = writeSource
        ? patches.map((p) => ({ ...p, writeSource: true }))
        : patches;
      const response = await save.mutateAsync(payload);
      setResults((old) => ({
        ...old,
        ...Object.fromEntries(response.map((r) => [r.trackId, r])),
      }));
      setChoices({});
      const tracks = new Map(
        response.flatMap((r) => r.tracks ?? []).map((t) => [t.id, t]),
      );
      if (tracks.size) {
        await client.cancelQueries({ queryKey: libraryQuery.queryKey });
        client.setQueryData(
          libraryQuery.queryKey,
          (old) =>
            old && {
              ...old,
              tracks: old.tracks.map((t) => tracks.get(t.id) ?? t),
            },
        );
        // Retire old per-account text only for fields explicitly written.
        if ([...tracks.keys()].some((id) => coll.data.edits?.[id])) {
          coll.save((c) => {
            const edits = { ...c.edits };
            for (const r of response) {
              const patch = patches.find((x) => x.trackId === r.trackId);
              for (const t of r.tracks ?? []) {
                if (!edits[t.id] || (!album && t.id !== r.trackId)) continue;
                const next = { ...edits[t.id] };
                for (const k of keys)
                  if (patch?.changes[k] !== undefined) delete next[k];
                edits[t.id] = next;
              }
            }
            return { ...c, edits };
          });
        }
      }
      void client.invalidateQueries({ queryKey: libraryQuery.queryKey });
      if (response.every((r) => r.tracks) && response.length === patches.length)
        close(completed + response.length);
    } catch {
      /* The mutation retains the error and the draft. */
    }
  }

  return (
    <Dialog
      title={personal ? tr("个人显示偏好") : album ? tr("整理专辑") : tr("整理曲目")}
      busy={busy}
      className="metadata-dialog"
      close={() =>
        close(completed || undefined)
      }
    >
      <div className="metadata-tabs">
        <button
          type="button"
          disabled={busy}
          aria-pressed={!personal}
          onClick={() => setPersonal(false)}
        >
          {tr("文件标签")}
        </button>
        <button
          type="button"
          disabled={busy}
          aria-pressed={personal}
          onClick={() => setPersonal(true)}
        >
          {tr("个人显示")}
        </button>
      </div>
      {personal ? (
        <div className="form">
          <p>{tr("仅影响你的分组和封面显示。文件标签保持原样。")}</p>
          <label>
            {tr("专辑归属")}
            <select
              value={group ?? "keep"}
              onChange={(e) =>
                setGroup(e.target.value === "keep" ? undefined : e.target.value)
              }
            >
              <option value="keep">{tr("保持当前分组")}</option>
              <option value="">{tr("恢复文件分组")}</option>
              {[...new Map(songs.map((t) => [t.group, t])).values()].map(
                (t) => (
                  <option key={t.group} value={t.group}>
                    {t.album || tr("未归档专辑")} · {t.albumArtist || t.bucket}
                  </option>
                ),
              )}
              <option value={"manual:" + items[0].id}>{tr("拆分为独立专辑")}</option>
            </select>
          </label>
          <label>
            {tr("封面")}
            <select
              value={coverId ?? ""}
              onChange={(e) =>
                setCoverId(e.target.value ? Number(e.target.value) : undefined)
              }
            >
              <option value="">{tr("保持当前封面")}</option>
              <option value="0">{tr("恢复文件封面")}</option>
              {[
                ...new Map(
                  songs.filter((t) => t.cover).map((t) => [t.fileId, t]),
                ).values(),
              ].map((t) => (
                <option key={t.fileId} value={t.fileId}>
                  {t.album} · {trackTitle(t, tr)}
                </option>
              ))}
            </select>
          </label>
          {coll.error && (
            <p role="alert" className="error-text">
              {tr.message(coll.error.message)}
            </p>
          )}
          <button
            className="btn primary"
            disabled={busy || (group === undefined && coverId === undefined)}
            onClick={() =>
              coll.save(
                (c) => {
                  const edits = { ...c.edits };
                  for (const t of items)
                    edits[t.id] = {
                      ...edits[t.id],
                      ...(group !== undefined
                        ? { group: group || undefined }
                        : {}),
                      ...(coverId !== undefined
                        ? { coverId: coverId || undefined }
                        : {}),
                    };
                  return { ...c, edits };
                },
                { onSuccess: () => close("已保存个人显示偏好。") },
              )
            }
          >
            {tr("保存个人偏好")}
          </button>
        </div>
      ) : coll.loading ? (
        <Loading />
      ) : !acknowledged ? (
        <div className="form">
          <div className="metadata-notice" role="note">
            <strong>{tr("保存标签会写入同目录的 album.nfo 文件")}</strong>
            <p>
              {tr("默认会将改动写入同目录共用的 album.nfo 文件（不存在时自动新建），读取顺序为 NFO 优先于原文件标签。保存时可选择是否同步修改原音频或 CUE 文件。")}
            </p>
            <small>{tr("继续编辑不会写入文件。「个人显示」仅对你生效。")}</small>
          </div>
          {coll.error && (
            <p className="error-text" role="alert">
              {tr.message(coll.error.message)}
            </p>
          )}
          <div className="actions">
            <button className="btn" disabled={busy} onClick={() => close()}>
              {tr("取消")}
            </button>
            <button
              className="btn primary"
              disabled={busy}
              onClick={() =>
                coll.save((c) => ({ ...c, metadataWriteAcknowledged: true }))
              }
            >
              {tr("我已了解，继续编辑")}
            </button>
          </div>
        </div>
      ) : preview.isPending ? (
        <Loading />
      ) : preview.isError ? (
        <QueryError error={preview.error} retry={preview.refetch} />
      ) : (
        <div className="form">
          <div>
            <strong>{album ? tr("{0} 首曲目", items.length) : trackTitle(items[0], tr)}</strong>
            <small>
              {!album && all[0] && fileName(all[0]) + " · "}{tr("文件修改对所有人可见")}
            </small>
            {all.some((p) => p.cue) && (
              <small>
                {album
                  ? tr("CUE 的全局修改会影响整张碟，包括继承歌手的分轨。")
                  : tr("仅写入当前分轨的 NFO 信息。共享信息请从「整理专辑」修改。")}
              </small>
            )}
            {album && (
              <small>
                {tr("未修改的字段会保留各自原值。更改专辑名或专辑艺术家可能改变分组。")}
              </small>
            )}
          </div>
          {fields.map((k) => {
            const initial = editable[0]?.values?.[k] ?? "";
            const mixed = common(k).size > 1;
            const rawFallback = editable[0]?.fallback?.[k];
            const fallback = k === "title" && editable[0]?.cue && rawFallback
              ? tr.message(rawFallback)
              : rawFallback;
            const old = legacy?.[k];
            const value =
              draft[k] === undefined
                ? mixed
                  ? ""
                  : initial
                : (draft[k] ?? "");
            return (
              <div key={k} className="metadata-field">
                <label htmlFor={"tag-" + k}>{tr(tagLabels[k])}</label>
                <div>
                  {draft[k] !== undefined && (
                    <button disabled={busy} onClick={() => update(k)}>
                      {tr("撤销")}
                    </button>
                  )}
                  {(initial || mixed) && draft[k] !== null && (
                    <button disabled={busy} onClick={() => update(k, null)}>
                      {tr("删除标签")}
                    </button>
                  )}
                </div>
                <input
                  id={"tag-" + k}
                  disabled={busy || draft[k] === null}
                  value={value}
                  maxLength={1024}
                  placeholder={
                    draft[k] === null
                      ? tr("将删除此标签")
                      : mixed
                        ? tr("多个值，默认保留")
                        : fallback
                          ? tr("默认显示 ") + fallback
                          : tr("未填写")
                  }
                  onChange={(e) => update(k, e.target.value)}
                />
                {draft[k] !== undefined && (
                  <small>
                    {mixed ? tr("原值各不相同") : tr("原值 ") + label(initial)}
                    {draft[k] === null && fallback
                      ? tr(" · 删除后显示 ") + fallback
                      : ""}
                  </small>
                )}
                {old !== undefined && old !== initial && (
                  <small>
                    {tr("旧版整理值　")}{label(old)}{" "}
                    <button
                      disabled={busy}
                      onClick={() => update(k, old || null)}
                    >
                      {tr("采用旧值")}
                    </button>
                  </small>
                )}
              </div>
            );
          })}
          {legacy && keys.some((k) => legacy[k] !== undefined) && (
            <details>
              <summary>{tr("处理旧版整理记录")}</summary>
              <small>
                {tr("确认不再需要后，可移除这首歌的旧版文字记录。磁盘文件和个人显示偏好不变。")}
              </small>
              <button
                className="btn"
                disabled={busy}
                onClick={() =>
                  coll.save((c) => {
                    const edits = { ...c.edits },
                      id = items[0].id;
                    const prev = { ...edits[id] };
                    for (const k of keys) delete prev[k];
                    edits[id] = prev;
                    return { ...c, edits };
                  })
                }
              >
                {tr("移除旧版文字记录")}
              </button>
            </details>
          )}
          {(album ||
            all.some((p) => p.error) ||
            Object.keys(results).length > 0) && (
            <div className="metadata-files">
              {all.map((p) => {
                const result = results[p.trackId];
                const failed = p.error || result?.error;
                const changes = diff(p);
                const selected = !excluded.includes(p.trackId);
                return (
                  <div key={p.trackId}>
                    <label>
                      <input
                        type="checkbox"
                        checked={!!p.base && selected}
                        disabled={
                          busy || !!p.error || !!result?.tracks || !album
                        }
                        onChange={() =>
                          setExcluded((old) =>
                            selected
                              ? [...old, p.trackId]
                              : old.filter((x) => x !== p.trackId),
                          )
                        }
                      />{" "}
                      {fileName(p)}
                      {result?.tracks
                        ? tr(" · 已同步")
                        : p.cue
                          ? tr(" · CUE · {0} 首", p.affected ?? 1)
                          : ""}
                    </label>
                    {failed && (
                      <small role="alert" className="error-text">
                        {tr.message(failed)}
                      </small>
                    )}
                    {selected &&
                      keys
                        .filter((k) => changes[k] !== undefined)
                        .map((k) => (
                          <small key={k}>
                            {tr(tagLabels[k])}　
                            {label((result?.current ?? p).values?.[k])} →{" "}
                            {changes[k] ?? tr("删除")}
                          </small>
                        ))}
                    {selected &&
                      result?.conflicts
                        ?.filter((k) => draft[k] !== undefined)
                        .map((k) => (
                          <div className="metadata-conflict" key={k}>
                            <strong>{tr("{0}发生冲突", tr(tagLabels[k]))}</strong>
                            <small>{tr("打开时　")}{label(p.values?.[k])}</small>
                            <small>
                              {tr("磁盘当前值　")}{label(result.current?.values?.[k])}
                            </small>
                            <small>{tr("我的修改　")}{draft[k] ?? tr("删除")}</small>
                            <div className="inline-actions">
                              <button
                                disabled={busy}
                                className="btn"
                                aria-pressed={choices[p.trackId + k] === "disk"}
                                onClick={() =>
                                  setChoices((old) => ({
                                    ...old,
                                    [p.trackId + k]: "disk",
                                  }))
                                }
                              >
                                {tr("保留磁盘值")}
                              </button>
                              <button
                                disabled={busy}
                                className="btn"
                                aria-pressed={choices[p.trackId + k] === "mine"}
                                onClick={() =>
                                  setChoices((old) => ({
                                    ...old,
                                    [p.trackId + k]: "mine",
                                  }))
                                }
                              >
                                {tr("使用我的修改")}
                              </button>
                            </div>
                          </div>
                        ))}
                  </div>
                );
              })}
            </div>
          )}
          {invalid && (
            <small className="error-text">
              {tr("要清空字段，请选择「删除标签」。")}
            </small>
          )}
          {(all.some((p) => p.error) ||
            Object.values(results).some((r) => r.error && !r.conflicts)) && (
            <button
              className="btn"
              disabled={busy || preview.isFetching}
              onClick={async () => {
                const latest = await preview.refetch();
                if (latest.isSuccess) {
                  setResults((old) =>
                    Object.fromEntries(
                      Object.entries(old).filter(([, r]) => r.tracks),
                    ),
                  );
                  setChoices({});
                }
              }}
            >
              {tr("重新读取磁盘，保留草稿")}
            </button>
          )}
          {save.error && (
            <p className="error-text" role="alert">
              {tr.message(save.error.message)}
            </p>
          )}
          {confirmSave && patches.length > 0 && !busy ? (
            <div className="metadata-notice" role="note">
              <strong>{tr("是否同步修改源文件？")}</strong>
              <p>
                {tr("默认仅保存到同目录的 album.nfo 文件（不存在时自动新建），不修改原音频或 CUE 文件。如需同步写回源文件，请点击「同时修改源文件」。")}
              </p>
              <div className="inline-actions">
                <button
                  type="button"
                  className="btn"
                  onClick={() => setConfirmSave(false)}
                >
                  {tr("取消")}
                </button>
                <button
                  type="button"
                  className="btn"
                  onClick={() => write(true)}
                >
                  {tr("同时修改源文件")}
                </button>
                <button
                  type="button"
                  className="btn primary"
                  onClick={() => write(false)}
                >
                  {tr("仅保存 NFO")}
                </button>
              </div>
            </div>
          ) : (
            <div className="metadata-footer">
              <small role="status">
                {busy
                  ? tr("正在保存…")
                  : unresolved
                    ? tr("请先处理冲突")
                    : patches.length
                      ? tr("{0} 个文件 · {1} 首曲目", patches.length, affected)
                      : tr("没有待写入的改动")}
              </small>
              <button
                className="btn primary"
                disabled={
                  busy || invalid || unresolved || (!patches.length && !keepDisk)
                }
                onClick={
                  keepDisk
                    ? () => close("已保留磁盘上的修改。")
                    : () => setConfirmSave(true)
                }
              >
                {keepDisk
                  ? tr("完成")
                  : deleting
                    ? tr("确认删除并写入")
                    : album
                      ? tr("确认写入文件")
                      : tr("写入文件")}
              </button>
            </div>
          )}
        </div>
      )}
    </Dialog>
  );
}
