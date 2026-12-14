export class RequestError extends Error {
  constructor(message: string, readonly details: Record<string, unknown>, readonly status: number) {
    super(message);
  }
}

export async function fetchResponse(url: string, init?: RequestInit): Promise<Response> {
  const response = await fetch(url, { ...init, cache: "no-store" });
  if (!response.ok) {
    if (response.status === 401 && !url.startsWith("/api/auth/") && typeof window !== "undefined") {
      window.location.reload();
    }
    let details: Record<string, unknown> = {};
    if (response.headers.get("content-type")?.includes("application/json")) {
      details = (await response.json()) ?? {};
    }
    const message = typeof details.error === "string" && details.error;
    throw new RequestError(message || `请求失败（HTTP ${response.status}）`, details, response.status);
  }
  return response;
}

export async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const response = await fetchResponse(url, init);
  if (!response.headers.get("content-type")?.includes("application/json")) {
    throw new Error("Fily 服务返回了无法识别的响应");
  }
  return response.json() as Promise<T>;
}

export function jsonBody(method: string, value: unknown): RequestInit {
  return { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(value) };
}
