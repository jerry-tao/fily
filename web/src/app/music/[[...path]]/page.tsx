import { Suspense } from "react";
import { Loading } from "@/components/workspace";
import { MusicLibrary } from "@/features/music/library";

export function generateStaticParams() {
  return [{ path: [] as string[] }];
}

export default function Page() {
  return (
    <Suspense fallback={<Loading />}>
      <MusicLibrary />
    </Suspense>
  );
}
