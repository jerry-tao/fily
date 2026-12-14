"use client";

import { CircleAlert, LoaderCircle } from "lucide-react";
import { createContext, useEffect, useState } from "react";
import { useTranslation } from "@/i18n/provider";

export type RestartTarget = { url: string; id: string };
export const RestartContext = createContext<(target: RestartTarget) => void>(() => {});

export function Reconnect({ target }: { target: RestartTarget }) {
  const tr = useTranslation();
  const [timedOut, setTimedOut] = useState(false);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    const ready = new URL("/api/system/listen/ready", target.url);
    ready.searchParams.set("id", target.id);
    let timer: number;
    const deadline = window.setTimeout(() => {
      controller.abort();
      setTimedOut(true);
    }, 12000);

    async function check() {
      if (signal.aborted) return;
      try {
        const response = await fetch(ready, {
          signal, cache: "no-store", credentials: "omit", redirect: "error", referrerPolicy: "no-referrer",
        });
        if (response.status === 204 && !signal.aborted) {
          window.clearTimeout(deadline);
          window.location.replace(target.url);
          return;
        }
      } catch {
        // The listener may still be switching, or the browser may block the check.
      }
      if (!signal.aborted) timer = window.setTimeout(check, 500);
    }

    timer = window.setTimeout(check, 650);
    return () => {
      controller.abort();
      window.clearTimeout(timer);
      window.clearTimeout(deadline);
    };
  }, [target, attempt]);

  return (
    <main className="auth-screen">
      <section className="panel auth-card reconnect" role="status">
        {timedOut ? <CircleAlert size={26} /> : <LoaderCircle size={26} className="spin" />}
        <h1>{timedOut ? tr("暂时无法确认新地址") : tr("正在连接工作空间")}</h1>
        <p>{timedOut
          ? tr("请尝试打开下方地址，或从运行 Fily 的电脑托盘中打开工作空间。")
          : tr("设置已保存，请稍候。服务就绪后会自动跳转。")}</p>
        <a href={target.url} rel="noreferrer">{target.url}</a>
        {new URL(target.url).hostname !== window.location.hostname && <p>{tr("更换 IP 后可能需要重新登录。")}</p>}
        {timedOut && (
          <button className="btn" onClick={() => { setTimedOut(false); setAttempt(attempt + 1); }}>
            {tr("重试")}
          </button>
        )}
      </section>
    </main>
  );
}
