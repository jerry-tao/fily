import { type NextRequest } from "next/server";
import { sessionHeaders } from "@/lib/session-headers";

const backend = process.env.FILY_API_URL || "http://127.0.0.1:8000";
const endpoint = new URL("/api/system/schedules", backend);

// Use the same allowlisted settings endpoint as the packaged application.
async function proxy(request: NextRequest) {
  const headers = sessionHeaders(request);
  headers.set("Content-Type", "application/json");
  return fetch(endpoint, {
    method: request.method,
    headers,
    body: request.method === "PUT" ? await request.text() : undefined,
    cache: "no-store",
    signal: request.signal,
  });
}

export { proxy as GET, proxy as PUT };
