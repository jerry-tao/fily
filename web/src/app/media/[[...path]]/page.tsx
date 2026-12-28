import { Suspense } from "react";
import { Loading } from "@/components/workspace";
import { MediaRoute } from "@/features/media/route";
import "../media.css";

export function generateStaticParams() {
  return [{ path: [] as string[] }];
}

export default function Page() {
  return (
    <Suspense fallback={<Loading />}>
      <MediaRoute />
    </Suspense>
  );
}
