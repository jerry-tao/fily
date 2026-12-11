"use client";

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
import { useState } from "react";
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
import { useRouter, useSearchParams } from "next/navigation";
import { Gallery, LibraryBar } from "./photo-gallery";
import { PhotoFolders } from "./photo-folders";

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
  select: (group: Selection) => void;
}) {
  const query = useQuery(groupsQuery(sources, kind));
  return (
    <section className="panel photo-panel">
      <LibraryBar
        title={kind === "city" ? "城市" : "拍摄日期"}
        count={query.data ? `${query.data.length} 组` : undefined}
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
          <h3>暂无照片分组</h3>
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
                  <strong>{groupLabel(group)}</strong>
                  <span>{count} 项</span>
                </span>
              </button>
            );
          })}
        </div>
      )}
    </section>
  );
}

function Library({ sources }: { sources: number[] }) {
  const router = useRouter();
  const requestedView = useSearchParams().get("view");
  const view: View = views.find(({ key }) => key === requestedView)?.key ?? "all";
  const people = usePeopleStatus();
  const suggestions = useMergeSuggestions(sources, !!people.data?.enabled);
  const [chosenGroup, setGroup] = useState<Selection | null>(null);
  const group = chosenGroup?.kind === view ? chosenGroup : null;
  if (!sources.length)
    return (
      <section className="panel empty photo-empty">
        <span className="photo-empty-icon">
          <Images size={40} />
        </span>
        <h2>添加第一个照片来源</h2>
        <p>选择一个存储桶，浏览其中的照片和视频。</p>
        <Link className="btn primary" href="/settings/sources">
          <Plus size={16} />
          选择存储桶
        </Link>
      </section>
    );
  return (
    <>
      <div className="photo-controls">
        <div className="photo-views" role="group" aria-label="浏览方式">
          {views.map(({ key, label, icon: Icon }) => (
            <button
              key={key}
              aria-pressed={view === key}
              onClick={() => {
                router.push(key === "all" ? "/photos" : `/photos?view=${key}`, { scroll: false });
                setGroup(null);
              }}
            >
              <Icon size={16} />
              {label}
            </button>
          ))}
        </div>
        {view !== "people" && (
          <div className="people-row">
            {!!people.data?.unnamed && (
              <Link className="btn" href="/photos?view=people&review=pending">待命名（{people.data.unnamed}）</Link>
            )}
            {!!suggestions.data?.length && (
              <Link className="btn" href="/photos?view=people&review=merges">合并建议（{suggestions.data.length}）</Link>
            )}
          </div>
        )}
        <span className="photo-source-count">
          <Database size={15} />
          {sources.length} 个来源
        </span>
      </div>
      {view === "people" ? (
        <People sources={sources} />
      ) : view === "folder" ? (
        <PhotoFolders sources={sources} />
      ) : view === "all" || group ? (
        <Gallery
          key={JSON.stringify(group)}
          sources={sources}
          selection={group}
          back={() => setGroup(null)}
        />
      ) : (
        <Groups kind={view} sources={sources} select={setGroup} />
      )}
    </>
  );
}

export function PhotosPage() {
  const query = useQuery(sourcesQuery);
  return (
    <>
      <PageHeading
        title="照片"
        description="按文件夹、拍摄日期、城市或人物浏览照片与视频。"
        action={
          <Link className="btn" href="/settings/sources">
            <FolderCog size={16} />
            管理来源
          </Link>
        }
      />
      {query.isPending ? (
        <Loading />
      ) : query.isError ? (
        <QueryError error={query.error} retry={query.refetch} />
      ) : (
        <Library key={query.data.join(",")} sources={query.data} />
      )}
    </>
  );
}
