import { Suspense } from "react";
import { Loading } from "@/components/workspace";
import { BackupPage } from "@/features/backups/backup-page";

export default function Page() {
  return (
    <Suspense fallback={<Loading />}>
      <BackupPage />
    </Suspense>
  );
}
