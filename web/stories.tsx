import { emojiText } from "./emoji";
import React, { useEffect, useMemo, useRef, useState } from "react";
import { Check, Play, X } from "lucide-react";
import { api, base, miniAppAuthHeaders } from "./api";
import {
  useTelegramBackButton,
  useTelegramMainButton,
} from "./telegramWebApp";

type Story = {
  id: number;
  date: number;
  caption: string;
  kind: string;
  key?: string;
  thumb?: string;
  saved?: boolean;
};

type Page = { stories: Story[]; next: number };

function formatDate(ts: number) {
  return new Date(ts * 1000).toLocaleDateString(undefined, {
    day: "numeric",
    month: "short",
    year: "numeric",
  });
}

function PlayIcon() {
  return <Play size={12} fill="currentColor" aria-hidden="true" />;
}

function CheckIcon() {
  return <Check size={14} strokeWidth={3} aria-hidden="true" />;
}

function CloseIcon() {
  return <X size={20} strokeWidth={2.2} aria-hidden="true" />;
}

function Preview({
  story,
  isSaved,
  busy,
  onSave,
  close,
}: {
  story: Story;
  isSaved: boolean;
  busy: boolean;
  onSave: (id: number) => void;
  close: () => void;
}) {
  useTelegramBackButton(close);
  const dialog = useRef<HTMLDialogElement>(null);
  const directSrc = story.key ? base + "media/" + story.key : "";
  const [src, setSrc] = useState(directSrc);
  const [error, setError] = useState("");

  useEffect(() => {
    dialog.current?.showModal();
    if (story.key) {
      setSrc(base + "media/" + story.key);
      return;
    }
    const controller = new AbortController();
    let url = "";
    async function load() {
      const res = await fetch(base + "stories/preview?id=" + story.id, {
        signal: controller.signal,
        headers: miniAppAuthHeaders(),
      });
      if (!res.ok) throw Error(await res.text());
      const blob = await res.blob();
      if (controller.signal.aborted) return;
      const mime = story.kind === "Photos" ? "image/jpeg" : "video/mp4";
      url = URL.createObjectURL(blob.slice(0, blob.size, mime));
      setSrc(url);
    }
    load().catch((e) => {
      if (!controller.signal.aborted) setError(e.message);
    });
    return () => {
      controller.abort();
      if (url) URL.revokeObjectURL(url);
    };
  }, [story]);

  return (
    <dialog
      className="storyDialog"
      ref={dialog}
      onCancel={close}
      onClick={(e) => {
        if (e.target === dialog.current) close();
      }}
      aria-label="Story preview"
    >
      <div className="storyViewer">
        <div className="storyViewerHeader">
          <div className="storyViewerMeta">
            <span className="storyViewerKind">
              {story.kind === "Photos" ? "Photo" : "Video"}
            </span>
            <span className="storyViewerDate">{formatDate(story.date)}</span>
            {isSaved && (
              <span className="storySavedPill">
                <CheckIcon /> Saved
              </span>
            )}
          </div>
          <button
            className="storyViewerClose"
            autoFocus
            onClick={close}
            aria-label="Close preview"
          >
            <CloseIcon />
          </button>
        </div>

        <div className="storyViewerStage">
          {src ? (
            story.kind === "Photos" ? (
              <img
                className="storyViewerMedia"
                src={src}
                alt={story.caption || "Profile story"}
              />
            ) : (
              <video
                className="storyViewerMedia"
                controls
                autoPlay
                playsInline
                poster={story.thumb || undefined}
                src={src}
              />
            )
          ) : (
            <div className="storyViewerLoading" role="status">
              {error || (story.thumb ? (
                <>
                  <img className="storyViewerPoster" src={story.thumb} alt="" />
                  <span className="storyViewerSpinner">Loading…</span>
                </>
              ) : (
                "Loading preview…"
              ))}
            </div>
          )}
        </div>

        {(story.caption || !isSaved) && (
          <div className="storyViewerFooter">
            {story.caption && (
              <p className="storyViewerCaption">{emojiText(story.caption)}</p>
            )}
            {!isSaved && (
              <button
                className="storyViewerSaveBtn"
                disabled={busy}
                onClick={() => onSave(story.id)}
              >
                Add to archive
              </button>
            )}
          </div>
        )}
      </div>
    </dialog>
  );
}

export function StoryArchivePanel({
  connected,
}: {
  connected: boolean;
}) {
  const [saved, setSaved] = useState<Story[]>([]);
  const [live, setLive] = useState<Story[]>([]);
  const [selected, select] = useState<number[]>([]);
  const [preview, show] = useState<Story | null>(null);
  const [next, page] = useState(0);
  const [busy, wait] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [message, status] = useState("");
  const sentinelRef = useRef<HTMLDivElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const loadingRef = useRef(false);

  const savedIds = useMemo(() => new Set(saved.map((s) => s.id)), [saved]);
  const isImported = (s: Story) => Boolean(s.saved || savedIds.has(s.id));

  async function load(offset: number) {
    const data = await api<Page>("stories/account?offset=" + offset);
    setLive((old) =>
      offset
        ? [
            ...old,
            ...data.stories.filter((s) => !old.some((x) => x.id === s.id)),
          ]
        : data.stories,
    );
    const nextCursor = data.next > 0 && data.next !== offset ? data.next : 0;
    page(nextCursor);
    return { stories: data.stories, next: nextCursor };
  }

  async function loadMore() {
    if (loadingRef.current || busy || next <= 0) return;
    loadingRef.current = true;
    setLoadingMore(true);
    try {
      await load(next);
    } catch (e) {
      status((e as Error).message);
    } finally {
      loadingRef.current = false;
      setLoadingMore(false);
    }
  }

  async function selectAll() {
    if (busy || loadingRef.current) return;
    wait(true);
    loadingRef.current = true;
    try {
      const merged = new Map<number, Story>();
      for (const s of live) merged.set(s.id, s);
      let cursor = next;
      let guard = 0;
      while (cursor > 0 && guard < 100) {
        guard++;
        status(`Loading all stories… (${merged.size})`);
        const data = await api<Page>("stories/account?offset=" + cursor);
        for (const s of data.stories) merged.set(s.id, s);
        const nextCursor =
          data.next > 0 && data.next !== cursor && data.stories.length > 0
            ? data.next
            : 0;
        cursor = nextCursor;
      }
      const allStories = Array.from(merged.values()).sort(
        (a, b) => b.id - a.id,
      );
      setLive(allStories);
      page(cursor);
      const ids = allStories
        .filter((s) => !s.saved && !savedIds.has(s.id))
        .map((s) => s.id);
      select(ids);
      status("");
    } catch (e) {
      status((e as Error).message);
    } finally {
      loadingRef.current = false;
      wait(false);
    }
  }

  useEffect(() => {
    api<Story[]>("stories")
      .then(setSaved)
      .catch((e) => status(e.message));
  }, []);

  useEffect(() => {
    if (!connected) return;
    wait(true);
    load(0)
      .catch((e) => status(e.message))
      .finally(() => wait(false));
  }, [connected]);

  // Drop any IDs that become already-imported after refreshing saved list
  useEffect(() => {
    select((old) => old.filter((id) => !savedIds.has(id)));
  }, [savedIds]);

  // Auto-load next page when scrolling near the bottom
  useEffect(() => {
    if (!connected || next <= 0) return;
    const node = sentinelRef.current;
    const root = scrollRef.current;
    if (!node || !root) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          void loadMore();
        }
      },
      { root, rootMargin: "400px 0px" },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, [connected, next, busy, live.length]);

  const selectableIds = useMemo(
    () => live.filter((s) => !isImported(s)).map((s) => s.id),
    [live, savedIds],
  );
  const allSelected =
    next === 0 &&
    selectableIds.length > 0 &&
    selected.length === selectableIds.length;

  async function saveIDs(ids: number[]) {
    const todo = ids.filter((id) => !savedIds.has(id));
    if (!todo.length) return;
    wait(true);
    let count = 0;
    status("");
    try {
      for (const id of todo) {
        await api("stories", { id });
        count++;
        select((old) => old.filter((x) => x !== id));
        status(`Saved ${count} of ${todo.length}`);
      }
      status(`Saved ${count} ${count === 1 ? "story" : "stories"}`);
    } catch (e) {
      status((e as Error).message);
    } finally {
      try {
        setSaved(await api<Story[]>("stories"));
      } catch (e) {
        status((e as Error).message);
      }
      wait(false);
    }
  }

  // Single unified list: live account stories when connected, plus any saved-only stories
  const list = useMemo(() => {
    if (!connected) return saved;
    const byId = new Map<number, Story>();
    for (const s of live) byId.set(s.id, s);
    if (next === 0) {
      for (const s of saved) {
        if (!byId.has(s.id)) byId.set(s.id, s);
      }
    }
    return Array.from(byId.values()).sort((a, b) => b.id - a.id);
  }, [connected, live, saved, next]);

  useTelegramMainButton(
    connected && selected.length > 0 && !preview,
    `Archive selected (${selected.length})`,
    busy,
    () => {
      void saveIDs(selected);
    },
  );

  return (
    <>
        {connected && live.length > 0 && (
          <div className="storySelectBar">
            <span className="storySelectInfo">
              {selectableIds.length === 0 && next === 0
                ? "All stories are archived"
                : selected.length > 0
                  ? `${selected.length} selected${next > 0 ? "" : ` of ${selectableIds.length}`}`
                  : `${selectableIds.length}${next > 0 ? "+" : ""} available`}
            </span>
            <div className="storySelectActions">
              <button
                type="button"
                className="storyTextBtn"
                disabled={busy || (next === 0 && selectableIds.length === 0) || allSelected}
                onClick={() => void selectAll()}
              >
                Select all
              </button>
              <button
                type="button"
                className="storyTextBtn"
                disabled={busy || selected.length === 0}
                onClick={() => select([])}
              >
                Select none
              </button>
            </div>
          </div>
        )}

        <div className="importerScroll storyScroll" ref={scrollRef}>
          {(message || (busy && !list.length) || (!busy && !list.length)) && (
            <p className="storyStatus" role="status">
              {message ||
                (busy
                  ? "Loading stories…"
                  : "No stories here yet.")}
            </p>
          )}

          <div className="storyGrid">
            {list.map((s) => {
              const local = saved.find((x) => x.id === s.id);
              const imported = isImported(s);
              const checked = selected.includes(s.id);
              const isVideo = s.kind !== "Photos";
              const localKey = s.key || local?.key || "";
              const thumb = s.thumb || local?.thumb || "";
              const fullPhotoSrc = !isVideo && localKey ? `${base}media/${localKey}` : "";
              const videoPosterSrc =
                isVideo && localKey ? `${base}media/${localKey}#t=0.1` : "";
              const date = new Date(s.date * 1000).toLocaleDateString(undefined, {
                day: "numeric",
                month: "short",
              });

              return (
                <div
                  className={`storyTile${checked ? " is-selected" : ""}${imported ? " is-imported" : ""}`}
                  key={s.id}
                >
                  <button
                    className="storyTileBtn"
                    aria-label={"Preview story " + s.id}
                    onClick={() => show(local ? { ...s, key: local.key, thumb: thumb || local.thumb, saved: true } : s)}
                  >
                    {fullPhotoSrc ? (
                      <img loading="lazy" src={fullPhotoSrc} alt="" />
                    ) : videoPosterSrc ? (
                      <video
                        className="storyTileVideo"
                        muted
                        playsInline
                        preload="metadata"
                        poster={thumb || undefined}
                        src={videoPosterSrc}
                      />
                    ) : thumb ? (
                      <img loading="lazy" src={thumb} alt="" />
                    ) : (
                      <div className="storyTilePlaceholder">
                        {isVideo ? <PlayIcon /> : null}
                      </div>
                    )}

                    {isVideo && (
                      <span className="storyVideoBadge" aria-label="Video">
                        <PlayIcon /> Video
                      </span>
                    )}

                    <span className="storyTileDate">{date}</span>
                  </button>

                  {imported ? (
                      <span
                        className="storyImportedBadge"
                        title="Already in archive"
                      >
                        <CheckIcon /> Saved
                      </span>
                    ) : connected ? (
                      <label
                        className={`storyCheck${checked ? " is-checked" : ""}`}
                        onClick={(e) => e.stopPropagation()}
                      >
                        <input
                          type="checkbox"
                          disabled={busy}
                          aria-label={"Select story " + s.id}
                          checked={checked}
                          onChange={(e) =>
                            select(
                              e.target.checked
                                ? [...selected, s.id]
                                : selected.filter((id) => id !== s.id),
                            )
                          }
                        />
                        <span className="storyCheckCircle">
                          {checked && <CheckIcon />}
                        </span>
                      </label>
                    ) : null}
                </div>
              );
            })}
          </div>

          {connected && next > 0 && (
            <div className="storySentinel" ref={sentinelRef}>
              {loadingMore ? "Loading more stories…" : ""}
            </div>
          )}
          {connected && !list.length && !busy && (
            <div className="storyLoadMoreWrap">
              <button
                className="storyLoadMoreBtn"
                disabled={busy}
                onClick={() => {
                  wait(true);
                  status("");
                  load(0)
                    .catch((e) => status(e.message))
                    .finally(() => wait(false));
                }}
              >
                Refresh
              </button>
            </div>
          )}
        </div>

        {connected && selected.length > 0 && (
          <div className="storyBottomBar">
            <button
              className="storyArchiveBtn"
              disabled={busy}
              onClick={() => saveIDs(selected)}
            >
              {busy
                ? message || "Archiving…"
                : `Archive selected (${selected.length})`}
            </button>
          </div>
        )}

      {preview && (
        <Preview
          story={preview}
          isSaved={isImported(preview)}
          busy={busy}
          onSave={(id) => saveIDs([id])}
          close={() => show(null)}
        />
      )}
    </>
  );
}
