"use client";

import { useTranslation } from "@/i18n/provider";
import { useQuery } from "@tanstack/react-query";
import {
  CalendarDays,
  Database,
  FolderTree,
  FolderCog,
  Grid2X2,
  Images,
  MapPin,
  Plus,
  Users,
} from "lucide-react";
import { useEffect } from "react";
import { Loading, PageHeading, QueryError } from "@/components/workspace";
import {
  groupsQuery,
  groupLabel,
  sourcesQuery,
  type GroupKind,
  type Selection,
} from "./api";
import { Thumbnail } from "./photo-preview";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { Gallery, LibraryBar } from "./photo-gallery";
import { PhotoFolders } from "./photo-folders";
import { useBrowserPathname, useUrlParams } from "@/lib/navigation";
import {
  parsePhotosPath,
  photoPersonUrl,
  photoGroupUrl,
  photoQueueUrl,
  photoViewPaths,
  type PhotoQueue,
  type PhotosLocation,
} from "./urls";

import { People } from "./people";
import { useMergeSuggestions } from "./merge-review";
import { usePeopleStatus } from "./people-api";

const views = [
  { key: "all", label: "全部", icon: Grid2X2 },
  { key: "folder", label: "按文件夹", icon: FolderTree },
  { key: "date", label: "按日期", icon: CalendarDays },
  { key: "city", label: "按城市", icon: MapPin },
  { key: "people", label: "人物", icon: Users },
] as const;
type View = (typeof views)[number]["key"];

function Groups({
  kind,
  sources,
  select,
}: {
  kind: GroupKind;
  sources: number[];
  select: (group: { kind: GroupKind; key: string }) => void;
}) {
  const tr = useTranslation();
  const query = useQuery(groupsQuery(sources, kind));
  return (
    <section className="panel photo-panel">
      <LibraryBar
        title={kind === "city" ? tr("城市") : tr("拍摄日期")}
        count={query.data ? tr("{0} 组", query.data.length) : undefined}
        refresh={query.refetch}
        fetching={query.isFetching}
      />
      {query.isPending ? (
        <Loading />
      ) : query.isError ? (
        <QueryError error={query.error} retry={query.refetch} />
      ) : !query.data.length ? (
        <div className="empty compact">
          <Images size={30} />
          <h3>{tr("暂无照片分组")}</h3>
        </div>
      ) : (
        <div className="photo-grid photo-group-grid">
          {query.data.map(({ key, count, cover }) => {
            const group = { kind, key };
            return (
              <button className="photo-tile photo-group" key={key} onClick={() => select(group)}>
                <span className="photo-frame">
                  <Thumbnail key={cover.id} photo={cover} />
                </span>
                <span className="photo-group-caption">
                  <strong>{groupLabel(group, tr)}</strong>
                  <span>{tr("{0} 项", count)}</span>
                </span>
              </button>
            );
          })}
        </div>
      )}
    </section>
  );
}

function Library({ sources, location }: { sources: number[]; location: PhotosLocation }) {
  const tr = useTranslation();
  const router = useRouter();
  const people = usePeopleStatus();
  const suggestions = useMergeSuggestions(sources, !!people.data?.enabled);
  const view: View =
    location.view === "folders"
      ? "folder"
      : location.view === "date"
        ? "date"
        : location.view === "city"
          ? "city"
          : location.view === "people"
            ? "people"
            : "all";
  const group: Selection | null =
    location.view === "date" && location.key
      ? { kind: "date", key: location.key }
      : location.view === "city" && location.key
        ? { kind: "city", key: location.key }
        : null;
  if (!sources.length)
    return (
      <section className="panel empty photo-empty">
        <span className="photo-empty-icon">
          <Images size={40} />
        </span>
        <h2>{tr("添加第一个照片来源")}</h2>
        <p>{tr("选择一个存储桶，浏览其中的照片和视频。")}</p>
        <Link className="btn primary" href="/settings/sources">
          <Plus size={16} />
          {tr("选择存储桶")}
        </Link>
      </section>
    );
  return (
    <>
      <div className="photo-controls">
        <div className="photo-views" role="group" aria-label={tr("浏览方式")}>
          {views.map(({ key, label, icon: Icon }) => (
            <button
              key={key}
              aria-pressed={view === key}
              onClick={() => {
                router.push(photoViewPaths[key], { scroll: false });
              }}
            >
              <Icon size={16} />
              {tr(label)}
            </button>
          ))}
        </div>
        {view !== "people" && (
          <div className="people-row">
            {!!people.data?.unnamed && (
              <Link className="btn" href={photoQueueUrl("pending")}>{tr("待命名（{0}）", people.data.unnamed)}</Link>
            )}
            {!!suggestions.data?.length && (
              <Link className="btn" href={photoQueueUrl("merges")}>{tr("合并建议（{0}）", suggestions.data.length)}</Link>
            )}
          </div>
        )}
        <span className="photo-source-count">
          <Database size={15} />
          {tr("{0} 个来源", sources.length)}
        </span>
      </div>
      {view === "people" ? (
        <People
          sources={sources}
          personId={location.view === "people" ? location.personId : null}
          queue={location.view === "people" ? location.queue : null}
        />
      ) : view === "folder" ? (
        <PhotoFolders
          key={
            location.view === "folders"
              ? `${location.bucketId ?? ""}:${location.path}`
              : "folders"
          }
          sources={sources}
          selection={
            location.view === "folders" && location.bucketId !== null
              ? { bucketId: location.bucketId, path: location.path }
              : undefined
          }
        />
      ) : view === "all" ? (
        <Gallery sources={sources} selection={null} />
      ) : group ? (
        <Gallery
          key={JSON.stringify(group)}
          sources={sources}
          selection={group}
          back={() =>
            router.push(
              group.kind === "date" ? photoViewPaths.date : photoViewPaths.city,
              { scroll: false },
            )
          }
        />
      ) : (
        <Groups
          kind={view}
          sources={sources}
          select={(next) => router.push(photoGroupUrl(next.kind, next.key), { scroll: false })}
        />
      )}
    </>
  );
}

export function PhotosPage() {
  const tr = useTranslation();
  const router = useRouter();
  const pathname = useBrowserPathname();
  const { params } = useUrlParams();
  const query = useQuery(sourcesQuery);
  useEffect(() => {
    const legacy = params.get("view");
    if (!legacy) return;
    if (legacy === "people") {
      const person = params.get("person");
      const review = params.get("review");
      if (person) router.replace(photoPersonUrl(Number(person)));
      else if (review) router.replace(photoQueueUrl(review as PhotoQueue));
      else router.replace(photoViewPaths.people);
    } else if (legacy === "folder") router.replace(photoViewPaths.folder);
    else if (legacy === "date") router.replace(photoViewPaths.date);
    else if (legacy === "city") router.replace(photoViewPaths.city);
  }, [params, router]);
  return (
    <>
      <PageHeading
        title={tr("照片")}
        description={tr("按文件夹、拍摄日期、城市或人物浏览照片与视频。")}
        action={
          <Link className="btn" href="/settings/sources">
            <FolderCog size={16} />
            {tr("管理来源")}
          </Link>
        }
      />
      {query.isPending ? (
        <Loading />
      ) : query.isError ? (
        <QueryError error={query.error} retry={query.refetch} />
      ) : !pathname ? (
        <Loading />
      ) : (
        <Library
          key={query.data.join(",")}
          sources={query.data}
          location={parsePhotosPath(pathname)}
        />
      )}
    </>
  );
}
