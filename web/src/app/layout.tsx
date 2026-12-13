import { LanguageProvider } from "@/i18n/provider";
import { QueryProvider } from "@/components/providers/query-provider";
import { WorkspaceAccess } from "@/features/auth/workspace-access";
import "./globals.css";

export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="zh-CN">
      <body>
        <LanguageProvider>
          <QueryProvider>
            <WorkspaceAccess>{children}</WorkspaceAccess>
          </QueryProvider>
        </LanguageProvider>
      </body>
    </html>
  );
}
