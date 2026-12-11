import { Suspense } from "react";
import { Loading } from "@/components/workspace";
import type { Metadata } from "next";
import { PhotosPage } from "@/features/photos/photos-page";
import "./photos.css";

export const metadata: Metadata = { title: "照片 · Fily" };
export default function Page() {
  return <Suspense fallback={<Loading />}><PhotosPage /></Suspense>;
}
