"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useCallback, useSyncExternalStore } from "react";

function subscribe(onStoreChange: () => void) {
  window.addEventListener("popstate", onStoreChange);
  return () => window.removeEventListener("popstate", onStoreChange);
}

export function useBrowserPathname(): string {
  usePathname();
  return useSyncExternalStore(
    subscribe,
    () => window.location.pathname,
    () => "",
  );
}

export function splitPathname(pathname: string): string[] {
  const clean = pathname.replace(/^\/+|\/+$/g, "");
  if (!clean) return [];
  return clean.split("/").map((segment) => {
    try {
      return decodeURIComponent(segment);
    } catch {
      return segment;
    }
  });
}

export function pathSegments(prefix: string, pathname: string): string[] {
  const base = splitPathname(prefix);
  const parts = splitPathname(pathname);
  if (base.length > parts.length) return [];
  for (let i = 0; i < base.length; i += 1) {
    if (parts[i] !== base[i]) return [];
  }
  return parts.slice(base.length);
}

export function encodePathSegments(path: string): string {
  return path
    .split("/")
    .filter(Boolean)
    .map((segment) => "/" + encodeURIComponent(segment))
    .join("");
}

export function useUrlParams() {
  const router = useRouter();
  const pathname = useBrowserPathname();
  const params = useSearchParams();
  const setParams = useCallback(
    (
      changes: Record<string, string | null | undefined>,
      options?: { push?: boolean },
    ) => {
      const next = new URLSearchParams(params?.toString() ?? "");
      for (const [key, value] of Object.entries(changes)) {
        if (value === null || value === undefined || value === "") next.delete(key);
        else next.set(key, value);
      }
      const query = next.toString();
      const url = (pathname || "/") + (query ? "?" + query : "");
      if (options?.push) router.push(url, { scroll: false });
      else router.replace(url, { scroll: false });
    },
    [params, pathname, router],
  );
  return { params, pathname, setParams };
}
