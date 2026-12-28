"use client";

import { useTranslation } from "@/i18n/provider";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronDown, ChevronRight, Folder, FolderOpen } from "lucide-react";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { Loading, QueryError } from "@/components/workspace";
import { request } from "@/lib/api-client";
import { Gallery, LibraryBar } from "./photo-gallery";
import { photoFolderUrl } from "./urls";

type FolderRow = { bucketId: number; bucketName: string; path: string; count: number };
type FolderNode = {
  bucketId: number;
  path: string;
  name: string;
  direct: number;
  total: number;
  children: Map<string, FolderNode>;
};

function newFolder(bucketId: number, path: string, name: string): FolderNode {
  return { bucketId, path, name, direct: 0, total: 0, children: new Map() };
}

function folderTree(rows: FolderRow[]) {
  const roots = new Map<number, FolderNode>();
  for (const row of rows) {
    let node = roots.get(row.bucketId) ?? newFolder(row.bucketId, "/", row.bucketName);
    roots.set(row.bucketId, node);
    node.total += row.count;
    for (const name of row.path.split("/").filter(Boolean)) {
      let child = node.children.get(name);
      if (!child) {
        const path = node.path === "/" ? "/" + name : node.path + "/" + name;
        child = newFolder(row.bucketId, path, name);
        node.children.set(name, child);
      }
      node = child;
      node.total += row.count;
    }
    node.direct += row.count;
  }
  return Array.from(roots.values());
}

function folderKey(node: Pick<FolderNode, "bucketId" | "path">) {
  return node.bucketId + ":" + node.path;
}

function FolderBranch({
  node,
  sources,
  depth,
  active,
  expanded,
  onToggle,
}: {
  node: FolderNode;
  sources: number[];
  depth: number;
  active?: { bucketId: number; path: string };
  expanded: Record<string, boolean>;
  onToggle: (key: string, open: boolean) => void;
}) {
  const tr = useTranslation();
  const router = useRouter();
  const activeHere =
    !!active && active.bucketId === node.bucketId && active.path === node.path;
  const activeInside =
    !!active &&
    active.bucketId === node.bucketId &&
    (active.path === node.path ||
      node.path === "/" ||
      active.path.startsWith(node.path + "/"));
  const open = expanded[folderKey(node)] ?? (depth === 0 || activeInside);
  const Icon = open ? FolderOpen : Folder;
  const Chevron = open ? ChevronDown : ChevronRight;
  return (
    <li>
      <div
        className={"folder-toggle" + (activeHere ? " active" : "")}
        style={{ paddingInlineStart: 12 + Math.min(depth, 6) * 16 }}
      >
        {node.children.size > 0 ? (
          <button
            type="button"
            className="folder-chevron"
            aria-label={open ? tr("收起文件夹") : tr("展开文件夹")}
            onClick={() => onToggle(folderKey(node), !open)}
          >
            <Chevron size={15} />
          </button>
        ) : (
          <span className="folder-chevron-spacer" aria-hidden="true" />
        )}
        <button
          type="button"
          className="folder-select"
          onClick={() => router.push(photoFolderUrl(node.bucketId, node.path))}
        >
          <Icon size={18} />
          <span className="folder-label">{node.name}</span>
          <span className="folder-count">{tr("{0} 项", node.total)}</span>
        </button>
      </div>
      {open && <>
        {node.children.size > 0 && (
          <ul className="photo-folder-list" aria-label={node.name}>
            {Array.from(node.children.values(), child =>
              <FolderBranch
                key={child.path}
                node={child}
                sources={sources}
                depth={depth + 1}
                active={active}
                expanded={expanded}
                onToggle={onToggle}
              />
            )}
          </ul>
        )}
        {activeHere && (node.direct > 0 || node.children.size === 0) && (
          <Gallery
            sources={sources}
            selection={{ kind: "folder", bucketId: node.bucketId, key: node.path }}
          />
        )}
        {node.children.size === 0 && node.direct === 0 && <p className="folder-empty">{tr("此文件夹中暂无照片或视频。")}</p>}
      </>}
    </li>
  );
}

export function PhotoFolders({
  sources,
  selection,
}: {
  sources: number[];
  selection?: { bucketId: number; path: string };
}) {
  const tr = useTranslation();
  const client = useQueryClient();
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const query = useQuery({
    queryKey: ["photo-library", sources, "folders"],
    queryFn: ({ signal }) => request<FolderRow[]>("/api/photos/folders", { signal }),
    select: folderTree,
    refetchInterval: 15_000,
  });
  return (
    <section className="panel photo-panel">
      <LibraryBar title={tr("文件夹")} fetching={query.isFetching}
        refresh={() => client.invalidateQueries({ queryKey: ["photo-library", sources] })} />
      {query.isPending ? <Loading /> : query.isError ? <QueryError error={query.error} retry={query.refetch} /> : (
        <ul className="photo-folder-list folder-roots" aria-label={tr("照片文件夹")}>
          {query.data.map(root => (
            <FolderBranch
              key={root.bucketId}
              node={root}
              sources={sources}
              depth={0}
              active={selection}
              expanded={expanded}
              onToggle={(key, open) =>
                setExpanded((old) => ({ ...old, [key]: open }))
              }
            />
          ))}
        </ul>
      )}
    </section>
  );
}
