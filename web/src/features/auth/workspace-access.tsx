"use client";

import { LanguagePicker, useTranslation } from "@/i18n/provider";
import { useQuery } from "@tanstack/react-query";
import { useContext, useState, type FormEvent, type ReactNode } from "react";
import { Shell } from "@/components/layout/shell";
import { Loading, QueryError } from "@/components/workspace";
import { BackupSession } from "@/features/backups/backup-session";
import { ListenFields, readAddress, type ListenAddress } from "@/features/settings/listen-fields";
import { Reconnect, RestartContext, type RestartTarget } from "@/features/settings/reconnect";
import { jsonBody, request } from "@/lib/api-client";

const bundledWorkspace =
  process.env.NEXT_PUBLIC_FILY_STATIC === "1" || process.env.NEXT_PUBLIC_FILY_DESKTOP === "1";

type AuthStatus = {
  needsSetup: boolean;
  setupTokenRequired?: boolean;
  listen?: ListenAddress;
  restart?: RestartTarget;
  account: { id: number; username: string; isAdmin: boolean } | null;
};

export function WorkspaceAccess({ children }: { children: ReactNode }) {
  const [restart, setRestart] = useState<RestartTarget>();
  const status = useQuery({
    enabled: !restart,
    queryKey: ["auth"],
    queryFn: ({ signal }) => request<AuthStatus>("/api/auth/status", { signal }),
    staleTime: 0,
  });
  if (restart) return <Reconnect target={restart} />;
  if (status.isPending) return <main className="auth-screen"><Loading /></main>;
  if (status.isError) {
    return (
      <main className="auth-screen">
        <section className="auth-failure">
          <LanguagePicker />
          <QueryError error={status.error} retry={() => void status.refetch()} />
        </section>
      </main>
    );
  }
  return (
    <RestartContext.Provider value={setRestart}>
      {status.data.account ? (
        <BackupSession>
          <Shell username={status.data.account.username}>{children}</Shell>
        </BackupSession>
      ) : (
        <SignIn key={String(status.data.needsSetup)} status={status.data} refresh={() => void status.refetch()} />
      )}
    </RestartContext.Provider>
  );
}

function SignIn({ status, refresh }: { status: AuthStatus; refresh: () => void }) {
  const reconnect = useContext(RestartContext);
  const setup = status.needsSetup;
  const address = setup ? status.listen : undefined;
  const tr = useTranslation();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const password = String(data.get("password"));
    if (setup && password !== data.get("confirmation")) {
      setError("两次输入的密码不一致");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const listen = address && readAddress(data);
      const setupToken = setup && status.setupTokenRequired ? String(data.get("setupToken") ?? "").trim() : undefined;
      const result = await request<AuthStatus>(setup ? "/api/auth/setup" : "/api/auth/login",
        jsonBody("POST", { username: String(data.get("username")).trim(), password, listen, setupToken }));
      if (bundledWorkspace && result.restart) {
        reconnect(result.restart);
      } else {
        window.location.reload();
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "提交失败，请重试");
      setBusy(false);
      if (setup) refresh();
    }
  }
  return (
    <main className="auth-screen">
      <section className="panel auth-card" aria-labelledby="auth-title">
        <div className="auth-brand"><span className="brand-mark" aria-hidden="true" />Fily<LanguagePicker /></div>
        <h1 id="auth-title">{setup ? tr("创建管理员账户") : tr("登录工作空间")}</h1>
        {setup && <p>{tr("首次使用，请为这个工作空间设置账户名和密码。")}</p>}
        <form className="form" onSubmit={submit}>
          <fieldset disabled={busy}>
            <label>{tr("账户名")}<input name="username" autoComplete="username" required maxLength={128} /></label>
            <label>{tr("密码")}<input name="password" type="password" autoComplete={setup ? "new-password" : "current-password"} required /></label>
            {setup && <label>{tr("确认密码")}<input name="confirmation" type="password" autoComplete="new-password" required /></label>}
            {setup && status.setupTokenRequired && (
              <label>{tr("初始化密钥")}<input name="setupToken" type="password" autoComplete="off" required placeholder={tr("请从服务端日志或 FILY_SETUP_TOKEN 获取")} /></label>
            )}
            {address && <ListenFields address={address} />}
            {error && <p className="error-text" role="alert">{tr.message(error)}</p>}
            <button className="btn primary" type="submit">{busy ? tr("正在提交…") : setup ? tr("创建并登录") : tr("登录")}</button>
          </fieldset>
        </form>
      </section>
    </main>
  );
}
