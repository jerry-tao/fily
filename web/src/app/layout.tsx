import type { Metadata } from "next";
import { QueryProvider } from "@/components/providers/query-provider";
import { WorkspaceAccess } from "@/features/auth/workspace-access";
import "./globals.css";

export const metadata: Metadata = {
  title: "Fily · 存储工作空间",
  description: "Fily 文件与备份管理",
};

export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  const commit = process.env.FILY_BUILD_COMMIT!;
  return (
    <html lang="zh-CN">
      <body>
        <QueryProvider>
          <WorkspaceAccess>{children}</WorkspaceAccess>
        </QueryProvider>
        <footer className="build-footer">
          Fily 版本 <code title={commit}>{commit.slice(0, 8)}</code>
        </footer>
      </body>
    </html>
  );
}
