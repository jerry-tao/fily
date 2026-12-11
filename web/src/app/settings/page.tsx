import { ChevronRight } from "lucide-react";
import Link from "next/link";
import { PageHeading } from "@/components/workspace";
import { settingsMenu } from "@/features/settings/menu";

export const metadata = { title: "设置 · Fily" };

export default function SettingsPage() {
  return (
    <>
      <PageHeading title="设置" description="管理备份与照片库的工作方式。" />
      <nav className="panel settings-menu" aria-label="设置菜单">
        {settingsMenu.map(({ href, name, description, icon: Icon }) => (
          <Link href={href} key={href}>
            <span className="metric-icon">
              <Icon size={21} />
            </span>
            <span>
              <strong>{name}</strong>
              <small>{description}</small>
            </span>
            <ChevronRight size={17} />
          </Link>
        ))}
      </nav>
    </>
  );
}
