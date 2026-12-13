"use client";

import { useTranslation } from "@/i18n/provider";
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
  const tr = useTranslation();
  const title = (p: Candidate) => p.name ? `${p.name} (#${p.id})` : tr("人物 #{0}", p.id);
  const status = usePeopleStatus();
  const suggestions = useMergeSuggestions(sources, !!status.data?.enabled);
  const action = usePeopleAction();
  const [decision, setDecision] = useState<{ merge: boolean; pair: Suggestion }>();
  function decide(s: Suggestion, merge: boolean) {
    setDecision(undefined);
    action.mutate({
      path: "/actions",
      init: jsonBody("POST", { action: merge ? "confirm-merge" : "dismiss-merge", id: s.source.id, target: s.target.id }),
    }, {
      onSuccess: () => setDecision({ merge, pair: s }),
      onError: () => { void suggestions.refetch(); },
    });
  }
  if (!sources.length) return <p>{tr("请先在照片页选择来源。")}</p>;
  if (suggestions.isPending) return <Loading />;
  if (suggestions.isError) return <QueryError error={suggestions.error} retry={suggestions.refetch} />;
  return <section className="panel people-panel">
    {decision && <p role="status">{decision.merge
      ? tr("已将{0}并入{1}。", title(decision.pair.source), title(decision.pair.target))
      : tr("已标记为不同人物。")}</p>}
    {action.error && <p role="alert">{tr.message(action.error.message)}</p>}
    {!suggestions.data.length && <p>{tr("当前没有待确认的合并建议。")}</p>}
    {suggestions.data.map(s => <article className="merge-proposal" key={s.target.id + "-" + s.source.id}>
      <div className="merge-comparison">
        {[s.target, s.source].map(p => <div key={p.id}>
          <strong>{title(p)}</strong>
          <div className="merge-portraits">{p.samples.map(sample =>
            <a key={sample.id} href={`/api/photos/liveview?id=${sample.photoId}`} target="_blank" rel="noreferrer"
               aria-label={tr("打开{0}的原图 #{1}", title(p), sample.photoId)}><Avatar id={sample.id} /></a>
          )}</div>
        </div>)}
      </div>
      <div className="people-row">
        <button className="btn primary" disabled={action.isPending} onClick={() => decide(s, true)}>{tr("确认并入{0}", title(s.target))}</button>
        <button className="btn" disabled={action.isPending} onClick={() => decide(s, false)}>{tr("不同人物")}</button>
      </div>
    </article>)}
  </section>;
}
