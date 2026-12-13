"use client";

import { useTranslation } from "@/i18n/provider";
import { useState } from "react";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import { usePeopleAction, usePeopleStatus, type PeopleStatus } from "@/features/photos/people-api";
import { jsonBody } from "@/lib/api-client";

function Controls({ s }: { s: PeopleStatus }) {
  const tr = useTranslation();
  const action = usePeopleAction();
  const [input, setInput] = useState(String(s.threshold));
  const save = (enabled: boolean, threshold: number) =>
    action.mutate({
      path: "/settings",
      init: jsonBody("PUT", { enabled, threshold }),
    });
  return (
    <section className="panel people-controls">
      <div className="people-row">
        <strong>{s.running ? tr("正在识别") : s.enabled ? tr("后台识别已启用") : tr("后台识别已暂停")}</strong>
        <button
          className="btn"
          disabled={action.isPending || (!s.enabled && !s.available)}
          onClick={() => save(!s.enabled, s.threshold)}
        >
          {s.enabled ? tr("暂停识别") : tr("启用识别")}
        </button>
      </div>
      <form
        className="people-row"
        onSubmit={(e) => {
          e.preventDefault();
          save(s.enabled, Number(input));
        }}
      >
        <label>
          {tr("同一人至少出现于")}{" "}
          <input
            type="number"
            min="1"
            step="1"
            required
            value={input}
            onChange={(e) => setInput(e.target.value)}
          />{" "}
          {tr("张不同照片时提醒")}
        </label>
        <button className="btn" disabled={action.isPending || Number(input) === s.threshold}>
          {tr("保存")}
        </button>
      </form>
      <p>
        {tr("待扫描 {0} · 已完成 {1} · 失败 {2}", s.pending, s.done, s.failed)}
      </p>
      {s.failed > 0 && (
        <div className="people-row">
          <span>{tr.message(s.lastError)}</span>
          <button
            className="btn"
            disabled={action.isPending}
            onClick={() => action.mutate({ path: "/retry", init: { method: "POST" } })}
          >
            {tr("重试失败照片")}
          </button>
        </div>
      )}
      {s.issue && <p role="status">{tr.message(s.issue)}</p>}
      {action.isPending && <p role="status">{tr("正在处理…")}</p>}
      {action.error && <p role="alert">{tr.message(action.error.message)}</p>}
    </section>
  );
}

export function FaceSettings() {
  const tr = useTranslation();
  const status = usePeopleStatus();
  return (
    <>
      <PageHeading
        title={tr("人脸识别")}
        description={tr("识别所选照片来源中的人物，达到提醒张数后可在照片页命名。")}
      />
      {status.isPending ? (
        <Loading />
      ) : status.isError ? (
        <QueryError error={status.error} retry={status.refetch} />
      ) : (
        <Controls key={status.data.threshold} s={status.data} />
      )}
    </>
  );
}
