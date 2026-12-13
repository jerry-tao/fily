"use client";

import { useTranslation } from "@/i18n/provider";

export default function PageError({ retry }: { retry: () => void }) {
  const tr = useTranslation();
  return (
    <div className="error-box" role="alert">
      {tr("无法加载此页面，请重试。")}
      <button className="btn" type="button" onClick={() => retry()}>{tr("重试")}</button>
    </div>
  );
}
