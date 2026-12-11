import type { NextRequest } from "next/server";

// Forward only the Fily session to the configured backend.
export function sessionHeaders(request: NextRequest) {
  const headers = new Headers();
  const session = request.cookies.get("fily_session");
  if (session) headers.set("Cookie", `fily_session=${encodeURIComponent(session.value)}`);
  const site = request.headers.get("sec-fetch-site");
  if (site) headers.set("Sec-Fetch-Site", site);
  return headers;
}
