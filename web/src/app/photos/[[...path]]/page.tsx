import { Suspense } from "react";
import { Loading } from "@/components/workspace";
import { PhotosPage } from "@/features/photos/photos-page";
import "../photos.css";

export function generateStaticParams() {
  return [{ path: [] as string[] }];
}

export default function Page() {
  return (
    <Suspense fallback={<Loading />}>
      <PhotosPage />
    </Suspense>
  );
}
