import { Suspense } from "react";
import { Loading } from "@/components/workspace";
import { MusicLibrary } from "@/features/music/library";

export default function Page() {
  return (
    <Suspense fallback={<Loading />}>
      <MusicLibrary />
    </Suspense>
  );
}
