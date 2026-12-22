import { emojiText } from "./emoji";
import React, { useEffect, useState } from "react";
import { api, base, profile } from "./api";

type Story = {
  id: number;
  date: number;
  caption: string;
  key: string;
  kind: string;
};
type Page = { next: number; skipped: number };

export function StoryArchive({
  connected,
  accounts,
}: {
  connected: boolean;
  accounts: { id: string; label: string }[];
}) {
  const [stories, setStories] = useState<Story[]>([]);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("Loading stories…");
  const refresh = async () => setStories(await api<Story[]>("stories"));
  useEffect(() => {
    refresh()
      .then(() => setMessage(""))
      .catch((e) => setMessage(e.message));
  }, []);

  async function sync() {
    setBusy(true);
    setMessage("Saving stories…");
    let offset = 0,
      skipped = 0;
    try {
      do {
        const page = await api<Page>("stories", { id: offset });
        offset = page.next;
        skipped += page.skipped;
      } while (offset);
      await refresh();
      setMessage(
        skipped
          ? `Sync complete. Unavailable stories: ${skipped}.`
          : "Sync complete.",
      );
    } catch (e) {
      setMessage((e as Error).message);
      await refresh().catch(() => {});
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="importerShell">
      <section className="importerPanel">
        <header>
          <b className="flex">Story Archive</b>
          <select
            aria-label="Telegram account"
            value={profile}
            disabled={busy}
            onChange={(event) => {
              sessionStorage.setItem("profile", event.target.value);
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
        <div className="importerScroll">
          <article className="card">
            <h2>Profile stories</h2>
            <p>{stories.length} saved locally</p>
            <button
              className="primary"
              disabled={!connected || busy}
              onClick={sync}
            >
              {busy ? "Saving…" : "Archive my stories"}
            </button>
            {!connected && (
              <p>Connect this account in Archive Manager to save stories.</p>
            )}
            <p role="status">{message}</p>
          </article>
          {stories.map((s) => (
            <article className="card" key={s.id}>
              <time dateTime={new Date(s.date * 1000).toISOString()}>
                {new Date(s.date * 1000).toLocaleString()}
              </time>
              {s.kind === "Photos" ? (
                <img
                  className="storyMedia"
                  loading="lazy"
                  src={base + "media/" + s.key}
                  alt={s.caption || "Profile story"}
                />
              ) : (
                <video
                  className="storyMedia"
                  controls
                  playsInline
                  preload="none"
                  src={base + "media/" + s.key}
                />
              )}
              {s.caption && <p>{emojiText(s.caption)}</p>}
            </article>
          ))}
        </div>
      </section>
    </div>
  );
}
