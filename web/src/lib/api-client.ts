export async function fetchResponse(url: string, init?: RequestInit): Promise<Response> {
  const response = await fetch(url, { ...init, cache: "no-store" });
  if (!response.ok) {
    if (response.status === 401 && !url.startsWith("/api/auth/") && typeof window !== "undefined") {
      window.location.reload();
    }
    let detail: string | undefined;
    if (response.headers.get("content-type")?.includes("application/json")) {
      detail = (await response.json()).error;
    }
    throw new Error(detail || `请求失败（HTTP ${response.status}）`);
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
