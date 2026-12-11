import { Suspense } from "react";
import { Loading } from "@/components/workspace";
import { FilesPage } from "@/features/files/files-page";

export default function Page() {
  return (
    <Suspense fallback={<Loading />}>
      <FilesPage />
    </Suspense>
  );
}
