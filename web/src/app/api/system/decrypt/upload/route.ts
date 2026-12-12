import type { NextRequest } from "next/server";
import { sessionHeaders } from "@/lib/session-headers";

const backend = process.env.FILY_API_URL || "http://127.0.0.1:8000";

// The multipart stream may contain a large encrypted object. Never parse it
// or buffer the multipart body in Next.js.
export async function POST(request: NextRequest) {
  const headers = sessionHeaders(request);
  for (const name of ["content-type", "content-length"]) {
    const value = request.headers.get(name);
    if (value) headers.set(name, value);
  }
  const options: RequestInit & { duplex: "half" } = {
    method: "POST",
    headers,
    body: request.body,
    duplex: "half",
    cache: "no-store",
    signal: request.signal,
    redirect: "error",
  };
  return fetch(new URL("/api/system/decrypt/upload", backend), options);
}
