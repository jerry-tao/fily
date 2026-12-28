import { Suspense } from "react";
import { Loading } from "@/components/workspace";
import { BucketPage } from "@/features/buckets/bucket-page";

export function generateStaticParams() {
  return [{ path: [] as string[] }];
}

export default function Page() {
  return (
    <Suspense fallback={<Loading />}>
      <BucketPage />
    </Suspense>
  );
}
