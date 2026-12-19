import { queryOptions } from "@tanstack/react-query";
import { fetchResponse, jsonBody, request } from "@/lib/api-client";

export const s3CredentialsEndpoint = "/api/auth/s3-credentials";
export const systemSettingsEndpoint = "/api/system/settings";

export type S3Permission = "read" | "write";

export type S3Credential = {
  id: number;
  name: string;
  accessKeyId: string;
  permission: S3Permission;
  expiresAt?: string;
  lastUsedAt?: string;
  createdAt: string;
};

export type CreateS3CredentialInput = {
  name: string;
  permission: S3Permission;
  expiresInDays?: number;
};

export type CreateS3CredentialResult = {
  accessKeyId: string;
  secretAccessKey: string;
  item: S3Credential;
};

export type SettingItem = {
  name: string;
  key: string;
  type: string;
  options?: Record<string, unknown>[] | null;
  apiOptions?: string;
  value: unknown;
  description?: string;
};

export type SettingGroup = {
  version?: number;
  group: string;
  order: number;
  description: string;
  items: SettingItem[];
  hidden?: boolean;
};

export type S3ServerConfig = {
  enabled: boolean;
  listenAddr: string;
  corsOrigins: string;
  raw: SettingGroup;
};

export const s3CredentialsQuery = queryOptions({
  queryKey: ["s3-credentials"],
  queryFn: ({ signal }) => request<S3Credential[]>(s3CredentialsEndpoint, { signal }),
  staleTime: 0,
});

export const s3SettingQuery = queryOptions({
  queryKey: ["system-settings", "S3"],
  queryFn: async ({ signal }): Promise<S3ServerConfig> => {
    const groups = await request<SettingGroup[]>(systemSettingsEndpoint, { signal });
    const s3Group = groups.find((g) => g.group === "S3");
    if (!s3Group) {
      throw new Error("后端未注册 S3 设置项，请确认服务端已更新。");
    }
    const itemValue = (key: string) => s3Group.items.find((item) => item.key === key)?.value;
    return {
      enabled: Boolean(itemValue("enabled")),
      listenAddr: String(itemValue("listen_addr") ?? "127.0.0.1:9000"),
      corsOrigins: String(itemValue("cors_origins") ?? "*"),
      raw: s3Group,
    };
  },
  staleTime: 0,
});

export function saveS3Setting(
  current: SettingGroup,
  next: { enabled: boolean; listenAddr: string; corsOrigins: string },
) {
  const payload: SettingGroup = {
    ...current,
    items: current.items.map((item) => {
      if (item.key === "enabled") return { ...item, value: next.enabled };
      if (item.key === "listen_addr") return { ...item, value: next.listenAddr.trim() };
      if (item.key === "cors_origins") return { ...item, value: next.corsOrigins.trim() || "*" };
      return item;
    }),
  };
  return request<SettingGroup>(systemSettingsEndpoint, jsonBody("POST", payload));
}

export function createS3Credential(input: CreateS3CredentialInput) {
  return request<CreateS3CredentialResult>(s3CredentialsEndpoint, jsonBody("POST", input));
}

export async function revokeS3Credential(id: number) {
  await fetchResponse(`${s3CredentialsEndpoint}/${id}`, { method: "DELETE" });
}
