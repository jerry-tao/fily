"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { request } from "@/lib/api-client";

export const peopleBase = "/api/photos/people";
export type PhotoFace = {
  id: number; name: string;
  left: number; top: number; right: number; bottom: number;
};

export function usePhotoFaces(photoId: number, enabled: boolean) {
  return useQuery({
    queryKey: ["people", "photo-faces", photoId],
    queryFn: ({ signal }) => request<PhotoFace[]>(peopleBase + "/photo-faces/" + photoId, { signal }),
    enabled,
  });
}

export type PeopleStatus = {
  enabled: boolean;
  available: boolean;
  threshold: number;
  running: boolean;
  issue: string;
  unnamed: number;
  pending: number;
  done: number;
  failed: number;
  lastError: string;
};
export function usePeopleStatus() {
  return useQuery({
    queryKey: ["people", "status"],
    queryFn: ({ signal }) => request<PeopleStatus>(peopleBase + "/status", { signal }),
    refetchInterval: 10_000,
  });
}
export function usePeopleAction() {
  const cache = useQueryClient();
  return useMutation({
    mutationKey: ["people", "edit"],
    mutationFn: ({ path, init }: { path: string; init: RequestInit }) =>
      request<boolean>(peopleBase + path, init),
    onSuccess: () => cache.invalidateQueries({ queryKey: ["people"] }),
  });
}
