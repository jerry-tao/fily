"use client";

import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Merge, RefreshCw, Search, Sparkles, Trash2, X } from "lucide-react";
import { Dialog, Loading, QueryError } from "@/components/workspace";
import "@/components/scrape-review.css";
import { useTranslation } from "@/i18n/provider";
import {
  artistAliasesQuery,
  artistMergeSuggestionsQuery,
  enrichArtistsMusicBrainz,
  isVariousArtists,
  mergeArtists,
  splitAlbumArtists,
  unmergeArtist,
  type ArtistMergeSuggestion,
  type ArtistStat,
  type Track,
} from "./api";

type Tab = "suggestions" | "manual" | "rules";

type Props = {
  tracks: Track[];
  close: () => void;
};

export function ArtistMergeDialog({ tracks, close }: Props) {
  const tr = useTranslation();
  const client = useQueryClient();
  const [tab, setTab] = useState<Tab>("suggestions");
  const [syncNfo, setSyncNfo] = useState(false);
  const [canonicalOverrides, setCanonicalOverrides] = useState<Record<string, string>>({});
  const [manualSearch, setManualSearch] = useState("");
  const [selectedNames, setSelectedNames] = useState<string[]>([]);
  const [manualCanonical, setManualCanonical] = useState("");
  const [statusMsg, setStatusMsg] = useState("");

  const suggestions = useQuery(artistMergeSuggestionsQuery);
  const aliases = useQuery(artistAliasesQuery);

  const invalidate = async () => {
    await Promise.all([
      client.invalidateQueries({ queryKey: ["music-library"] }),
      client.invalidateQueries({ queryKey: ["music", "artist-aliases"] }),
      client.invalidateQueries({ queryKey: ["music", "artist-suggestions"] }),
    ]);
  };

  const mergeMutation = useMutation({
    mutationFn: mergeArtists,
    onSuccess: async (res) => {
      setStatusMsg(
        res.syncedAlbums > 0
          ? tr("已合并为「{0}」（{1} 个别名，同步 {2} 个专辑 NFO）", res.canonicalName, res.merged, res.syncedAlbums)
          : tr("已合并为「{0}」（{1} 个别名）", res.canonicalName, res.merged),
      );
      setSelectedNames([]);
      setManualCanonical("");
      await invalidate();
    },
  });

  const mergeAllMutation = useMutation({
    mutationFn: async (items: ArtistMergeSuggestion[]) => {
      let mergedGroups = 0;
      let syncedAlbums = 0;
      for (let i = 0; i < items.length; i++) {
        const sg = items[i];
        const key = `${sg.reason}:${sg.artists.map((a) => a.name).join("|")}`;
        const canonicalName = (canonicalOverrides[key] ?? sg.suggestedCanonical).trim();
        if (!canonicalName) continue;
        const res = await mergeArtists({
          canonicalName,
          aliases: sg.artists.map((a) => a.name),
          mbid: sg.mbid,
          syncNfo,
        });
        mergedGroups++;
        syncedAlbums += res.syncedAlbums;
      }
      return { mergedGroups, syncedAlbums };
    },
    onSuccess: async ({ mergedGroups, syncedAlbums }) => {
      setStatusMsg(
        syncedAlbums > 0
          ? tr("已批量合并 {0} 组艺术家，并同步 {1} 个专辑 NFO。", mergedGroups, syncedAlbums)
          : tr("已批量合并 {0} 组艺术家。", mergedGroups),
      );
      await invalidate();
    },
  });

  const enrichMutation = useMutation({
    mutationFn: () => enrichArtistsMusicBrainz({ limit: 15 }),
    onSuccess: async (res) => {
      setStatusMsg(
        tr("已向 MusicBrainz 查询 {0} 位艺术家，成功匹配并记录 {1} 位的多语言别名。", res.queried, res.matched),
      );
      await invalidate();
    },
  });

  const unmergeMutation = useMutation({
    mutationFn: unmergeArtist,
    onSuccess: async () => {
      setStatusMsg(tr("已解除合并规则。"));
      await invalidate();
    },
  });

  const busy =
    mergeMutation.isPending ||
    mergeAllMutation.isPending ||
    enrichMutation.isPending ||
    unmergeMutation.isPending;

  const allArtists = useMemo<ArtistStat[]>(() => {
    const map = new Map<string, { tracks: number; albums: Set<string> }>();
    for (const t of tracks) {
      const names = t.albumArtist ? splitAlbumArtists(t.albumArtist) : [t.artist.trim()];
      for (const name of names) {
        if (!name || isVariousArtists(name)) continue;
        let st = map.get(name);
        if (!st) {
          st = { tracks: 0, albums: new Set() };
          map.set(name, st);
        }
        st.tracks++;
        if (t.group) st.albums.add(t.group);
      }
    }
    return Array.from(map.entries())
      .map(([name, st]) => ({ name, trackCount: st.tracks, albumCount: st.albums.size }))
      .sort((a, b) => b.trackCount - a.trackCount || a.name.localeCompare(b.name));
  }, [tracks]);

  const filteredArtists = useMemo(() => {
    const q = manualSearch.trim().toLocaleLowerCase();
    if (!q) return allArtists;
    return allArtists.filter((a) => a.name.toLocaleLowerCase().includes(q));
  }, [allArtists, manualSearch]);

  const toggleArtist = (name: string) => {
    setSelectedNames((prev) => {
      if (prev.includes(name)) {
        const next = prev.filter((n) => n !== name);
        if (manualCanonical === name) setManualCanonical(next[0] ?? "");
        return next;
      }
      const next = [...prev, name];
      if (!manualCanonical) setManualCanonical(name);
      return next;
    });
  };

  const suggestionItems = suggestions.data ?? [];
  const aliasGroups = aliases.data ?? [];
  const errorObj =
    mergeMutation.error ?? mergeAllMutation.error ?? enrichMutation.error ?? unmergeMutation.error;

  return (
    <Dialog
      title={tr("合并艺术家")}
      close={close}
      busy={busy}
      className="scrape-review-dialog"
    >
      <div className="scrape-review-body">
        <div className="scrape-review-notice">
          <span>{tr("支持繁简转换、标点归一、同歌手目录检测与 MusicBrainz 多语言别名。")}</span>
          <div className="inline-actions">
            <label className="artist-merge-check">
              <input
                type="checkbox"
                checked={syncNfo}
                onChange={(e) => setSyncNfo(e.target.checked)}
              />
              {tr("同步写入 album.nfo")}
            </label>
            <button
              type="button"
              className="btn"
              disabled={busy}
              onClick={() => enrichMutation.mutate()}
            >
              <Sparkles size={14} />
              {enrichMutation.isPending
                ? tr("正在匹配…")
                : tr("从 MusicBrainz 匹配跨语言别名")}
            </button>
          </div>
        </div>

        {statusMsg && (
          <p className="notice" role="status" style={{ margin: 0 }}>
            {statusMsg}
          </p>
        )}
        {errorObj && (
          <p className="error-text" role="alert" style={{ margin: 0 }}>
            {tr.message(errorObj.message)}
          </p>
        )}

        <div className="scrape-review-toolbar">
          <div className="scrape-review-tabs" role="tablist" aria-label={tr("艺术家合并视图")}>
            {(
              [
                ["suggestions", tr("智能推荐"), suggestionItems.length],
                ["manual", tr("手动合并"), selectedNames.length],
                ["rules", tr("已合并规则"), aliasGroups.length],
              ] as const
            ).map(([key, label, count]) => (
              <button
                key={key}
                type="button"
                role="tab"
                className="scrape-review-tab"
                aria-selected={tab === key}
                onClick={() => setTab(key)}
              >
                <span>{label}</span>
                <span className="scrape-review-tab-count">{count}</span>
              </button>
            ))}
          </div>

          {tab === "suggestions" && suggestionItems.length > 0 && (
            <button
              type="button"
              className="btn primary"
              disabled={busy}
              onClick={() => mergeAllMutation.mutate(suggestionItems)}
            >
              <Check size={14} />
              {tr("一键合并全部推荐")}
            </button>
          )}
          {tab === "manual" && (
            <label className="scrape-review-search">
              <Search size={14} />
              <input
                type="search"
                aria-label={tr("搜索艺术家")}
                placeholder={tr("搜索艺术家名称")}
                value={manualSearch}
                onChange={(e) => setManualSearch(e.target.value)}
              />
            </label>
          )}
        </div>

        {tab === "suggestions" && (
          suggestions.isPending ? (
            <Loading />
          ) : suggestions.isError ? (
            <QueryError error={suggestions.error} retry={suggestions.refetch} />
          ) : suggestionItems.length === 0 ? (
            <div className="scrape-review-table-wrap">
              <p className="scrape-review-empty">
                {tr("暂未发现需要合并的重复艺术家。可点击右上角从 MusicBrainz 匹配跨语言别名，或切换到「手动合并」。")}
              </p>
            </div>
          ) : (
            <div className="artist-merge-list">
              {suggestionItems.map((sg) => {
                const key = `${sg.reason}:${sg.artists.map((a) => a.name).join("|")}`;
                const targetName = canonicalOverrides[key] ?? sg.suggestedCanonical;
                return (
                  <div key={key} className="artist-merge-card">
                    <div className="artist-merge-card-head">
                      <span
                        className={`scrape-review-badge ${
                          sg.reason === "variant" ? "is-matched" : "is-ambiguous"
                        }`}
                      >
                        {sg.reason === "variant"
                          ? tr("繁简/格式一致")
                          : sg.reasonLabel}
                      </span>
                      <button
                        type="button"
                        className="btn"
                        disabled={busy || !targetName.trim()}
                        onClick={() =>
                          mergeMutation.mutate({
                            canonicalName: targetName.trim(),
                            aliases: sg.artists.map((a) => a.name),
                            mbid: sg.mbid,
                            syncNfo,
                          })
                        }
                      >
                        <Merge size={14} />
                        {tr("合并")}
                      </button>
                    </div>
                    <div className="artist-merge-chips">
                      {sg.artists.map((a) => (
                        <span key={a.name} className="artist-merge-chip">
                          <span>{a.name}</span>
                          <small>
                            {tr("{0} 张专辑 · {1} 首", a.albumCount, a.trackCount)}
                          </small>
                        </span>
                      ))}
                    </div>
                    <div className="artist-merge-row">
                      <span className="scrape-review-retry-note">{tr("合并后主名称")}</span>
                      <input
                        type="text"
                        className="artist-merge-input"
                        value={targetName}
                        onChange={(e) =>
                          setCanonicalOverrides((prev) => ({ ...prev, [key]: e.target.value }))
                        }
                      />
                    </div>
                  </div>
                );
              })}
            </div>
          )
        )}

        {tab === "manual" && (
          <>
            <div className="artist-merge-row">
              <input
                type="text"
                className="artist-merge-input"
                placeholder={tr("输入合并后的主艺术家名称")}
                value={manualCanonical}
                onChange={(e) => setManualCanonical(e.target.value)}
              />
              <button
                type="button"
                className="btn primary"
                disabled={busy || selectedNames.length < 2 || !manualCanonical.trim()}
                onClick={() =>
                  mergeMutation.mutate({
                    canonicalName: manualCanonical.trim(),
                    aliases: selectedNames,
                    syncNfo,
                  })
                }
              >
                <Merge size={14} />
                {tr("合并所选 ({0})", selectedNames.length)}
              </button>
            </div>
            <div className="scrape-review-table-wrap" style={{ maxHeight: 360 }}>
              {filteredArtists.length === 0 ? (
                <p className="scrape-review-empty">{tr("没有匹配的艺术家。")}</p>
              ) : (
                filteredArtists.map((a) => {
                  const checked = selectedNames.includes(a.name);
                  return (
                    <div
                      key={a.name}
                      className="artist-merge-manual-item"
                      onClick={() => toggleArtist(a.name)}
                    >
                      <label onClick={(e) => e.stopPropagation()}>
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={() => toggleArtist(a.name)}
                        />
                        <span>{a.name}</span>
                      </label>
                      <span className="artist-merge-manual-meta">
                        {tr("{0} 张专辑 · {1} 首", a.albumCount, a.trackCount)}
                      </span>
                    </div>
                  );
                })
              )}
            </div>
          </>
        )}

        {tab === "rules" && (
          aliases.isPending ? (
            <Loading />
          ) : aliases.isError ? (
            <QueryError error={aliases.error} retry={aliases.refetch} />
          ) : aliasGroups.length === 0 ? (
            <div className="scrape-review-table-wrap">
              <p className="scrape-review-empty">{tr("当前还没有已保存的艺术家合并规则。")}</p>
            </div>
          ) : (
            <div className="artist-merge-list">
              {aliasGroups.map((g) => (
                <div key={g.canonicalName} className="artist-merge-card">
                  <div className="artist-merge-card-head">
                    <div className="inline-actions">
                      <strong>{g.canonicalName}</strong>
                      <span className="scrape-review-badge">
                        {g.source === "manual" ? tr("手动") : "MusicBrainz"}
                      </span>
                      {g.mbid && (
                        <span className="scrape-review-badge is-ambiguous" title={g.mbid}>
                          MBID: {g.mbid.slice(0, 8)}
                        </span>
                      )}
                    </div>
                    <button
                      type="button"
                      className="btn"
                      disabled={busy}
                      onClick={() => unmergeMutation.mutate({ canonicalName: g.canonicalName })}
                    >
                      <Trash2 size={14} />
                      {tr("解除合并")}
                    </button>
                  </div>
                  <div className="artist-merge-chips">
                    {g.aliases.map((a) => (
                      <span key={a.aliasKey} className="artist-merge-chip">
                        <span>{a.aliasName}</span>
                        <button
                          type="button"
                          aria-label={tr("移除别名 {0}", a.aliasName)}
                          disabled={busy}
                          onClick={() => unmergeMutation.mutate({ aliasKey: a.aliasKey })}
                        >
                          <X size={12} />
                        </button>
                      </span>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          )
        )}

        <div className="scrape-review-pager">
          <button
            type="button"
            className="btn"
            disabled={busy}
            onClick={() => {
              void suggestions.refetch();
              void aliases.refetch();
            }}
          >
            <RefreshCw size={14} />
            {tr("刷新")}
          </button>
        </div>
      </div>
    </Dialog>
  );
}
