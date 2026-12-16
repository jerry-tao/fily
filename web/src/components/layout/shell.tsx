"use client";

import { LanguagePicker, useTranslation } from "@/i18n/provider";
import {
  Activity,
  Boxes,
  ChevronRight,
  Database,
  FolderOpen,
  Film,
  HardDrive,
  Images,
  Music2,
  LayoutDashboard,
  LockKeyholeOpen,
  LogOut,
  PanelLeft,
  Settings,
  X,
} from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { bucketsQuery } from "@/features/buckets/api";
import { settingsMenu } from "@/features/settings/menu";
import { fetchResponse, jsonBody } from "@/lib/api-client";
import { SystemInfoDialog } from "./system-info";

import { FileSearchButton } from "@/features/files/file-search";
import { FileTransferBar } from "@/features/files/file-transfers";
import { MusicProvider } from "@/features/music/player";
import { MiniPlayer } from "@/features/music/listening-room";
import "@/features/music/music.css";

const navigation = [
  { href: "/", name: "仪表盘", icon: LayoutDashboard },
  { href: "/buckets", name: "存储桶", icon: Database },
  { href: "/files", name: "文件浏览", icon: FolderOpen },
  { href: "/photos", name: "照片", icon: Images },
  { href: "/media", name: "媒体", icon: Film },
  { href: "/music", name: "音乐", icon: Music2 },
  { href: "/settings", name: "设置", icon: Settings },
] as const;

const commit = process.env.FILY_BUILD_COMMIT!;
const version = process.env.FILY_BUILD_VERSION || commit.slice(0, 8);

export function Shell({ username, children }: { username: string; children: ReactNode }) {
  const tr = useTranslation();
  const pathname = usePathname().replace(/\/$/, "") || "/";
  const [open, setOpen] = useState(false);
  const [showSystemInfo, setShowSystemInfo] = useState(false);
  const buckets = useQuery(bucketsQuery);
  const logout = useMutation({
    mutationFn: () => fetchResponse("/api/auth/logout", jsonBody("POST", {})),
    onSuccess: () => window.location.reload(),
  });
  const manualBackup = pathname === "/backups";
  const decrypt = pathname === "/decrypt";
  const current = navigation.find(
    ({ href }) =>
      href === pathname || pathname.startsWith(href + "/") || (manualBackup && href === "/buckets"),
  );
  const section = settingsMenu.find(({ href }) => href === pathname);
  return (
    <div className="shell">
      {open && <button className="scrim" aria-label={tr("收起导航")} onClick={() => setOpen(false)} />}
      <aside className={open ? "sidebar shown" : "sidebar"}>
        <Link className="brand" href="/" onClick={() => setOpen(false)}>
          <span className="brand-mark" aria-hidden="true" />
          Fily
        </Link>
        <button
          className="mobile-close icon-btn"
          aria-label={tr("关闭导航")}
          onClick={() => setOpen(false)}
        >
          <X size={18} />
        </button>
        <nav aria-label={tr("主导航")}>
          {navigation.map(({ href, name, icon: Icon }) => (
            <Link
              href={href}
              key={href}
              aria-current={
                pathname === href ? "page" : current?.href === href ? "location" : undefined
              }
              className={current?.href === href ? "nav-link active" : "nav-link"}
              onClick={() => setOpen(false)}
            >
              <Icon size={18} />
              <span>{tr(name)}</span>
              {current?.href === href && <ChevronRight className="nav-chevron" size={15} />}
            </Link>
          ))}
        </nav>
        <div className="connection">
          <div className="service-summary">
            <HardDrive size={18} />
            <div>
              <strong>{tr("Fily 服务")}</strong>
              <span>
                <i className={buckets.isSuccess ? "dot online" : "dot"} />
                {buckets.isPending ? tr("正在连接") : buckets.isError ? tr("连接异常") : tr("已连接")}
                <code title={commit} aria-label={tr("Fily 版本 {0}", version)}>{version}</code>
              </span>
            </div>
          </div>
          <button className="nav-link" aria-haspopup="dialog" onClick={() => setShowSystemInfo(true)}>
            <Activity size={18} />
            {tr("系统信息")}
          </button>
        </div>
      </aside>
      {showSystemInfo && <SystemInfoDialog close={() => setShowSystemInfo(false)} />}
      <div className="main-column">
        <MusicProvider>
          <header className="topbar">
            <button
              className="mobile-menu icon-btn"
              aria-label={tr("打开导航")}
              onClick={() => setOpen(true)}
            >
              <PanelLeft size={19} />
            </button>
            <Boxes size={16} />
            <span>{tr("工作空间")}</span>
            <ChevronRight size={13} />
            {manualBackup ? (
              <>
                <Link href="/buckets">{tr("存储桶")}</Link>
                <ChevronRight size={13} />
                <b>{tr("手动快照")}</b>
              </>
            ) : section ? (
              <>
                <Link href="/settings">{tr("设置")}</Link>
                <ChevronRight size={13} />
                <b>{tr(section.name)}</b>
              </>
            ) : (
              <b>{decrypt ? tr("解密备份") : current && tr(current.name)}</b>
            )}
            <FileSearchButton />
            <div className="account-actions">
              <LanguagePicker />
              <Link href="/decrypt" className="decrypt-link" aria-current={decrypt ? "page" : undefined}>
                <LockKeyholeOpen size={15} />
                {tr("解密")}
              </Link>
              <span title={username}>{username}</span>
              <button className="icon-btn" title={tr("退出登录")} aria-label={tr("退出登录")} disabled={logout.isPending} onClick={() => logout.mutate()}>
                <LogOut size={17} />
              </button>
            </div>
          </header>
          {logout.isError && <p className="error-box" role="alert">{tr.message(logout.error.message)}</p>}
          <main>{children}</main>
          <div className="workspace-dock">
            <FileTransferBar />
            <MiniPlayer />
          </div>
        </MusicProvider>
      </div>
    </div>
  );
}
