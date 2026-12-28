"use client";

import { Languages, LoaderCircle } from "lucide-react";
import { usePathname } from "next/navigation";
import { createContext, useContext, useEffect, useSyncExternalStore, type ReactNode } from "react";
import { preferredLocale, translator, type Locale, type Message } from "./translate";

export type { Translator } from "./translate";

const storageKey = "fily:locale";
const desktop = process.env.NEXT_PUBLIC_FILY_DESKTOP === "1";
const translations = { "zh-CN": translator("zh-CN"), en: translator("en") };
const LocaleContext = createContext<Locale>("zh-CN");
let sessionChoice: Locale | undefined;

function readLocale() {
  let saved = null;
  try {
    // Keep the desktop language choice when the user changes ports.
    saved = desktop
      ? document.cookie.match(/(?:^|;\s*)fily_desktop_locale=(zh-CN|en)(?:;|$)/)?.[1] ?? null
      : localStorage.getItem(storageKey);
  } catch {
    // The language picker still works when storage is disabled.
  }
  return sessionChoice ?? preferredLocale(saved, navigator.languages.length ? navigator.languages : [navigator.language]);
}

function subscribe(refresh: () => void) {
  window.addEventListener(storageKey, refresh);
  window.addEventListener(desktop ? "focus" : "storage", refresh);
  window.addEventListener("languagechange", refresh);
  return () => {
    window.removeEventListener(storageKey, refresh);
    window.removeEventListener(desktop ? "focus" : "storage", refresh);
    window.removeEventListener("languagechange", refresh);
  };
}

const titles: Record<string, Message> = {
  "/": "仪表盘",
  "/buckets": "存储桶",
  "/files": "文件浏览",
  "/backups": "手动快照",
  "/decrypt": "解密备份",
  "/photos": "照片",
  "/photos/merges": "合并建议",
  "/media": "媒体库",
  "/media/detail": "媒体库",
  "/media/play": "播放器",
  "/music": "音乐库",
  "/music/player": "播放器",
  "/settings": "设置",
  "/settings/audit": "文件审计日志",
  "/settings/faces": "人脸识别",
  "/settings/keys": "密钥管理",
  "/settings/listen": "监听地址",
  "/settings/media": "媒体来源",
  "/settings/music": "音乐来源",
  "/settings/proxy": "网络代理",
  "/settings/schedules": "任务调度",
  "/settings/scraper": "影视刮削",
  "/settings/sources": "照片来源",
};

function titleForPath(path: string): Message {
  if (titles[path]) return titles[path];
  if (path.startsWith("/media/play")) return "播放器";
  if (path.startsWith("/media")) return "媒体库";
  if (path === "/music/player" || path.startsWith("/music/player/")) return "播放器";
  if (path.startsWith("/music")) return "音乐库";
  if (path.startsWith("/files")) return "文件浏览";
  if (path.startsWith("/backups")) return "手动快照";
  if (path.startsWith("/photos")) return "照片";
  if (path.startsWith("/buckets")) return "存储桶";
  return "存储工作空间";
}

function changeLocale(next: Locale) {
  sessionChoice = undefined;
  try {
    if (desktop) {
      document.cookie = `fily_desktop_locale=${next}; Path=/; Max-Age=31536000; SameSite=Strict`;
    } else {
      localStorage.setItem(storageKey, next);
    }
    if (readLocale() !== next) sessionChoice = next;
  } catch {
    sessionChoice = next;
  }
  window.dispatchEvent(new Event(storageKey));
}

export function LanguageProvider({ children }: { children: ReactNode }) {
  const locale = useSyncExternalStore(subscribe, readLocale, () => null);
  const path = usePathname().replace(/\/$/, "") || "/";

  useEffect(() => {
    if (locale) document.documentElement.lang = locale;
  }, [locale]);

  if (!locale) {
    return <main className="auth-screen"><title>Fily</title><LoaderCircle className="spin" aria-hidden /></main>;
  }
  const tr = translations[locale];
  return (
    <LocaleContext.Provider value={locale}>
      <title>{tr(titleForPath(path)) + " · Fily"}</title>
      <meta name="description" content={tr("Fily 文件与备份管理")} />
      {children}
    </LocaleContext.Provider>
  );
}

export function useTranslation() {
  return translations[useContext(LocaleContext)];
}

export function LanguagePicker() {
  const tr = useTranslation();
  return (
    <label className="language-picker" title={tr("语言")}>
      <Languages size={16} aria-hidden />
      <select aria-label={tr("语言")} value={tr.locale} onChange={(event) => changeLocale(event.target.value as Locale)}>
        <option lang="zh-CN" value="zh-CN">简体中文</option>
        <option lang="en" value="en">English</option>
      </select>
    </label>
  );
}
