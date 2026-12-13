"use client";

import Link from "next/link";
import { useTranslation } from "@/i18n/provider";

export default function NotFound() {
  const tr = useTranslation();
  return (
    <section className="panel empty">
      <h1>404 · {tr("找不到页面")}</h1>
      <Link className="btn" href="/">{tr("返回仪表盘")}</Link>
    </section>
  );
}
