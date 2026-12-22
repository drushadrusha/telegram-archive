import { emojiText } from "./emoji";
import React, { useEffect, useRef, useState } from "react";
import { api, base, profile } from "./api";

type Story = {
  id: number;
  date: number;
  caption: string;
  kind: string;
  key?: string;
  thumb?: string;
};
type Page = { stories: Story[]; next: number };

function Preview({ story, close }: { story: Story; close: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [src, setSrc] = useState(story.key ? base + "media/" + story.key : "");
  const [error, setError] = useState("");
  useEffect(() => {
    dialog.current?.showModal();
    if (story.key) return;
    const controller = new AbortController();
    let url = "";
    async function load() {
      const res = await fetch(base + "stories/preview?id=" + story.id, {
        signal: controller.signal,
      });
      if (!res.ok) throw Error(await res.text());
      const blob = await res.blob();
      if (controller.signal.aborted) return;
      url = URL.createObjectURL(
        blob.slice(
          0,
          blob.size,
          story.kind === "Photos" ? "image/jpeg" : "video/mp4",
        ),
      );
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
      aria-label="Story preview"
    >
      <button autoFocus onClick={close}>
        Close preview
      </button>
      {src ? (
        story.kind === "Photos" ? (
          <img
            className="storyMedia"
            src={src}
            alt={story.caption || "Profile story"}
          />
        ) : (
          <video className="storyMedia" controls playsInline src={src} />
        )
      ) : (
        <p role="status">{error || "Loading preview…"}</p>
      )}
      <p>{emojiText(story.caption)}</p>
    </dialog>
  );
}

export function StoryArchive({
  connected,
  accounts,
}: {
  connected: boolean;
  accounts: { id: string; label: string }[];
}) {
  const [saved, setSaved] = useState<Story[]>([]),
    [live, setLive] = useState<Story[]>([]);
  const [selected, select] = useState<number[]>([]),
    [preview, show] = useState<Story | null>(null);
  const [next, page] = useState(0),
    [busy, wait] = useState(false),
    [message, status] = useState("");
  const [tab, switchTab] = useState<"account" | "archive">("account");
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
    page(data.next);
  }
  useEffect(() => {
    api<Story[]>("stories")
      .then(setSaved)
      .catch((e) => status(e.message));
  }, []);
  useEffect(() => {
    if (!connected) {
      switchTab("archive");
      return;
    }
    switchTab("account");
    wait(true);
    load(0)
      .catch((e) => status(e.message))
      .finally(() => wait(false));
  }, [connected]);
  async function save() {
    wait(true);
    let count = 0;
    status("");
    try {
      for (const id of selected) {
        await api("stories", { id });
        count++;
        select((old) => old.filter((x) => x !== id));
        status("Saved " + count + " of " + selected.length);
      }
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
  const list = tab === "account" ? live : saved;
  return (
    <div className="importerShell">
      <section className="importerPanel">
        <header>
          <b className="flex">Story Archive</b>
          <select
            aria-label="Telegram account"
            disabled={busy}
            value={profile}
            onChange={(e) => {
              sessionStorage.setItem("profile", e.target.value);
              location.reload();
            }}
          >
            {accounts.map((a) => (
              <option key={a.id} value={a.id}>
                {a.label}
              </option>
            ))}
          </select>
        </header>
        <div className="storyToolbar">
          <button
            disabled={!connected}
            aria-pressed={tab === "account"}
            onClick={() => switchTab("account")}
          >
            My stories
          </button>
          <button
            aria-pressed={tab === "archive"}
            onClick={() => switchTab("archive")}
          >
            Saved ({saved.length})
          </button>
          {tab === "account" && (
            <button
              className="primary"
              disabled={!selected.length || busy}
              onClick={save}
            >
              Archive selected ({selected.length})
            </button>
          )}
        </div>
        <div className="importerScroll">
          <p role="status">
            {message ||
              (busy
                ? "Loading…"
                : !connected
                  ? "Connect Telegram in Archive Manager to browse your account."
                  : !list.length
                    ? "No stories here yet."
                    : "")}
          </p>
          <div className="storyGrid">
            {list.map((s) => {
              const local = saved.find((x) => x.id === s.id),
                date = new Date(s.date * 1000).toLocaleDateString();
              const thumb =
                s.thumb ||
                (local?.key
                  ? base +
                    "media/" +
                    local.key +
                    (s.kind === "Photos" ? "" : "?preview=image")
                  : "");
              return (
                <div className="storyTile" key={s.id}>
                  <button
                    aria-label={"Preview story " + s.id}
                    onClick={() => show(s)}
                  >
                    {thumb && <img loading="lazy" src={thumb} alt="" />}
                    <span>
                      {s.kind === "Photos" ? "Photo" : "Video"} · {date}
                    </span>
                  </button>
                  {tab === "account" && (
                    <label>
                      <input
                        type="checkbox"
                        disabled={busy}
                        aria-label={"Select story " + s.id}
                        checked={selected.includes(s.id)}
                        onChange={(e) =>
                          select(
                            e.target.checked
                              ? [...selected, s.id]
                              : selected.filter((id) => id !== s.id),
                          )
                        }
                      />
                    </label>
                  )}
                </div>
              );
            })}
          </div>
          {tab === "account" && connected && (next > 0 || !list.length) && (
            <button
              disabled={busy}
              onClick={() => {
                wait(true);
                status("");
                load(next)
                  .catch((e) => status(e.message))
                  .finally(() => wait(false));
              }}
            >
              {next ? "Load more stories" : "Refresh"}
            </button>
          )}
        </div>
        {preview && <Preview story={preview} close={() => show(null)} />}
      </section>
    </div>
  );
}
