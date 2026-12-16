import { queryOptions } from "@tanstack/react-query";
import { fetchResponse, jsonBody, request } from "@/lib/api-client";

export const apiTokensEndpoint = "/api/auth/tokens";

export type APITokenPermission = "read" | "write";

export type APIToken = {
  id: number;
  name: string;
  prefix: string;
  permission: APITokenPermission;
  expiresAt?: string;
  lastUsedAt?: string;
  createdAt: string;
};

export type CreateAPITokenInput = {
  name: string;
  permission: APITokenPermission;
  expiresInDays?: number;
};

export type CreateAPITokenResult = {
  token: string;
  item: APIToken;
};

export const apiTokensQuery = queryOptions({
  queryKey: ["api-tokens"],
  queryFn: ({ signal }) => request<APIToken[]>(apiTokensEndpoint, { signal }),
  staleTime: 0,
});

export function createAPIToken(input: CreateAPITokenInput) {
  return request<CreateAPITokenResult>(apiTokensEndpoint, jsonBody("POST", input));
}

export async function revokeAPIToken(id: number) {
  await fetchResponse(`${apiTokensEndpoint}/${id}`, { method: "DELETE" });
}
