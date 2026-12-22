import { Reader, MTSettings } from "./reader";
import { MiniApp } from "./miniapp";
import { reader } from "./api";
import { Loading } from "./loading";
import { Accounts, Modal } from "./controls";
import { profile, base } from "./api";
import { useDialogs, DialogList, LiveChat } from "./dialogs";
import { Directory } from "./members";
import "./global.css";
import React, { useState, useEffect } from "react";
import { createRoot } from "react-dom/client";
import {
  Archive,
  Search,
  Send,
  HardDrive,
  Settings as Gear,
  ArrowLeft,
  ArrowRight,
  LockKeyhole,
  CloudDownload,
  Eye,
  EyeOff,
  ShieldCheck,
} from "lucide-react";
import { api, warn, day, time, preview, type Chat, type Status } from "./api";
import { Conversation, Avatar, Results } from "./archive";
import { Telegram, Storage, Settings, Backups, Cooldown } from "./backup";
import { ExampleChat, ExampleRow } from "./examples";
import styles from "./style.module.css";
import { Wallpaper, WallpaperPicker, readWallpaper } from "./wallpaper";
function Unlock({
  setup,
  enter,
}: {
  setup: boolean;
  enter: (configure: boolean) => void;
}) {
  const [changing, change] = useState(false);
  const creating = setup || changing;
  const [show, toggle] = useState(false),
    [error, set] = useState(""),
    [busy, wait] = useState(false);
  return (
    <div className={styles.unlock}>
      <form
        className={styles.login}
        onSubmit={async (e) => {
          e.preventDefault();
          wait(true);
          try {
            const data = new FormData(e.currentTarget);
            if (creating && data.get("value") !== data.get("confirm"))
              throw Error("The passwords do not match.");
            await api(
              setup ? "auth/setup" : "auth/login",
              setup
                ? { password: data.get("value") }
                : {
                    password: data.get("password"),
                    value: data.get("value") || "",
                  },
            );
            enter(creating);
          } catch (e) {
            set((e as Error).message);
          } finally {
            wait(false);
          }
        }}
      >
        <div className={styles.logo}>
          <Archive size={54} strokeWidth={1.7} />
          <span>
            <LockKeyhole size={18} strokeWidth={2.4} />
          </span>
        </div>
        <h1>
          {setup
            ? "Create your archive"
            : changing
              ? "Change password"
              : "Local Archive"}
        </h1>
        <p>
          {creating
            ? "Choose a local password with at least 12 characters. Keep it separate from your Telegram password."
            : "Enter your password to unlock your Telegram chat archive."}
        </p>
        {(!setup
          ? [["password", changing ? "Current password" : "Archive password"]]
          : []
        )
          .concat(
            creating
              ? [
                  ["value", "New archive password"],
                  ["confirm", "Confirm password"],
                ]
              : [],
          )
          .map(([name, label], i) => (
            <div key={name} className={styles.field}>
              <LockKeyhole size={20} />
              <input
                aria-label={label}
                autoComplete={
                  name === "password" ? "current-password" : "new-password"
                }
                type={show ? "text" : "password"}
                required
                minLength={name === "password" ? undefined : 12}
                name={name}
                placeholder={label}
                onChange={() => set("")}
              />
              {i === 0 && (
                <button
                  type="button"
                  aria-label={show ? "Hide passwords" : "Show passwords"}
                  onClick={() => toggle(!show)}
                >
                  {show ? <EyeOff /> : <Eye />}
                </button>
              )}
            </div>
          ))}
        {error && <small className="error">{error}</small>}
        <button className="primary" disabled={busy}>
          {busy
            ? "Please wait…"
            : setup
              ? "Create archive"
              : changing
                ? "Change and unlock"
                : "Unlock archive"}
          <ArrowRight size={19} />
        </button>
        {!setup && (
          <button
            type="button"
            className={styles.change}
            disabled={busy}
            onClick={() => {
              toggle(false);
              change(!changing);
              set("");
            }}
          >
            {changing ? "Back to sign in" : "Change password on sign-in"}
          </button>
        )}
      </form>
      <div className={styles.local}>
        <ShieldCheck size={16} />
        Stored on your server
      </div>
    </div>
  );
}
function App() {
  const [s, status] = useState<Status>(),
    [locked, lock] = useState(false),
    [setup, initialize] = useState(false),
    [onboarding, onboard] = useState(false),
    [notice, notify] = useState(""),
    [theme, change] = useState(localStorage.theme || "System");
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    localStorage.theme = theme;
  }, [theme]);
  useEffect(() => {
    const alert = (e: Event) => notify((e as CustomEvent).detail),
      out = () => {
        status(undefined);
        lock(true);
      };
    window.addEventListener("notice", alert);
    window.addEventListener("locked", out);
    return () => {
      window.removeEventListener("notice", alert);
      window.removeEventListener("locked", out);
    };
  }, []);
  useEffect(() => {
    if (!notice) return;
    const t = setTimeout(() => notify(""), 4500);
    return () => clearTimeout(t);
  }, [notice]);
  useEffect(() => {
    if (locked) return;
    let events: EventSource | undefined,
      dead = false;
    const load = () =>
      api<Status>("status").then((x) => {
        if (!dead) status(x);
      });
    api<{ needed: boolean }>("auth/setup")
      .then(async (x) => {
        if (dead) return;
        if (x.needed) {
          initialize(true);
          lock(true);
          return;
        }
        await load();
        if (dead) return;
        events = new EventSource(base + "events");
        events.onmessage = (e) => {
          if (!dead)
            status((current) =>
              JSON.stringify(current) === e.data ? current : JSON.parse(e.data),
            );
        };
        events.onerror = () => load().catch(() => {});
      })
      .catch((e) => {
        if (e.message !== "Locked") warn(e);
      });
    return () => {
      dead = true;
      events?.close();
    };
  }, [locked]);
  return (
    <main className={styles.app}>
      {!s && <Wallpaper value="Auto" />}
      {locked ? (
        <Unlock
          setup={setup}
          enter={(configure) => {
            initialize(false);
            onboard(configure);
            lock(false);
          }}
        />
      ) : s ? (
        <Dashboard
          s={s}
          theme={theme}
          change={change}
          onboarding={onboarding}
        />
      ) : (
        <div className="day">
          <Loading>Opening archive…</Loading>
          {profile !== "main" && (
            <button
              style={{ color: "inherit" }}
              onClick={() => {
                sessionStorage.removeItem("profile");
                location.reload();
              }}
            >
              Return to main account
            </button>
          )}
        </div>
      )}
      {notice && (
        <button className="toast" onClick={() => notify("")}>
          {notice}
        </button>
      )}
    </main>
  );
}
function Dashboard({
  onboarding,
  s,
  theme,
  change,
}: {
  onboarding: boolean;
  s: Status;
  theme: string;
  change: (v: string) => void;
}) {
  const [view, show] = useState(
      sessionStorage.getItem("connect") === profile ||
        (onboarding && s.state === "unconfigured")
        ? "Telegram"
        : "Archive",
    ),
    [chat, select] = useState(""),
    [q, search] = useState(""),
    [chats, list] = useState<Chat[]>([]),
    [target, jump] = useState(0);
  function openChat(id: string) {
    search("");
    select(id);
    jump(0);
    show("Archive");
  }
  const [revision, refresh] = useState(0),
    [backup, review] = useState(false);
  useEffect(() => {
    sessionStorage.removeItem("connect");
    const changed = () => {
      jump(0);
      refresh((n) => n + 1);
    };
    window.addEventListener("archiveChanged", changed);
    return () => window.removeEventListener("archiveChanged", changed);
  }, []);
  useEffect(() => {
    const escape = (e: KeyboardEvent) => {
      if (
        e.key !== "Escape" ||
        e.defaultPrevented ||
        document.querySelector("dialog[open],.overlay")
      )
        return;
      if (["Archive", "Telegram", "Examples"].includes(view)) {
        dialogs.select("");
        search("");
        back();
      }
    };
    window.addEventListener("keydown", escape);
    return () => window.removeEventListener("keydown", escape);
  });
  const [wallpaper, choose] = useState(readWallpaper);
  const dialogs = useDialogs(s, view === "Telegram");
  const liveList = view === "Telegram" && dialogs.online;
  const current = chats.find((c) => c.id === chat);
  useEffect(() => {
    api<Chat[]>("archive/chats").then(list).catch(warn);
  }, [s.job[0]?.state, revision]);
  const start = (ids: string[], full = false) =>
    api("scans", { chats: ids, full })
      .then(() => {
        dialogs.choose([]);
        review(true);
      })
      .catch(warn);
  const back = () => {
    show("Archive");
    select("");
    jump(0);
  };
  return (
    <>
      <Wallpaper value={wallpaper} />
      {backup && (
        <Modal title="Backup" close={() => review(false)}>
          <Backups s={s} start={start} focus />
        </Modal>
      )}
      <aside
        className={
          "sidebar" +
          ((liveList ? dialogs.current : view !== "Archive" || current)
            ? " hide"
            : "")
        }
      >
        <header>
          <Accounts />
          {s.job[0] && !["Completed", "Cancelled"].includes(s.job[0].state) && (
            <button title="Current backup" onClick={() => review(true)}>
              <CloudDownload />
            </button>
          )}
          <button
            style={{ marginLeft: "auto" }}
            onClick={() => show("Settings")}
            title="Settings"
          >
            <Gear />
          </button>
        </header>
        <div className="search">
          <Search size={19} />
          <input
            placeholder={liveList ? "Search Telegram" : "Search"}
            value={q}
            onChange={(e) => search(e.target.value)}
          />
        </div>
        <div className="tabs">
          {["Archive", "Telegram", "People"].map((v) => (
            <button
              key={v}
              className={v === view ? "active" : ""}
              onClick={() => {
                search("");
                dialogs.select("");
                v === "Archive" ? back() : show(v);
              }}
            >
              {v}
            </button>
          ))}
        </div>
        {liveList ? (
          <DialogList dialogs={dialogs} q={q} start={start} error={s.error} />
        ) : (
          <div className="list">
            {chats
              .filter((c) => c.title.toLowerCase().includes(q.toLowerCase()))
              .map((c) => {
                const m = c.last && JSON.parse(c.last);
                return (
                  <button
                    key={c.id}
                    className={
                      "chat " +
                      (chat === c.id && view === "Archive" ? "selected" : "")
                    }
                    onClick={() => {
                      show("Archive");
                      select(c.id);
                      jump(0);
                    }}
                  >
                    <Avatar c={c} />
                    <span>
                      <b>{c.title}</b>
                      <small>{m ? preview(m) : "No messages"}</small>
                    </span>
                    <small>
                      {c.date
                        ? day(c.date) === day(Date.now() / 1000)
                          ? time(c.date)
                          : day(c.date)
                        : ""}
                    </small>
                  </button>
                );
              })}
            {(!q || "message examples demo".includes(q.toLowerCase())) && (
              <ExampleRow
                active={view === "Examples"}
                open={() => show("Examples")}
              />
            )}
            {q ? (
              <Results
                key={revision}
                query={q}
                open={(m) => {
                  jump(m.ID);
                  select(m.Chat);
                  show("Archive");
                }}
              />
            ) : (
              !chats.length && (
                <div className="empty">
                  <Archive size={35} />
                  <h3>No archived chats</h3>
                  <p>Connect Telegram to back up your first conversation.</p>
                  <button onClick={() => show("Telegram")}>
                    <Send size={16} />
                    Connect Telegram
                  </button>
                </div>
              )
            )}
          </div>
        )}
      </aside>
      <div
        className={
          "workspace " +
          ((liveList ? !dialogs.current : view === "Archive" && !current)
            ? "hide"
            : "")
        }
      >
        {s.wait > 0 && <Cooldown until={s.wait} />}
        {liveList ? (
          dialogs.current ? (
            <LiveChat
              key={dialogs.current.id}
              chat={dialogs.current}
              back={() => dialogs.select("")}
              open={() => openChat(dialogs.current!.id)}
              start={() => start([dialogs.current!.id])}
              disabled={dialogs.busy}
            />
          ) : (
            <div className="day">
              Select a Telegram chat to preview messages
            </div>
          )
        ) : view === "Examples" ? (
          <ExampleChat back={back} />
        ) : view === "Archive" ? (
          current ? (
            <Conversation
              openChat={openChat}
              key={current.id + ":" + revision}
              chat={current}
              target={target}
              back={back}
              start={(f) => start([chat], f)}
            />
          ) : (
            <div className="day">Select a chat to start reading</div>
          )
        ) : (
          <>
            <header>
              <button
                onClick={() =>
                  ["Storage", "Backups"].includes(view)
                    ? show("Settings")
                    : back()
                }
                aria-label="Back"
              >
                <ArrowLeft />
              </button>
              <b>{view}</b>
            </header>
            <div className="scroll">
              {view === "People" ? (
                <Directory key={revision} openChat={openChat} />
              ) : view === "Telegram" ? (
                <Telegram s={s} back={back} />
              ) : view === "Backups" ? (
                <Backups s={s} start={start} review={() => review(true)} />
              ) : view === "Storage" ? (
                <Storage />
              ) : (
                <Settings s={s} theme={theme} change={change}>
                  <WallpaperPicker value={wallpaper} choose={choose} />
                  <h3>Archive</h3>
                  <button onClick={() => show("Storage")}>
                    <HardDrive />
                    Storage
                  </button>
                  <button onClick={() => show("Backups")}>
                    <CloudDownload />
                    Backup history
                  </button>
                  <MTSettings />
                </Settings>
              )}
            </div>
          </>
        )}
      </div>
    </>
  );
}
document.addEventListener(
  "play",
  (event) => {
    const active = event.target;
    if (!(active instanceof HTMLMediaElement) || active.muted || active.paused)
      return;
    document.querySelectorAll<HTMLMediaElement>("video,audio").forEach((el) => {
      if (el !== active && !el.muted && !el.paused) el.pause();
    });
  },
  true,
);
const isMiniApp = new URLSearchParams(location.search).has("miniapp");
createRoot(document.getElementById("root")!).render(
  reader ? <Reader /> : isMiniApp ? <MiniApp /> : <App />,
);
