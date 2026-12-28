import { Suspense } from "react";
import { Loading } from "@/components/workspace";
import { ListeningRoom } from "@/features/music/listening-room";
export default function Page() {
  return (
    <Suspense fallback={<Loading />}>
      <ListeningRoom />
    </Suspense>
  );
}
