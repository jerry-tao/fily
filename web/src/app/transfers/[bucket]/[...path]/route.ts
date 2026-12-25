import { type NextRequest } from "next/server";
import { backend } from "@/lib/backend";
import { sessionHeaders } from "@/lib/session-headers";

type Params = { params: Promise<{ bucket: string; path: string[] }> };

// Stream multipart uploads and range downloads without materialising a file in
// the Next.js process. Fily expects the upload path in the query string.
async function transfer(request: NextRequest, { params }: Params) {
  const { bucket, path } = await params;
  const parts = [bucket, ...path];
  if (
    parts.some(
      (part) =>
        !part ||
        part === "." ||
        part === ".." ||
        part.includes("/") ||
        part.includes("\\") ||
        part.includes("\0"),
    )
  ) {
    return Response.json({ error: "文件路径无效" }, { status: 400 });
  }
  const isRename = request.method === "POST" && request.nextUrl.searchParams.has("rename");
  const isMove = request.method === "POST" && request.nextUrl.searchParams.has("move");
  const isDir = request.method === "POST" && request.nextUrl.searchParams.has("dir");
  const upload = request.method === "POST" && !isRename && !isMove && !isDir;
  const read = request.method === "GET" || request.method === "HEAD";
  const site = request.headers.get("sec-fetch-site");
  if (!read && (site === "cross-site" || site === "same-site")) {
    return Response.json({ error: "请求来源无效" }, { status: 403 });
  }
  const target = new URL(
    isRename || isMove || isDir ? "/file/" : "/file/" + parts.map(encodeURIComponent).join("/"),
    backend,
  );
  if (upload) {
    target.searchParams.set("file", "/" + parts.join("/"));
    if (request.nextUrl.searchParams.get("overwrite") === "1") target.searchParams.set("overwrite", "1");
  } else if (isRename || isMove) {
    target.searchParams.set(isRename ? "rename" : "move", "1");
    target.searchParams.set("source", "/" + parts.join("/"));
    const dest = request.nextUrl.searchParams.get("file");
    if (dest !== null) target.searchParams.set("file", dest);
    if (isMove && request.nextUrl.searchParams.get("async") === "1") {
      target.searchParams.set("async", "1");
    }
  } else if (isDir) {
    target.searchParams.set("dir", "1");
    target.searchParams.set("file", "/" + parts.join("/"));
  }
  if (read && request.nextUrl.searchParams.has("preview")) {
    for (const key of ["preview", "track", "start", "quality", "ctx", "index"]) {
      const value = request.nextUrl.searchParams.get(key);
      if (value !== null) target.searchParams.set(key, value);
    }
  }
  if (read && request.nextUrl.searchParams.has("music")) {
    for (const key of ["music", "version", "start", "end", "seek"]) {
      const value = request.nextUrl.searchParams.get(key);
      if (value !== null) target.searchParams.set(key, value);
    }
  }
  const headers = sessionHeaders(request);
  headers.set("Accept-Encoding", "identity");
  for (const name of upload ? ["content-type", "content-length"] : read ? ["range", "if-range"] : []) {
    const value = request.headers.get(name);
    if (value) headers.set(name, value);
  }
  const options: RequestInit & { duplex: "half" } = {
    method: request.method,
    headers,
    body: upload ? request.body : undefined,
    duplex: "half",
    cache: "no-store",
    signal: request.signal,
    redirect: "error",
  };
  const upstream = await fetch(target, options);
  const resultHeaders = new Headers({ "Cache-Control": "no-store" });
  for (const name of [
    "content-type",
    "content-length",
    "content-range",
    "accept-ranges",
    "content-disposition",
    "content-security-policy",
    "x-content-type-options",
    "x-fily-stream",
    "x-preview-truncated",
    "last-modified",
  ]) {
    const value = upstream.headers.get(name);
    if (value) resultHeaders.set(name, value);
  }
  return new Response(request.method === "HEAD" ? null : upstream.body, { status: upstream.status, headers: resultHeaders });
}

export { transfer as GET, transfer as HEAD, transfer as POST, transfer as DELETE };
