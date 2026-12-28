"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect } from "react";
import { useTranslation } from "@/i18n/provider";

const destination = "/settings/scraper#proxy";

export default function Page() {
  const router = useRouter();
  const tr = useTranslation();
  useEffect(() => router.replace(destination), [router]);
  return <Link className="btn" href={destination}>{tr("刮削来源")}</Link>;
}
