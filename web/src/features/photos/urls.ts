import { pathSegments } from "@/lib/navigation";

export type PhotoQueue = "pending" | "merges" | "unassigned" | "ignored";

export type PhotosLocation =
  | { view: "all" }
  | { view: "folders"; bucketId: number | null; path: string }
  | { view: "date"; key: string | null }
  | { view: "city"; key: string | null }
  | { view: "people"; personId: number | null; queue: PhotoQueue | null };

export const photoViewPaths = {
  all: "/photos",
  folder: "/photos/folders",
  date: "/photos/dates",
  city: "/photos/cities",
  people: "/photos/people",
} as const;

export function parsePhotosPath(pathname: string): PhotosLocation {
  const parts = pathSegments("/photos", pathname);
  if (parts.length === 0 || parts[0] === "all") return { view: "all" };
  if (parts[0] === "folders") {
    const bucketId = parts[1] && /^\d+$/.test(parts[1]) ? Number(parts[1]) : null;
    const path = parts.length > 2 ? "/" + parts.slice(2).join("/") : "/";
    return { view: "folders", bucketId, path };
  }
  if (parts[0] === "dates" || parts[0] === "date") {
    return { view: "date", key: parts.length > 1 ? parts.slice(1).join("/") : null };
  }
  if (parts[0] === "cities" || parts[0] === "city") {
    return { view: "city", key: parts.length > 1 ? parts.slice(1).join("/") : null };
  }
  if (parts[0] === "people") {
    if (parts[1] === "review" && parts[2]) {
      return {
        view: "people",
        personId: null,
        queue: ["pending", "merges", "unassigned", "ignored"].includes(parts[2])
          ? (parts[2] as PhotoQueue)
          : null,
      };
    }
    return {
      view: "people",
      personId: parts[1] && /^\d+$/.test(parts[1]) ? Number(parts[1]) : null,
      queue: null,
    };
  }
  return { view: "all" };
}

export function photoFolderUrl(bucketId: number, path: string): string {
  const suffix = path
    .split("/")
    .filter(Boolean)
    .map((part) => "/" + encodeURIComponent(part))
    .join("");
  return `${photoViewPaths.folder}/${bucketId}${suffix}`;
}

export function photoGroupUrl(kind: "date" | "city", key?: string | null): string {
  const base = kind === "date" ? photoViewPaths.date : photoViewPaths.city;
  return key === null || key === undefined
    ? base
    : `${base}/${encodeURIComponent(key)}`;
}

export function photoPersonUrl(id: number): string {
  return `${photoViewPaths.people}/${id}`;
}

export function photoQueueUrl(queue?: PhotoQueue): string {
  return queue ? `${photoViewPaths.people}/review/${queue}` : photoViewPaths.people;
}
