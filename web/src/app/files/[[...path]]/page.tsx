import { Suspense } from "react";
import { Loading } from "@/components/workspace";
import { FilesPage } from "@/features/files/files-page";

export function generateStaticParams() {
  return [{ path: [] as string[] }];
}

export default function Page() {
  return (
    <Suspense fallback={<Loading />}>
      <FilesPage />
    </Suspense>
  );
}
