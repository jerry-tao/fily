"use client";

import { useTranslation } from "@/i18n/provider";
import {
  ArrowRight,
  BookOpen,
  CheckCircle2,
  Database,
  Film,
  FolderOpen,
  Images,
  Music2,
  Settings,
  X,
} from "lucide-react";
import Link from "next/link";

const storageKey = "fily.onboarding.dismissed";

export function readOnboardingDismissed(): boolean {
  try {
    return window.localStorage.getItem(storageKey) === "1";
  } catch {
    return false;
  }
}

export function writeOnboardingDismissed(dismissed: boolean) {
  try {
    if (dismissed) {
      window.localStorage.setItem(storageKey, "1");
    } else {
      window.localStorage.removeItem(storageKey);
    }
  } catch {
    // Ignore storage errors in restricted browsing contexts.
  }
}

const coreFeatures = [
  {
    href: "/buckets",
    title: "存储桶与备份",
    description: "接入本地文件夹，支持定时索引、重复检测与端到端加密备份。",
    icon: Database,
  },
  {
    href: "/files",
    title: "文件浏览",
    description: "在线浏览目录、上传下载与快速搜索文件。",
    icon: FolderOpen,
  },
  {
    href: "/photos",
    title: "照片库",
    description: "按时间、地点与人脸识别自动归类照片和视频。",
    icon: Images,
  },
  {
    href: "/media",
    title: "媒体库",
    description: "自动刮削电影与剧集信息，支持在线播放与字幕。",
    icon: Film,
  },
  {
    href: "/music",
    title: "音乐库",
    description: "按专辑与歌手整理曲库，支持歌词匹配与全局播放。",
    icon: Music2,
  },
  {
    href: "/settings",
    title: "接口与设置",
    description: "配置监听地址、WebDAV、S3、API 密钥、网络代理与定时任务。",
    icon: Settings,
  },
] as const;

export function OnboardingGuide({
  bucketCount,
  onDismiss,
}: {
  bucketCount: number;
  onDismiss: () => void;
}) {
  const tr = useTranslation();
  const hasBuckets = bucketCount > 0;

  const steps = [
    {
      index: 1,
      done: hasBuckets,
      title: tr("创建第一个存储桶"),
      description: tr("将本机或外接硬盘目录接入 Fily，统一管理文件，并可按需设置加密镜像备份。"),
      href: "/buckets?create=1",
      action: hasBuckets ? tr("管理存储桶") : tr("新建存储桶"),
      primary: !hasBuckets,
    },
    {
      index: 2,
      done: false,
      title: tr("按需开启内容库"),
      description: tr("在设置中为「照片」「媒体」「音乐」选择来源存储桶，自动整理相册、刮削影视海报与曲库。"),
      href: "/settings",
      action: tr("前往设置"),
      primary: false,
    },
    {
      index: 3,
      done: false,
      title: tr("开启局域网与多端访问"),
      description: tr("在「设置 → 监听地址」切换局域网 IP 后，可用手机、平板、WebDAV 或 S3 客户端访问。"),
      href: "/settings/listen",
      action: tr("监听地址"),
      primary: false,
    },
  ];

  return (
    <section className="panel onboarding-guide" aria-label={tr("首次使用指引")}>
      <div className="panel-bar">
        <div>
          <h2>
            <BookOpen size={19} />
            {tr("欢迎使用 Fily · 快速上手")}
          </h2>
          <p className="onboarding-subtitle">
            {tr("按下面 3 步完成基础配置，即可开始管理你的本地文件、照片与影音库。")}
          </p>
        </div>
        <button className="btn" type="button" onClick={onDismiss}>
          <X size={15} />
          {tr("收起指引")}
        </button>
      </div>

      <div className="onboarding-body">
        <ol className="onboarding-steps">
          {steps.map((step) => (
            <li
              key={step.index}
              className={step.done ? "onboarding-step done" : "onboarding-step"}
            >
              <span className="onboarding-badge" aria-hidden="true">
                {step.done ? <CheckCircle2 size={18} /> : step.index}
              </span>
              <div className="onboarding-step-copy">
                <strong>{step.title}</strong>
                <p>{step.description}</p>
              </div>
              <Link
                className={step.primary ? "btn primary" : "btn"}
                href={step.href}
              >
                {step.action}
                <ArrowRight size={14} />
              </Link>
            </li>
          ))}
        </ol>

        <div className="onboarding-features-section">
          <h3>{tr("基本功能一览")}</h3>
          <div className="onboarding-features">
            {coreFeatures.map(({ href, title, description, icon: Icon }) => (
              <Link key={href} href={href} className="onboarding-feature">
                <span className="file-icon">
                  <Icon size={17} />
                </span>
                <div>
                  <strong>{tr(title)}</strong>
                  <p>{tr(description)}</p>
                </div>
              </Link>
            ))}
          </div>
        </div>
      </div>
    </section>
  );
}
