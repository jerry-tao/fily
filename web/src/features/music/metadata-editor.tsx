"use client";

import { useTranslation } from "@/i18n/provider";
import { useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import {
  applyMetadata,
  coverUrl,
  trackTitle,
  libraryQuery,
  previewMetadata,
  saveAlbumCover,
  scrapeMusicFetch,
  scrapeMusicSearch,
  splitAlbumArtists,
  tagLabels,
  useCollection,
  type Changes,
  type EditResult,
  type Preview,
  type ScrapeCandidate,
  type TagKey,
  type Track,
} from "./api";

type Props = {
  items: Track[];
  album: boolean;
  close: (message?: string | number, nextGroup?: string) => void;
};
const keys = Object.keys(tagLabels) as TagKey[];
const albumFieldKeys: TagKey[] = ["album", "albumArtist", "year", "genre"];
const trackFieldKeys = ["trackNumber", "title", "artist"] as const;
type TrackFieldKey = (typeof trackFieldKeys)[number];
type TrackDraftMap = Record<string, Partial<Record<TrackFieldKey, string | null>>>;

export function MetadataEditor({ items, album, close }: Props) {
  const tr = useTranslation();
  const client = useQueryClient();
  const label = (v?: string | null) => v || tr("未填写");
  const coll = useCollection();
  const [draft, setDraft] = useState<Changes>({});
  const [trackDrafts, setTrackDrafts] = useState<TrackDraftMap>({});
  const [trackSuggestions, setTrackSuggestions] = useState<TrackDraftMap | null>(
    null,
  );
  const [results, setResults] = useState<Record<string, EditResult>>({});
  const [choices, setChoices] = useState<Record<string, "mine" | "disk">>({});
  const [writeSource, setWriteSource] = useState(false);
  const [coverUrlInput, setCoverUrlInput] = useState("");
  const [coverDataUrl, setCoverDataUrl] = useState("");
  const [coverError, setCoverError] = useState("");
  const [showCandidates, setShowCandidates] = useState(false);
  const [searchTitle, setSearchTitle] = useState(
    album
      ? items[0]?.album || ""
      : items[0]?.generatedTitle
        ? ""
        : items[0]?.title || "",
  );
  const [searchArtist, setSearchArtist] = useState(
    album
      ? items[0]?.albumArtist || items[0]?.artist || ""
      : items[0]?.artist || "",
  );
  const ids = [...new Set(items.map((t) => t.id))];
  const preview = useQuery({
    queryKey: ["metadata-preview", album, ids],
    queryFn: ({ signal }) => previewMetadata(ids, album, signal),
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  });
  const save = useMutation({ mutationFn: applyMetadata, retry: false });
  const coverSave = useMutation({ mutationFn: saveAlbumCover, retry: false });
  const scrapeSearch = useMutation({
    mutationFn: scrapeMusicSearch,
    retry: false,
  });
  const scrapeFetch = useMutation({
    mutationFn: scrapeMusicFetch,
    retry: false,
  });
  const busy =
    save.isPending ||
    coverSave.isPending ||
    preview.isRefetching ||
    scrapeFetch.isPending;

  const all = preview.data || [];
  const editable = all.filter((p) => p.values);
  const fields = (album ? albumFieldKeys : keys).filter((k) =>
    editable.some((p) => p.values?.[k] !== undefined),
  );
  const common = (k: TagKey) => new Set(editable.map((p) => p.values?.[k]));
  const completed = Object.values(results).filter((r) => r.tracks).length;
  const trackMap = new Map(items.map((t) => [t.id, t]));
  const fileName = (t?: Track) => t?.path.split("/").pop() || t?.path;
  const sharedTrackArtist = (() => {
    const artists = new Set(items.map((t) => t.artist.trim()).filter(Boolean));
    return artists.size === 1 ? [...artists][0] : "";
  })();
  const trackLabel = (p: Preview) => {
    const t = trackMap.get(p.trackId);
    if (!t) return p.trackId;
    const base = fileName(t) || p.trackId;
    const title = trackTitle(t, tr);
    return title && title !== base ? `${title} · ${base}` : base;
  };

  function trackValue(trackId: string, key: TrackFieldKey) {
    const manual = trackDrafts[trackId]?.[key];
    return manual !== undefined ? manual : trackSuggestions?.[trackId]?.[key];
  }

  function proposedValue(trackId: string, key: TagKey) {
    if (album && (key === "trackNumber" || key === "title" || key === "artist")) {
      return trackValue(trackId, key);
    }
    const value = draft[key];
    if (key === "albumArtist" && typeof value === "string") {
      return splitAlbumArtists(value).join("; ") || undefined;
    }
    return value;
  }

  const editFields = album ? [...fields, ...trackFieldKeys] : fields;
  function diff(p: Preview) {
    const changes: Changes = {};
    const result = results[p.trackId];
    if (!p.values || result?.tracks) return changes;
    for (const k of editFields) {
      const v = proposedValue(p.trackId, k);
      if (
        v === undefined ||
        p.values[k] === undefined ||
        (k === "albumArtist"
          ? splitAlbumArtists(p.values[k]).join("; ")
          : p.values[k]) === (v ?? "")
      )
        continue;
      if (result?.conflicts?.includes(k) && choices[p.trackId + k] !== "mine")
        continue;
      changes[k] = v;
    }
    return changes;
  }

  const pending = editable.filter((p) => !results[p.trackId]?.tracks);
  const unresolved = pending.some((p) =>
    results[p.trackId]?.conflicts?.some(
      (k) =>
        proposedValue(p.trackId, k) !== undefined && !choices[p.trackId + k],
    ),
  );
  const patches = pending
    .map((p) => ({
      trackId: p.trackId,
      base: results[p.trackId]?.current?.base || p.base,
      changes: diff(p),
    }))
    .filter((x) => Object.keys(x.changes).length > 0);
  const affected = patches.length;
  const invalid =
    fields.some((k) => {
      const v = draft[k];
      return (
        typeof v === "string" &&
        !v.trim() &&
        [...common(k)].some((value) => !!value)
      );
    }) ||
    (album &&
      editable.some((p) =>
        trackFieldKeys.some((k) => {
          const v = trackValue(p.trackId, k);
          return typeof v === "string" && !v.trim() && !!p.values?.[k];
        }),
      ));
  const keepDisk =
    !unresolved &&
    !patches.length &&
    pending.some((p) =>
      results[p.trackId]?.conflicts?.some(
        (k) => choices[p.trackId + k] === "disk",
      ),
    );

  function update(k: TagKey, value?: string | null) {
    setDraft((old) => ({ ...old, [k]: value }));
    setChoices((old) =>
      Object.fromEntries(Object.entries(old).filter(([id]) => !id.endsWith(k))),
    );
  }

  function updateTrack(trackId: string, k: TrackFieldKey, value?: string | null) {
    setTrackDrafts((old) => ({
      ...old,
      [trackId]: { ...old[trackId], [k]: value },
    }));
    setChoices((old) => {
      const next = { ...old };
      delete next[trackId + k];
      return next;
    });
  }

  function runScrapeSearch() {
    const kind = album ? "album" : "track";
    const titleVal = searchTitle.trim();
    const artistVal = searchArtist.trim();
    setShowCandidates(true);
    scrapeSearch.mutate({
      trackId: items[0]?.id,
      kind,
      ...(album
        ? {
            album: titleVal || undefined,
            albumArtist: artistVal || undefined,
          }
        : {
            title: titleVal || undefined,
            artist: artistVal || undefined,
          }),
    });
  }

  async function applyCandidate(candidate: ScrapeCandidate) {
    try {
      const meta = await scrapeFetch.mutateAsync({
        providerId: candidate.providerId,
        id: candidate.id,
        kind: album ? "album" : "track",
        externalIds: candidate.externalIds,
        localTracks: album
          ? editable.map((p) => ({
              trackId: p.trackId,
              title: p.values?.title || (p.cue ? undefined : p.fallback?.title),
              fileName: p.cue ? undefined : fileName(trackMap.get(p.trackId)),
            }))
          : undefined,
      });
      const mapped: Partial<Record<TagKey, string>> = {
        title: meta.title,
        artist: meta.artist,
        album: meta.album,
        albumArtist: meta.albumArtist,
        year: meta.year,
        genre: meta.genres?.[0],
      };
      setDraft((old) => {
        const next = { ...old };
        for (const k of fields) {
          const val = mapped[k]?.trim();
          if (val) next[k] = val;
        }
        return next;
      });
      if (album && meta.artworks?.[0]?.url) {
        setCoverUrlInput(meta.artworks[0].url);
        setCoverDataUrl("");
        setCoverError("");
      }
      if (album) {
        const suggestions: TrackDraftMap = {};
        for (const p of editable) {
          const index = meta.trackMatches?.[p.trackId];
          const matched = index === undefined ? undefined : meta.tracks?.[index];
          if (!matched) continue;
          suggestions[p.trackId] = {
            trackNumber: matched.number > 0 ? String(matched.number) : undefined,
            title: matched.title.trim() || undefined,
            artist: matched.artist?.trim() || undefined,
          };
        }
        setTrackSuggestions(suggestions);
      }
      setChoices({});
      setShowCandidates(false);
    } catch {
      /* Mutation state surfaces the error in the scrape panel. */
    }
  }

  const hasCoverChange = album && !!(coverDataUrl || coverUrlInput.trim());
  const previewCoverSrc =
    coverDataUrl ||
    coverUrlInput.trim() ||
    (items[0] ? coverUrl(items[0]) : undefined);

  function handleCoverFile(file?: File) {
    if (!file) return;
    if (file.size > 10 * 1024 * 1024) {
      setCoverError(tr("封面图片不能超过 10 MB"));
      return;
    }
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === "string") {
        setCoverDataUrl(reader.result);
        setCoverUrlInput("");
        setCoverError("");
      }
    };
    reader.onerror = () => setCoverError(tr("无法读取所选图片"));
    reader.readAsDataURL(file);
  }

  async function write() {
    if ((!patches.length && !hasCoverChange) || invalid || busy || unresolved)
      return;
    try {
      let allTextOk = true;
      let savedCount = 0;
      let nextGroup: string | undefined;
      if (patches.length > 0) {
        const payload = writeSource
          ? patches.map((p) => ({ ...p, writeSource: true }))
          : patches;
        const response = await save.mutateAsync(payload);
        setResults((old) => ({
          ...old,
          ...Object.fromEntries(response.map((r) => [r.trackId, r])),
        }));
        setChoices({});
        const tracks = new Map(
          response.flatMap((r) => r.tracks ?? []).map((t) => [t.id, t]),
        );
        if (tracks.size) {
          nextGroup = tracks.values().next().value?.group;
          await client.cancelQueries({ queryKey: libraryQuery.queryKey });
          client.setQueryData(
            libraryQuery.queryKey,
            (old) =>
              old && {
                ...old,
                tracks: old.tracks.map((t) => tracks.get(t.id) ?? t),
              },
          );
          if ([...tracks.keys()].some((id) => coll.data.edits?.[id])) {
            coll.save((c) => {
              const edits = { ...c.edits };
              for (const r of response) {
                const patch = patches.find((x) => x.trackId === r.trackId);
                for (const t of r.tracks ?? []) {
                  if (!edits[t.id] || (!album && t.id !== r.trackId)) continue;
                  const next = { ...edits[t.id] };
                  for (const k of ["title", "artist", "album", "albumArtist", "year", "genre"] as const)
                    if (patch?.changes[k] !== undefined) delete next[k];
                  edits[t.id] = next;
                }
              }
              return { ...c, edits };
            });
          }
        }
        allTextOk =
          response.every((r) => r.tracks) && response.length === patches.length;
        savedCount = completed + response.length;
      }
      if (hasCoverChange && allTextOk) {
        await coverSave.mutateAsync({
          trackId: items[0].id,
          dataUrl: coverDataUrl || undefined,
          url: coverDataUrl ? undefined : coverUrlInput.trim(),
        });
      }
      void client.invalidateQueries({ queryKey: libraryQuery.queryKey });
      if (allTextOk) {
        close(savedCount || "已更新专辑信息。", nextGroup);
      }
    } catch {
      /* The mutation retains the error and the draft. */
    }
  }

  return (
    <Dialog
      title={album ? tr("编辑专辑信息") : tr("编辑曲目信息")}
      busy={busy}
      className="metadata-dialog"
      close={() => close(completed || undefined)}
    >
      {preview.isPending ? (
        <Loading />
      ) : preview.isError ? (
        <QueryError error={preview.error} retry={preview.refetch} />
      ) : (
        <div className="form">
          <div>
            <strong>
              {album ? tr("{0} 首曲目", items.length) : trackTitle(items[0], tr)}
            </strong>
            {!album && items[0] && (
              <small>{items[0].bucket + items[0].path}</small>
            )}
            {album && (
              <small>
                {tr("未修改的字段会保留各自原值。更改专辑名或专辑艺术家可能改变分组。")}
              </small>
            )}
          </div>

          <div className="scrape-panel">
            <div className="scrape-bar">
              <input
                value={searchTitle}
                disabled={scrapeSearch.isPending || scrapeFetch.isPending}
                placeholder={album ? tr("专辑名") : tr("曲名")}
                onChange={(e) => setSearchTitle(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") {
                    e.preventDefault();
                    runScrapeSearch();
                  }
                }}
              />
              <input
                value={searchArtist}
                disabled={scrapeSearch.isPending || scrapeFetch.isPending}
                placeholder={album ? tr("专辑艺术家") : tr("曲目艺术家")}
                onChange={(e) => setSearchArtist(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") {
                    e.preventDefault();
                    runScrapeSearch();
                  }
                }}
              />
              <button
                type="button"
                className="btn"
                disabled={scrapeSearch.isPending || scrapeFetch.isPending}
                onClick={runScrapeSearch}
              >
                {scrapeSearch.isPending ? tr("正在搜索…") : tr("在线识别")}
              </button>
            </div>
            {showCandidates && (
              <>
                {scrapeSearch.error && (
                  <small role="alert" className="error-text">
                    {tr.message(scrapeSearch.error.message)}
                  </small>
                )}
                {scrapeSearch.data?.candidates.length === 0 &&
                  scrapeSearch.data?.errors &&
                  Object.keys(scrapeSearch.data.errors).length > 0 && (
                    <small role="alert" className="error-text">
                      {tr(
                        "部分数据源查询失败：{0}",
                        Object.entries(scrapeSearch.data.errors)
                          .map(([id, msg]) => `${id}: ${msg}`)
                          .join("；"),
                      )}
                    </small>
                  )}
                {scrapeFetch.error && (
                  <small role="alert" className="error-text">
                    {tr.message(scrapeFetch.error.message)}
                  </small>
                )}
                {scrapeSearch.data &&
                  (scrapeSearch.data.candidates.length === 0 ? (
                    !scrapeSearch.data.errors ||
                    Object.keys(scrapeSearch.data.errors).length === 0 ? (
                      <small>{tr("未找到匹配结果，请调整关键词后重试。")}</small>
                    ) : null
                  ) : (
                    <div className="scrape-list">
                      {scrapeSearch.data.candidates.map((c) => (
                        <div
                          key={c.providerId + ":" + c.id}
                          className="scrape-item"
                        >
                          <div className="scrape-item-info">
                            <strong>{c.title}</strong>
                            <small>
                              {[
                                c.providerId,
                                c.subtitle,
                                c.year,
                                c.score ? Math.round(c.score * 100) + "%" : "",
                              ]
                                .filter(Boolean)
                                .join(" · ")}
                            </small>
                          </div>
                          <button
                            type="button"
                            className="btn"
                            disabled={scrapeFetch.isPending}
                            onClick={() => applyCandidate(c)}
                          >
                            {scrapeFetch.isPending ? tr("加载中…") : tr("采用")}
                          </button>
                        </div>
                      ))}
                    </div>
                  ))}
              </>
            )}
          </div>

          {album && (
            <div className="metadata-cover">
              <div className="metadata-cover-thumb">
                {previewCoverSrc ? (
                  // eslint-disable-next-line @next/next/no-img-element
                  <img src={previewCoverSrc} alt={tr("专辑封面")} />
                ) : (
                  <span>{tr("无封面")}</span>
                )}
              </div>
              <div className="metadata-cover-controls">
                <label htmlFor="album-cover-url">{tr("专辑封面")}</label>
                <input
                  id="album-cover-url"
                  disabled={busy}
                  value={coverUrlInput}
                  placeholder={tr("输入封面图片链接，或点击在线识别自动填入")}
                  onChange={(e) => {
                    setCoverUrlInput(e.target.value);
                    setCoverDataUrl("");
                    setCoverError("");
                  }}
                />
                <div className="inline-actions">
                  <label className="btn">
                    {tr("选择本地图片")}
                    <input
                      type="file"
                      accept="image/jpeg,image/png,image/webp"
                      hidden
                      disabled={busy}
                      onChange={(e) => {
                        handleCoverFile(e.target.files?.[0]);
                        e.target.value = "";
                      }}
                    />
                  </label>
                  {hasCoverChange && (
                    <button
                      type="button"
                      className="btn"
                      disabled={busy}
                      onClick={() => {
                        setCoverUrlInput("");
                        setCoverDataUrl("");
                        setCoverError("");
                      }}
                    >
                      {tr("撤销封面")}
                    </button>
                  )}
                </div>
                {(coverError || coverSave.error) && (
                  <small role="alert" className="error-text">
                    {coverError || tr.message(coverSave.error!.message)}
                  </small>
                )}
              </div>
            </div>
          )}

          {fields.map((k) => {
            const initial = editable[0]?.values?.[k] ?? "";
            const mixed = common(k).size > 1;
            const rawFallback = editable[0]?.fallback?.[k];
            const fallback =
              k === "title" && editable[0]?.cue && rawFallback
                ? tr.message(rawFallback)
                : rawFallback || (k === "albumArtist" ? sharedTrackArtist : "");
            const value =
              draft[k] === undefined
                ? mixed
                  ? ""
                  : initial
                : (draft[k] ?? "");
            const artistRows = k === "albumArtist"
              ? typeof draft[k] === "string"
                ? value.split(";")
                : splitAlbumArtists(value)
              : [];
            const updateArtistRows = (rows: string[]) =>
              update(k, rows.length ? rows.join(";") : null);
            return (
              <div key={k} className="metadata-field">
                <label htmlFor={"tag-" + k}>{tr(tagLabels[k])}</label>
                <div>
                  {draft[k] !== undefined && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => update(k)}
                    >
                      {tr("撤销")}
                    </button>
                  )}
                  {(initial || mixed) && draft[k] !== null && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => update(k, null)}
                    >
                      {tr("删除标签")}
                    </button>
                  )}
                </div>
                {k === "albumArtist" && draft[k] !== null ? (
                  <>
                    {(artistRows.length ? artistRows : [""]).map((name, index) => (
                      <div className="metadata-artist-row" key={index}>
                        <input
                          id={index === 0 ? "tag-albumArtist" : undefined}
                          aria-label={tr("专辑艺术家 {0}", index + 1)}
                          disabled={busy}
                          value={name}
                          maxLength={1024}
                          placeholder={index === 0
                            ? mixed
                              ? tr("多个值，默认保留")
                              : fallback
                                ? tr("默认显示 ") + fallback
                                : tr("未填写")
                            : tr("未填写")}
                          onChange={(e) => {
                            const rows = artistRows.length ? [...artistRows] : [""];
                            rows[index] = e.target.value.replaceAll("；", ";");
                            updateArtistRows(rows);
                          }}
                        />
                        {artistRows.length > 0 && (
                          <button
                            type="button"
                            disabled={busy}
                            aria-label={tr("移除专辑艺术家 {0}", index + 1)}
                            onClick={() => updateArtistRows(artistRows.filter((_, i) => i !== index))}
                          >
                            {tr("移除")}
                          </button>
                        )}
                      </div>
                    ))}
                    <div className="metadata-artist-row">
                      <button
                        type="button"
                        disabled={busy || !artistRows.at(-1)?.trim()}
                        onClick={() => updateArtistRows([...artistRows, ""])}
                      >
                        {tr("添加专辑艺术家")}
                      </button>
                    </div>
                  </>
                ) : (
                  <input
                    id={"tag-" + k}
                    disabled={busy || draft[k] === null}
                    value={value}
                    maxLength={1024}
                    placeholder={
                      draft[k] === null
                        ? tr("将删除此标签")
                        : mixed
                          ? tr("多个值，默认保留")
                          : fallback
                            ? tr("默认显示 ") + fallback
                            : tr("未填写")
                    }
                    onChange={(e) => update(k, e.target.value)}
                  />
                )}
                {draft[k] !== undefined && (
                  <small>
                    {mixed ? tr("原值各不相同") : tr("原值 ") + label(initial)}
                    {draft[k] === null && fallback
                      ? tr(" · 删除后显示 ") + fallback
                      : ""}
                  </small>
                )}
              </div>
            );
          })}

          {album && editable.length > 0 && (
            <div className="metadata-tracks-section">
              <div className="metadata-tracks-header">
                <strong>{tr("曲目列表")}</strong>
                <small>{tr("轨号 / 曲名 / 曲目艺术家")}</small>
              </div>
              {trackSuggestions && (
                <small role="status">
                  {tr(
                    "按曲名或文件名匹配了 {0}/{1} 首。请核对文件名和待保存标签。",
                    Object.keys(trackSuggestions).length,
                    editable.length,
                  )}
                </small>
              )}
              <div className="metadata-tracks">
                {editable.map((p) => {
                  const local = trackMap.get(p.trackId);
                  const name = fileName(local) || p.trackId;
                  const stored = results[p.trackId]?.tracks;
                  const saved = stored?.find((t) => t.id === p.trackId);
                  const savedValues = saved && {
                    trackNumber: saved.number > 0 ? String(saved.number) : "",
                    title: saved.generatedTitle ? "" : saved.title,
                    artist: saved.artist,
                  };
                  const changed = trackFieldKeys.some((key) => {
                    const value = trackValue(p.trackId, key);
                    return value !== undefined && (value ?? "") !== p.values?.[key];
                  });
                  const fallback = {
                    trackNumber: tr("未填写"),
                    title:
                      (p.cue && p.fallback?.title
                        ? tr.message(p.fallback.title)
                        : p.fallback?.title) || tr("曲名"),
                    artist:
                      p.fallback?.artist || sharedTrackArtist || tr("曲目艺术家"),
                  };
                  return (
                    <div
                      key={p.trackId}
                      className="metadata-track-row"
                      role="group"
                      aria-label={name}
                    >
                      <div className="metadata-track-file">
                        <strong title={local ? local.bucket + local.path : undefined}>
                          {name}
                        </strong>
                        {trackSuggestions && !trackSuggestions[p.trackId] && (
                          <small>{tr("待手动核对")}</small>
                        )}
                      </div>
                      {changed && (
                        <small className="metadata-track-original">
                          {tr(
                            "原标签 {0} / {1} / {2}",
                            label(p.values?.trackNumber),
                            label(p.values?.title),
                            label(p.values?.artist),
                          )}
                        </small>
                      )}
                      {trackFieldKeys.map((key) => {
                        const proposed = trackValue(p.trackId, key);
                        const value = proposed === undefined ? p.values?.[key] : proposed;
                        return (
                          <input
                            key={key}
                            aria-label={tr(tagLabels[key])}
                            disabled={busy || !!stored}
                            value={savedValues?.[key] ?? value ?? ""}
                            maxLength={key === "trackNumber" ? 16 : 1024}
                            placeholder={fallback[key]}
                            onChange={(e) => updateTrack(p.trackId, key, e.target.value)}
                          />
                        );
                      })}
                    </div>
                  );
                })}
              </div>
            </div>
          )}

          {(all.some((p) => p.error) ||
            Object.values(results).some(
              (r) => r.error || (r.conflicts && r.conflicts.length > 0),
            )) && (
            <div className="metadata-files">
              {all
                .filter((p) => {
                  const r = results[p.trackId];
                  return (
                    !!p.error ||
                    !!r?.error ||
                    (r?.conflicts && r.conflicts.length > 0)
                  );
                })
                .map((p) => {
                  const result = results[p.trackId];
                  const failed = p.error || result?.error;
                  return (
                    <div key={p.trackId}>
                      <strong>{trackLabel(p)}</strong>
                      {failed && (
                        <small role="alert" className="error-text">
                          {tr.message(failed)}
                        </small>
                      )}
                      {result?.conflicts
                        ?.filter((k) => proposedValue(p.trackId, k) !== undefined)
                        .map((k) => (
                          <div className="metadata-conflict" key={k}>
                            <strong>
                              {tr("{0}发生冲突", tr(tagLabels[k]))}
                            </strong>
                            <small>
                              {tr("打开时　")}
                              {label(p.values?.[k])}
                            </small>
                            <small>
                              {tr("磁盘当前值　")}
                              {label(result.current?.values?.[k])}
                            </small>
                            <small>
                              {tr("我的修改　")}
                              {proposedValue(p.trackId, k) ?? tr("删除")}
                            </small>
                            <div className="inline-actions">
                              <button
                                type="button"
                                disabled={busy}
                                className="btn"
                                aria-pressed={
                                  choices[p.trackId + k] === "disk"
                                }
                                onClick={() =>
                                  setChoices((old) => ({
                                    ...old,
                                    [p.trackId + k]: "disk",
                                  }))
                                }
                              >
                                {tr("保留磁盘值")}
                              </button>
                              <button
                                type="button"
                                disabled={busy}
                                className="btn"
                                aria-pressed={
                                  choices[p.trackId + k] === "mine"
                                }
                                onClick={() =>
                                  setChoices((old) => ({
                                    ...old,
                                    [p.trackId + k]: "mine",
                                  }))
                                }
                              >
                                {tr("使用我的修改")}
                              </button>
                            </div>
                          </div>
                        ))}
                    </div>
                  );
                })}
            </div>
          )}

          {invalid && (
            <small className="error-text">
              {tr("要清空字段，请选择「删除标签」。")}
            </small>
          )}
          {(all.some((p) => p.error) ||
            Object.values(results).some((r) => r.error && !r.conflicts)) && (
            <button
              type="button"
              className="btn"
              disabled={busy || preview.isFetching}
              onClick={async () => {
                const latest = await preview.refetch();
                if (latest.isSuccess) {
                  setResults((old) =>
                    Object.fromEntries(
                      Object.entries(old).filter(([, r]) => r.tracks),
                    ),
                  );
                  setChoices({});
                }
              }}
            >
              {tr("重新读取磁盘，保留草稿")}
            </button>
          )}
          {save.error && (
            <p className="error-text" role="alert">
              {tr.message(save.error.message)}
            </p>
          )}

          <div>
            <label className="metadata-checkbox">
              <input
                type="checkbox"
                checked={writeSource}
                disabled={busy}
                onChange={(e) => setWriteSource(e.target.checked)}
              />
              <span>{tr("同时将已修改的曲名、曲目艺术家、专辑名和专辑艺术家写回源文件")}</span>
            </label>
            <small>{tr("轨号、年份和流派仅写入同目录的 album.nfo。")}</small>
          </div>

          <div className="metadata-footer">
            <small role="status">
              {busy
                ? tr("正在保存…")
                : unresolved
                  ? tr("请先处理冲突")
                  : patches.length || hasCoverChange
                    ? album
                      ? tr("将更新专辑信息")
                      : tr("{0} 个文件 · {1} 首曲目", patches.length, affected)
                    : tr("没有待保存的改动")}
            </small>
            <button
              type="button"
              className="btn primary"
              disabled={
                busy ||
                invalid ||
                unresolved ||
                (!patches.length && !hasCoverChange && !keepDisk)
              }
              onClick={
                keepDisk ? () => close("已保留磁盘上的修改。") : () => write()
              }
            >
              {keepDisk ? tr("完成") : tr("保存")}
            </button>
          </div>
        </div>
      )}
    </Dialog>
  );
}
