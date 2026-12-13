"use client";

import { useTranslation } from "@/i18n/provider";
import { ChevronRight } from "lucide-react";
import Link from "next/link";
import { PageHeading } from "@/components/workspace";
import { settingsMenu } from "@/features/settings/menu";

export default function SettingsPage() {
  const tr = useTranslation();
  return (
    <>
      <PageHeading title={tr("设置")} description={tr("管理备份与照片库的工作方式。")} />
      <nav className="panel settings-menu" aria-label={tr("设置菜单")}>
        {settingsMenu.map(({ href, name, description, icon: Icon }) => (
          <Link href={href} key={href}>
            <span className="metric-icon">
              <Icon size={21} />
            </span>
            <span>
              <strong>{tr(name)}</strong>
              <small>{tr(description)}</small>
            </span>
            <ChevronRight size={17} />
          </Link>
        ))}
      </nav>
    </>
  );
}
