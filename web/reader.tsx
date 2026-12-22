import { emojiText } from "./emoji";
import { useEffect, useState, useRef, useLayoutEffect } from "react";
import { ArrowLeft, Monitor, Search, Unplug, Radio } from "lucide-react";
import { api, base, profile, day, warn, type Chat, type Msg } from "./api";
import { Avatar, Bubble } from "./archive";
import { Loading } from "./loading";
import styles from "./style.module.css";
import { Wallpaper, readWallpaper } from "./wallpaper";

const webKOrigin = "http://127.0.0.1:8091";
let webKTab: Window | null = null;

export function MTSettings() {
  const [busy, work] = useState(false);
  function launch() {
    if (!["localhost", "127.0.0.1"].includes(location.hostname)) {
      warn(
        "Open the archive on the Docker host using localhost to launch Telegram Web.",
      );
      return;
    }
    webKTab?.close();
    const tab = window.open(webKOrigin + "/?launch", "_blank");
    if (!tab) {
      warn("Allow pop-ups for this archive to open Telegram Web.");
      return;
    }
    webKTab = tab;
    work(true);
    const timeout = window.setTimeout(() => {
      window.removeEventListener("message", ready);
      work(false);
      warn("Telegram Web did not respond. Check the webk container.");
    }, 15000);

    async function ready(event: MessageEvent) {
      if (
        event.origin !== webKOrigin ||
        event.source !== tab ||
        event.data !== "webk-ready"
      )
        return;
      window.removeEventListener("message", ready);
      clearTimeout(timeout);
      try {
        const ticket = await api("mtproto/ticket", { account: profile });
        tab?.postMessage({ type: "archive-ticket", ticket }, webKOrigin);
      } catch (error) {
        tab?.close();
        warn(error);
      } finally {
        work(false);
      }
    }
    window.addEventListener("message", ready);
  }
  return (
    <button disabled={busy} onClick={launch}>
      <Monitor />
      {busy ? (
        <Loading>Connecting…</Loading>
      ) : (
        "Open in Telegram Web (experimental)"
      )}
    </button>
  );
}

export function Reader() {
  const [chats, list] = useState<Chat[]>(),
    [current, select] = useState<Chat>(),
    [query, search] = useState(""),
    [error, fail] = useState("");
  const local = location.hash.endsWith("&local");
  useEffect(() => {
    document.documentElement.dataset.theme = localStorage.theme || "System";
    const controller = new AbortController();
    api<Chat[]>("dialogs", undefined, controller.signal)
      .then(list)
      .catch((e) => {
        if (!controller.signal.aborted) fail(e.message);
      });
    function escape(e: KeyboardEvent) {
      if (e.key === "Escape" && !document.querySelector(".overlay"))
        select(undefined);
    }
    window.addEventListener("keydown", escape);
    return () => {
      controller.abort();
      window.removeEventListener("keydown", escape);
    };
  }, []);
  async function leave() {
    try {
      await fetch(base + "close", {
        method: "POST",
        headers: { "X-Archive": "1" },
      });
    } finally {
      if (local) {
        history.replaceState(null, "", "/");
        location.reload();
      } else {
        select(undefined);
        fail("Reader closed. You can close this tab.");
        list([]);
      }
    }
  }
  const filtered = chats?.filter((c) =>
    c.title.toLowerCase().includes(query.toLowerCase()),
  );
  return (
    <main className={styles.app}>
      <Wallpaper value={readWallpaper()} />
      <aside className={"sidebar" + (current ? " hide" : "")}>
        <header>
          <span className="brand">
            <Radio />
          </span>
          <b className="clip">MTProto reader</b>
          <button
            title="Disconnect reader"
            style={{ marginLeft: "auto" }}
            onClick={leave}
          >
            <Unplug />
          </button>
        </header>
        <div className="search">
          <Search size={19} />
          <input
            placeholder="Search chats"
            value={query}
            onChange={(e) => search(e.target.value)}
          />
        </div>
        <div className="list">
          {error ? (
            <p className="empty">{error}</p>
          ) : !filtered ? (
            <p className="empty">
              <Loading>Loading dialogs…</Loading>
            </p>
          ) : !filtered.length ? (
            <p className="empty">
              {query ? "No matches" : "No archived chats"}
            </p>
          ) : (
            filtered.map((c) => (
              <button
                className={"chat " + (c.id === current?.id ? "selected" : "")}
                key={c.id}
                onClick={() => select(c)}
              >
                <Avatar c={c} />
                <span>
                  <b>{emojiText(c.title)}</b>
                  <small>{emojiText(c.snippet || "No text")}</small>
                </span>
                {c.date && <small>{day(c.date)}</small>}
              </button>
            ))
          )}
        </div>
      </aside>
      <div className={"workspace" + (current ? "" : " hide")}>
        {current ? (
          <Thread
            key={current.id}
            chat={current}
            back={() => select(undefined)}
          />
        ) : (
          <div className="day">Select a chat to start reading</div>
        )}
      </div>
    </main>
  );
}

function Thread({ chat, back }: { chat: Chat; back: () => void }) {
  const [items, set] = useState<Msg[]>([]),
    [error, fail] = useState(""),
    [busy, wait] = useState(true),
    [more, older] = useState(false);
  const scroll = useRef<HTMLDivElement>(null);
  const anchor = useRef(0);
  const active = useRef<AbortController | null>(null);
  async function load(before = 0, append = false) {
    active.current?.abort();
    const req = new AbortController();
    active.current = req;
    wait(true);
    fail("");
    try {
      const result = await api<Msg[]>(
        "history?" +
          new URLSearchParams({ chat: chat.id, before: String(before) }),
        undefined,
        req.signal,
      );
      if (req.signal.aborted) return;
      older(result.length === 50);
      anchor.current =
        append && scroll.current
          ? scroll.current.scrollHeight - scroll.current.scrollTop
          : 0;
      set(append ? [...result.reverse(), ...items] : result.reverse());
    } catch (e) {
      if (!req.signal.aborted) fail(String(e));
    } finally {
      if (!req.signal.aborted) wait(false);
    }
  }
  useEffect(() => {
    void load();
    return () => active.current?.abort();
  }, []);
  useLayoutEffect(() => {
    const el = scroll.current;
    if (el) el.scrollTop = el.scrollHeight - anchor.current;
  }, [items]);
  const jump = (id: number) => {
    const el = document.getElementById("wire-" + id);
    if (el) el.scrollIntoView({ block: "center" });
    else void load(id + 1);
  };
  return (
    <>
      <header>
        <button onClick={back} aria-label="Back to chats">
          <ArrowLeft />
        </button>
        <Avatar c={chat} />
        <div className="clip">
          <b>{emojiText(chat.title)}</b>
          <small style={{ display: "block" }}>MTProto · Read only</small>
        </div>
      </header>
      <div className="scroll" ref={scroll} style={{ paddingBottom: 32 }}>
        {busy ? (
          <div className="day">
            <Loading>Loading messages…</Loading>
          </div>
        ) : error ? (
          <div className="day">{error}</div>
        ) : more ? (
          <button
            className="day"
            style={{ display: "block" }}
            onClick={() => load(items[0].ID, true)}
          >
            Load earlier messages
          </button>
        ) : !items.length ? (
          <div className="day">No archived messages</div>
        ) : null}
        {items.map((m, i) => (
          <div className="row" id={"wire-" + m.ID} key={m.ID}>
            {(!i || day(items[i - 1].Date) !== day(m.Date)) && (
              <div className="day">{day(m.Date)}</div>
            )}
            <Bubble
              m={m}
              items={items}
              jump={jump}
              versions={() => {}}
              group={
                i > 0 &&
                items[i - 1].Sender === m.Sender &&
                m.Date - items[i - 1].Date < 300
              }
            />
          </div>
        ))}
      </div>
      <footer>
        <Radio size={16} />
        Local MTProto
        <button disabled={busy} onClick={() => load()}>
          Latest messages
        </button>
      </footer>
    </>
  );
}
