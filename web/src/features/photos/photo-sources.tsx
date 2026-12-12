"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BucketSources } from "@/features/settings/bucket-sources";
import { setSource, sourcesQuery } from "./api";

export function PhotoSources() {
  const client = useQueryClient();
  const sources = useQuery(sourcesQuery);
  const save = useMutation({
    mutationFn: ({ id, enabled }: { id: number; enabled: boolean }) => setSource(id, enabled),
    onSuccess: async (ids) => {
      await client.cancelQueries({ queryKey: sourcesQuery.queryKey });
      client.setQueryData(sourcesQuery.queryKey, ids);
      await Promise.all([
        client.invalidateQueries({ queryKey: ["photo-library"] }),
        client.invalidateQueries({ queryKey: ["people"] }),
      ]);
    },
  });

  return (
    <BucketSources
      kind="照片"
      sources={sources}
      save={save}
      selected={(id) => sources.data?.includes(id) ?? false}
    />
  );
}
