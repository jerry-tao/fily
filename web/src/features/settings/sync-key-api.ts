import { queryOptions } from "@tanstack/react-query";
import { fetchResponse, jsonBody, request } from "@/lib/api-client";

export const syncKeyEndpoint = "/api/system/sync-key";
type KeyInfo = {
  fingerprint: string;
  encryptedBuckets: { id: number; name: string }[];
  activeBackups: number;
};

export const syncKeyQuery = queryOptions({
  queryKey: ["sync-key-info"],
  queryFn: ({ signal }) => request<KeyInfo>(syncKeyEndpoint, { signal }),
  staleTime: 0,
});

export async function setSyncKey(key: string) {
  await fetchResponse(syncKeyEndpoint, jsonBody("PUT", { key }));
}

export async function clearSyncKey(fingerprint: string, confirmation: string) {
  await fetchResponse(syncKeyEndpoint, jsonBody("DELETE", { fingerprint, confirmation }));
}
