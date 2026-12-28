"use client";

import { useEffect } from "react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { Loading } from "@/components/workspace";
import { useTranslation } from "@/i18n/provider";
import { MediaLibrary } from "./library";
import { MediaDetail } from "./detail";
import { detailUrl, playUrl } from "./api";
import { pathSegments, useBrowserPathname } from "@/lib/navigation";

export function MediaRoute() {
  const tr = useTranslation();
  const router = useRouter();
  const pathname = useBrowserPathname();
  const search = useSearchParams();
  const relative = pathSegments("/media", pathname);
  const legacyId = search.get("id");
  const legacySeason = search.get("season");
  const legacyDetail = relative.length === 1 && relative[0] === "detail" && !!legacyId;
  const legacyPlay = relative.length === 1 && relative[0] === "play" && !!legacyId;
  useEffect(() => {
    if (legacyDetail && legacyId) {
      router.replace(
        detailUrl(
          legacyId,
          legacySeason !== null && legacySeason !== ""
            ? Number(legacySeason)
            : undefined,
        ),
      );
    } else if (legacyPlay && legacyId) {
      router.replace(playUrl(legacyId));
    }
  }, [legacyDetail, legacyId, legacyPlay, legacySeason, router]);
  if (!pathname || legacyDetail || legacyPlay) return <Loading />;
  if (relative.length === 0) {
    return <MediaLibrary tab="home" />;
  }
  if (relative[0] === "movies" || relative[0] === "movie") {
    return <MediaLibrary tab="movie" />;
  }
  if (relative[0] === "shows" || relative[0] === "show") {
    return <MediaLibrary tab="show" />;
  }
  if (relative[0] === "detail" && relative[1]) {
    const season =
      relative[2] === "season" && relative[3] !== undefined
        ? Number(relative[3])
        : null;
    return (
      <MediaDetail
        key={relative[1] + ":" + String(season)}
        id={relative[1]}
        season={season}
      />
    );
  }
  if (relative[0] === "play" && relative[1]) {
    return <MediaDetail key={relative[1]} id={relative[1]} play />;
  }
  return (
    <div className="empty">
      <h1>{tr("媒体库")}</h1>
      <Link className="btn primary" href="/media">
        {tr("返回媒体库")}
      </Link>
    </div>
  );
}
