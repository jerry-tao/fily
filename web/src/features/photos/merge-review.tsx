"use client";

import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Loading, QueryError } from "@/components/workspace";
import { request, jsonBody } from "@/lib/api-client";
import { Avatar } from "./person-avatar";
import { usePeopleAction, usePeopleStatus } from "./people-api";

type Candidate = {
  id: number;
  name: string;
  samples: { id: number; photoId: number }[];
};
type Suggestion = { target: Candidate; source: Candidate };
const title = (p: Candidate) => p.name ? `${p.name} (#${p.id})` : `人物 #${p.id}`;

export function useMergeSuggestions(sources: number[], scanning: boolean) {
  return useQuery({
    queryKey: ["people", "merge-suggestions", sources],
    queryFn: ({ signal }) => request<Suggestion[]>("/api/photos/people/suggestions", { signal }),
    enabled: sources.length > 0,
    staleTime: 15_000,
    refetchInterval: scanning ? 30_000 : false,
  });
}

export function ReviewList({ sources }: { sources: number[] }) {
  const status = usePeopleStatus();
  const suggestions = useMergeSuggestions(sources, !!status.data?.enabled);
  const action = usePeopleAction();
  const [message, setMessage] = useState("");
  function decide(s: Suggestion, merge: boolean) {
    setMessage("");
    action.mutate({
      path: "/actions",
      init: jsonBody("POST", { action: merge ? "confirm-merge" : "dismiss-merge", id: s.source.id, target: s.target.id }),
    }, {
      onSuccess: () => setMessage(merge ? `已将${title(s.source)}并入${title(s.target)}。` : "已标记为不同人物。"),
      onError: () => { void suggestions.refetch(); },
    });
  }
  if (!sources.length) return <p>请先在照片页选择来源。</p>;
  if (suggestions.isPending) return <Loading />;
  if (suggestions.isError) return <QueryError error={suggestions.error} retry={suggestions.refetch} />;
  return <section className="panel people-panel">
    {message && <p role="status">{message}</p>}
    {action.error && <p role="alert">{action.error.message}</p>}
    {!suggestions.data.length && <p>当前没有待确认的合并建议。</p>}
    {suggestions.data.map(s => <article className="merge-proposal" key={s.target.id + "-" + s.source.id}>
      <div className="merge-comparison">
        {[s.target, s.source].map(p => <div key={p.id}>
          <strong>{title(p)}</strong>
          <div className="merge-portraits">{p.samples.map(sample =>
            <a key={sample.id} href={`/api/photos/liveview?id=${sample.photoId}`} target="_blank" rel="noreferrer"
               aria-label={`打开${title(p)}的原图 #${sample.photoId}`}><Avatar id={sample.id} /></a>
          )}</div>
        </div>)}
      </div>
      <div className="people-row">
        <button className="btn primary" disabled={action.isPending} onClick={() => decide(s, true)}>确认并入{title(s.target)}</button>
        <button className="btn" disabled={action.isPending} onClick={() => decide(s, false)}>不同人物</button>
      </div>
    </article>)}
  </section>;
}
