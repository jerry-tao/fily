"use client";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { tasksQuery } from "@/features/dashboard/tasks";
import { BucketSources } from "@/features/settings/bucket-sources";
import { setSource, sourcesQuery } from "./api";

export function PhotoSources() {
  const client = useQueryClient();
  const sources = useQuery(sourcesQuery);

  return (
    <BucketSources
      kind="照片"
      sources={sources}
      setSource={setSource}
      refresh={() => Promise.all([
        client.invalidateQueries({ queryKey: sourcesQuery.queryKey }),
        client.invalidateQueries({ queryKey: ["photo-library"] }),
        client.invalidateQueries({ queryKey: ["people"] }),
        client.invalidateQueries({ queryKey: tasksQuery.queryKey }),
      ])}
      selected={(id) => sources.data?.includes(id) ?? false}
    />
  );
}
