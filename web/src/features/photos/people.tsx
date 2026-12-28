"use client";

import { useTranslation } from "@/i18n/provider";
import { useIsMutating, useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { Users } from "lucide-react";
import { Avatar } from "./person-avatar";
import { Gallery } from "./photo-gallery";
import { Thumbnail } from "./photo-preview";
import { ReviewList, useMergeSuggestions } from "./merge-review";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import { jsonBody, request } from "@/lib/api-client";

import { peopleBase as base, usePeopleAction, usePeopleStatus } from "./people-api";
import { photoPersonUrl, photoQueueUrl, type PhotoQueue } from "./urls";

type Person = {
  samples: number[];
  id: number;
  name: string;
  count: number;
  ignored: boolean;
  cover: number;
  coverPhotoId: number;
  review: number;
};
type Member = { id: number; photoId: number; avatar: boolean; review: boolean };
function usePersonLabel() {
  const tr = useTranslation();
  return (p: Person) => p.name || tr("未命名人物 #{0}", p.id);
}
function PersonDetails({
  p,
  list,
  close,
  sources,
}: {
  p: Person;
  list: Person[];
  close: () => void;
  sources: number[];
}) {
  const tr = useTranslation();
  const label = usePersonLabel();
  const [name, setName] = useState(p.name);
  const [target, setTarget] = useState("");
  const [page, setPage] = useState(0);
  const action = usePeopleAction();
  const members = useQuery({
    queryKey: ["people", "members", sources, p.id, page],
    queryFn: ({ signal }) =>
      request<Member[]>(base + "/members/" + p.id + "?offset=" + page * 48, {
        signal,
      }),
  });
  const edit = (
    op: string,
    id: number,
    extra: Record<string, string | number> = {},
    dismiss = false,
  ) => {
    action.mutate(
      {
        path: "/actions",
        init: jsonBody("POST", { action: op, id, ...extra }),
      },
      {
        onSuccess: () => {
          if (dismiss) close();
        },
      },
    );
  };
  return (
    <Dialog className="people-dialog" title={label(p)} close={close} busy={action.isPending}>
      <div className="people-detail">
        <p>
          {tr("{0} 张照片", p.count)}{p.review > 0 && tr(" · {0} 张脸需要复核", p.review)}
        </p>
        <form
          className="people-row"
          onSubmit={(e) => {
            e.preventDefault();
            edit("name", p.id, { name: name.trim() }, true);
          }}
        >
          <label>
            {tr("姓名 ")}<input value={name} onChange={(e) => setName(e.target.value)} />
          </label>
          <button className="btn primary" disabled={action.isPending || !name.trim()}>
            {tr("保存姓名")}
          </button>
        </form>
        <div className="people-row">
          <select
            aria-label={tr("合并到人物")}
            value={target}
            onChange={(e) => setTarget(e.target.value)}
          >
            <option value="">{tr("选择合并目标")}</option>
            {list
              .filter((x) => x.id !== p.id && !x.ignored)
              .map((x) => (
                <option key={x.id} value={x.id}>
                  {label(x)}
                </option>
              ))}
          </select>
          <button
            className="btn"
            disabled={!target || action.isPending}
            onClick={() => edit("merge", p.id, { target: Number(target) }, true)}
          >
            {tr("合并到所选人物")}
          </button>
          <button
            className="btn"
            disabled={action.isPending}
            onClick={() => edit(p.ignored ? "restore" : "ignore", p.id, {}, true)}
          >
            {p.ignored ? tr("恢复显示") : tr("忽略此人")}
          </button>
        </div>
        {action.error && <p role="alert">{tr.message(action.error.message)}</p>}
        {members.isPending ? (
          <Loading />
        ) : members.isError ? (
          <QueryError error={members.error} retry={members.refetch} />
        ) : (
          <div className="people-samples">
            {members.data.map((m) => (
              <div className="people-sample" key={m.id}>
                <a
                  href={`/api/photos/liveview?id=${m.photoId}`}
                  target="_blank"
                  rel="noreferrer"
                  aria-label={tr("查看照片 {0}", m.photoId)}
                >
                  <Avatar id={m.avatar ? m.id : 0} />
                  <span>{tr("照片 #{0}", m.photoId)}</span>
                </a>
                {m.review && (
                  <button
                    className="btn"
                    disabled={action.isPending}
                    onClick={() => edit("confirm", m.id)}
                  >
                    {tr("确认归属")}
                  </button>
                )}
                <button
                  className="btn"
                  disabled={action.isPending}
                  onClick={() => edit("remove", m.id, { target: p.id })}
                >
                  {tr("移出这张脸")}
                </button>
                <button
                  className="btn"
                  disabled={action.isPending}
                  onClick={() => edit("rescan", m.photoId)}
                >
                  {tr("重新识别这张照片")}
                </button>
              </div>
            ))}
          </div>
        )}
        <div className="people-row">
          {page > 0 && (
            <button className="btn" onClick={() => setPage(page - 1)}>
              {tr("上一页")}
            </button>
          )}
          {members.data?.length === 48 && (
            <button className="btn" onClick={() => setPage(page + 1)}>
              {tr("下一页")}
            </button>
          )}
        </div>
      </div>
    </Dialog>
  );
}

function Unassigned({ sources, list }: { sources: number[]; list: Person[] }) {
  const tr = useTranslation();
  const label = usePersonLabel();
  const [page, setPage] = useState(0);
  const [choice, setChoice] = useState("");
  const [name, setName] = useState("");
  const action = usePeopleAction();
  const q = useQuery({
    queryKey: ["people", "unassigned", sources, page],
    queryFn: ({ signal }) => request<Member[]>(base + "/members/0?offset=" + page * 48, { signal }),
    refetchInterval: 10_000,
  });
  if (q.isPending) return <Loading />;
  if (q.isError) return <QueryError error={q.error} retry={q.refetch} />;
  return (
    <div className="people-detail">
      {q.data.length > 0 && (
        <div className="people-row">
          <label>
            {tr("将选中的脸归入")}{" "}
            <select value={choice} onChange={(e) => setChoice(e.target.value)}>
              <option value="">{tr("选择人物")}</option>
              <option value="new">{tr("新建人物")}</option>
              {list
                .filter((p) => !p.ignored)
                .map((p) => (
                  <option value={p.id} key={p.id}>
                    {label(p)}
                  </option>
                ))}
            </select>
          </label>
          {choice === "new" && (
            <input aria-label={tr("新人物姓名")} value={name} onChange={(e) => setName(e.target.value)} />
          )}
        </div>
      )}
      {action.error && <p role="alert">{tr.message(action.error.message)}</p>}
      <div className="people-samples">
        {q.data.map((m) => (
          <div className="people-sample" key={m.id}>
            <a href={`/api/photos/liveview?id=${m.photoId}`} target="_blank" rel="noreferrer">
              <Avatar id={m.avatar ? m.id : 0} />
              {tr("查看原图 #{0}", m.photoId)}
            </a>
            <button
              className="btn"
              disabled={action.isPending || !choice || (choice === "new" && !name.trim())}
              onClick={() =>
                action.mutate({
                  path: "/actions",
                  init: jsonBody("POST", {
                    action: "assign",
                    id: m.id,
                    target: choice === "new" ? 0 : Number(choice),
                    name,
                  }),
                })
              }
            >
              {tr("确认归属")}
            </button>
          </div>
        ))}
      </div>
      {!q.data.length && <p>{tr("此页没有待归类的人脸。")}</p>}
      <div className="people-row">
        {page > 0 && (
          <button className="btn" onClick={() => setPage(page - 1)}>
            {tr("上一页")}
          </button>
        )}
        {q.data.length === 48 && (
          <button className="btn" onClick={() => setPage(page + 1)}>
            {tr("下一页")}
          </button>
        )}
      </div>
    </div>
  );
}

const queues = [
  { key: "pending", title: "待命名" },
  { key: "merges", title: "合并建议" },
  { key: "unassigned", title: "待归类" },
  { key: "ignored", title: "已忽略" },
] as const;
type Queue = (typeof queues)[number]["key"];
export function People({
  sources,
  personId,
  queue: requestedQueue,
}: {
  sources: number[];
  personId: number | null;
  queue: PhotoQueue | null;
}) {
  const tr = useTranslation();
  const label = usePersonLabel();
  const router = useRouter();
  const list = useQuery({
    queryKey: ["people", "list", sources],
    queryFn: ({ signal }) => request<Person[]>(base + "/list", { signal }),
    refetchInterval: 10_000,
  });
  const status = usePeopleStatus();
  const suggestions = useMergeSuggestions(sources, !!status.data?.enabled);
  const busy = useIsMutating({ mutationKey: ["people", "edit"] }) > 0;
  const [editingId, setEditingId] = useState<number | null>(null);
  if (list.isPending) return <Loading />;
  if (list.isError) return <QueryError error={list.error} retry={list.refetch} />;

  const named = list.data.filter(p => p.name && !p.ignored);
  const pending = list.data.filter(p => !p.name && !p.ignored);
  const ignored = list.data.filter(p => p.ignored);
  const album = named.find(p => p.id === personId);
  const editing = list.data.find(p => p.id === editingId);
  const queue = queues.find(q => q.key === requestedQueue);
  function showQueue(next?: Queue, push = false) {
    const url = photoQueueUrl(next);
    if (push) router.push(url, { scroll: false });
    else router.replace(url, { scroll: false });
  }
  function queueLabel(key: Queue, title: string) {
    if (key === "pending") return tr("待命名（{0}）", pending.length);
    if (key === "merges" && suggestions.data) return tr("合并建议（{0}）", suggestions.data.length);
    return title;
  }

  return (
    <>
      {album ? (
        <Gallery
          key={album.id}
          sources={sources}
          selection={{ kind: "person", key: String(album.id), name: album.name }}
          back={() => router.push(photoQueueUrl(), { scroll: false })}
          action={<button className="btn" onClick={() => setEditingId(album.id)}>{tr("管理人物")}</button>}
        />
      ) : (
        <section className="panel photo-panel">
          <div className="panel-bar">
            <h2>{tr("已命名人物")}</h2>
            <div className="people-row">
              <button className="btn" onClick={() => showQueue("pending", true)}>{queueLabel("pending", tr("待命名"))}</button>
              <button className="btn" onClick={() => showQueue("merges", true)}>{queueLabel("merges", tr("合并建议"))}</button>
            </div>
          </div>
          {named.length ? (
            <div className="photo-grid photo-group-grid">
              {named.map(p => (
                <Link key={p.id} className="photo-tile photo-group" href={photoPersonUrl(p.id)}>
                  <span className="photo-frame"><Thumbnail photo={{ id: p.coverPhotoId, video: false }} /></span>
                  <span className="photo-group-caption"><strong>{p.name}</strong><span>{tr("{0} 张照片", p.count)}</span></span>
                </Link>
              ))}
            </div>
          ) : (
            <div className="empty compact">
              <Users size={30} />
              <h3>{tr("暂无已命名人物")}</h3>
              {pending.length > 0 && <p>{tr("在「待命名」中为人物取名后，即可浏览其照片。")}</p>}
            </div>
          )}
        </section>
      )}
      {editing ? (
        <PersonDetails key={editing.id} p={editing} list={list.data} sources={sources} close={() => setEditingId(null)} />
      ) : queue && (
        <Dialog title={tr("整理人物")} className="people-dialog" busy={busy} close={() => showQueue()}>
          <div className="photo-views review-tabs" role="group" aria-label={tr("整理类别")}>
            {queues.map(({ key, title }) => (
              <button key={key} disabled={busy} aria-pressed={key === queue.key} onClick={() => showQueue(key)}>
                {queueLabel(key, tr(title))}
              </button>
            ))}
          </div>
          {queue.key === "merges" ? (
            <ReviewList sources={sources} />
          ) : queue.key === "unassigned" ? (
            <Unassigned sources={sources} list={list.data} />
          ) : (
            <div className="people-grid">
              {(queue.key === "pending" ? pending : ignored).map(p => (
                <button key={p.id} className="people-card" onClick={() => setEditingId(p.id)}>
                  <Avatar id={p.cover} />
                  {p.samples.length > 1 && (
                    <span className="people-examples">
                      {p.samples.filter(id => id !== p.cover).map(id => <Avatar key={id} id={id} />)}
                    </span>
                  )}
                  <strong>{label(p)}</strong>
                  <span>{tr("{0} 张照片", p.count)}</span>
                </button>
              ))}
              {!(queue.key === "pending" ? pending : ignored).length && <p>{queue.key === "pending" ? tr("没有待命名的人物。") : tr("没有已忽略的人物。")}</p>}
            </div>
          )}
        </Dialog>
      )}
    </>
  );
}
