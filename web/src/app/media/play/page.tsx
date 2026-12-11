import "../media.css";
import { Suspense } from "react";
import { Loading } from "@/components/workspace";
import { MediaDetail } from "@/features/media/detail";
export default function Page() {
  return (
    <Suspense fallback={<Loading />}>
      <MediaDetail play />
    </Suspense>
  );
}
