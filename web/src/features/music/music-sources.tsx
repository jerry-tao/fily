"use client";

import { useTranslation } from "@/i18n/provider";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RotateCw } from "lucide-react";
import { tasksQuery } from "@/features/dashboard/tasks";
import { BucketSources } from "@/features/settings/bucket-sources";
import { fetchResponse } from "@/lib/api-client";
import { libraryQuery, setSource, sourcesQuery } from "./api";

export function MusicSources() {
  const tr = useTranslation();
  const client = useQueryClient();
  const sources = useQuery(sourcesQuery);
  const tasks = useQuery({
    ...tasksQuery,
    staleTime: 0,
    refetchInterval: ({ state }) =>
      state.data?.some((task) => task.name === "indexMusic" && (task.running || task.pending))
        ? 3000
        : 10_000,
    select: (tasks) => tasks.find((task) => task.name === "indexMusic"),
  });
  const refresh = () => {
    void client.invalidateQueries({ queryKey: libraryQuery.queryKey });
    void client.invalidateQueries({ queryKey: tasksQuery.queryKey });
  };
  const save = useMutation({
    mutationFn: ({ id, enabled }: { id: number; enabled: boolean }) => setSource(id, enabled),
    onSuccess: async (updated) => {
      await client.cancelQueries({ queryKey: sourcesQuery.queryKey });
      client.setQueryData(sourcesQuery.queryKey, updated);
      refresh();
    },
  });
  const scan = useMutation({
    mutationFn: () => fetchResponse("/api/music/scan", { method: "POST" }),
    onSuccess: refresh,
  });
  const active = !!(tasks.data?.running || tasks.data?.pending);
  const paths = new Map<number, string[]>();
  for (const { bucketId, path } of sources.data ?? []) {
    const group = paths.get(bucketId) ?? [];
    group.push(path);
    paths.set(bucketId, group);
  }
  return (
    <BucketSources
      kind="音乐"
      sources={sources}
      save={save}
      selected={(id) => paths.has(id)}
      scope={(id) => {
        const dirs = paths.get(id);
        return dirs?.includes("/") ? undefined : dirs?.join(tr("、"));
      }}
    >
      {scan.error && <span role="alert" className="error-text">{tr.message(scan.error.message)}</span>}
      {!!sources.data?.length && (
        <button
          className="btn"
          aria-live="polite"
          disabled={save.isPending || scan.isPending || active}
          onClick={() => scan.mutate()}
        >
          <RotateCw size={15} />
          {tasks.data?.running ? tr("后台扫描中") : active || scan.isPending ? tr("扫描已排队") : tr("重新扫描")}
        </button>
      )}
    </BucketSources>
  );
}
