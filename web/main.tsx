import { PageSlider } from "./pageSlider";
import { StoryArchivePanel } from "./stories";
import { SettingsApp } from "./settings";
import {
  profile,
  base,
  api,
  miniAppAuthHeaders,
  warn,
  color,
  type Status,
} from "./api";
import {
  TelegramHost,
  telegramClose,
  useTelegramBackButton,
  useTelegramWebAppTheme,
} from "./telegramWebApp";
import { Loading } from "./loading";
import { useDialogs, DialogList, LiveChat } from "./dialogs";
import { Telegram, Backups, Cooldown } from "./backup";

import "./global.css";
import React, { useState, useEffect, useCallback } from "react";
import { createRoot } from "react-dom/client";
import { ArrowRight } from "lucide-react";
import { Icon, Sticker } from "./telegramUI";
import styles from "./style.module.css";

type Account = { id: string; label: string; display: string; owner?: string };
type View = "accounts" | "addAccount" | "auth" | "chats" | "backup";

const pageDepth = {
  accounts: 0,
  addAccount: 1,
  auth: 1,
  chats: 2,
  preview: 3,
  backup: 4,
};

const accountLabel = (a: Account) =>
  a.label || a.display || (a.id === "main" ? "Main account" : "New account");

function switchProfile(id: string, step: "chats" | "auth") {
  sessionStorage.setItem("profile", id);
  sessionStorage.setItem("autoStep", step);
  location.reload();
}

function AuthRequired() {
  useTelegramBackButton(telegramClose);
  return (
    <div className="importerShell">
      <div className="importerPanel">
        <div className="importerScroll">
          <article className="card">
            <Icon name="lock" size={48} />
            <p>
              Your session has expired or HTTP Basic Auth credentials changed.
            </p>
            <p>
              Close and reopen this Mini App from Telegram to refresh
              authorization. If you opened it directly in a browser, reload the
              page.
            </p>
            <button type="button" className="primary" onClick={telegramClose}>
              Close
            </button>
            <button type="button" onClick={() => location.reload()}>
              Reload
            </button>
          </article>
        </div>
      </div>
    </div>
  );
}

function App() {
  const [s, status] = useState<Status>(),
    [accounts, setAccounts] = useState<Account[]>(),
    [authRequired, setAuthRequired] = useState(false),
    [notice, notify] = useState("");
  const host = useTelegramWebAppTheme();
  useEffect(() => {
    const alert = (e: Event) => notify((e as CustomEvent).detail),
      out = () => {
        status(undefined);
        setAuthRequired(true);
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
  const loadAccounts = useCallback(
    () =>
      api<Account[]>("accounts")
        .then(setAccounts)
        .catch(() => setAccounts([])),
    [],
  );
  useEffect(() => {
    if (authRequired) return;
    let timer: number | undefined,
      events: EventSource | undefined,
      dead = false;
    const load = () =>
      api<Status>("status").then((x) => {
        if (!dead) status(x);
      });
    Promise.all([load(), loadAccounts()])
      .then(() => {
        if (dead) return;
        // EventSource cannot include the Mini App header. Match the server's
        // two-second update interval when the iframe relies on that header.
        if (miniAppAuthHeaders()["X-Archive-MAuth"]) {
          const poll = async () => {
            await load().catch(() => {});
            if (!dead) timer = window.setTimeout(poll, 2000);
          };
          timer = window.setTimeout(poll, 2000);
          return;
        }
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
        if (!dead && e.message !== "Unauthorized" && e.message !== "Locked") {
          warn(e);
        }
      });
    return () => {
      dead = true;
      clearTimeout(timer);
      events?.close();
    };
  }, [authRequired, loadAccounts]);
  return (
    <TelegramHost.Provider value={host}>
      <main className={styles.app}>
        {authRequired ? (
          <AuthRequired />
        ) : s && accounts ? (
          new URLSearchParams(location.search).get("app") === "settings" ? (
            <SettingsApp />
          ) : (
            <Importer
              s={s}
              accounts={accounts}
              reloadAccounts={loadAccounts}
              mode={
                new URLSearchParams(location.search).get("app") === "stories"
                  ? "stories"
                  : "chats"
              }
            />
          )
        ) : (
          <div className="opening">
            <Loading>Opening archive…</Loading>
            {profile !== "main" && (
              <button
                style={{ color: "inherit" }}
                onClick={() => {
                  sessionStorage.removeItem("profile");
                  sessionStorage.removeItem("autoStep");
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
    </TelegramHost.Provider>
  );
}

function Importer({
  s,
  accounts,
  reloadAccounts,
  mode = "chats",
}: {
  s: Status;
  accounts: Account[];
  reloadAccounts: () => Promise<void>;
  mode?: "chats" | "stories";
}) {
  const isStories = mode === "stories";
  const online = s.state === "ready" || s.state === "loading";
  const hasAuthorized = online || accounts.some((a) => !!a.owner);
  const [view, setView] = useState<View>(() => {
    const autoStep = sessionStorage.getItem("autoStep");
    sessionStorage.removeItem("autoStep");
    if (autoStep === "chats" && (online || isStories)) return "chats";
    if (autoStep === "auth") return "auth";
    return hasAuthorized ? "accounts" : "auth";
  });
  const [q, setQ] = useState("");
  const dialogs = useDialogs(s, !isStories && view === "chats");
  const activeJob =
    s.job[0] && !["Completed", "Cancelled"].includes(s.job[0].state)
      ? s.job[0]
      : undefined;

  useEffect(() => {
    if (view === "auth" && online) {
      void reloadAccounts();
      setView("chats");
    }
  }, [view, online, reloadAccounts]);

  const start = (ids: string[], full = false) =>
    api("scans", { chats: ids, full })
      .then(() => {
        dialogs.choose([]);
        setView("backup");
      })
      .catch(warn);

  const canGoBackFromAuth = hasAuthorized || accounts.length > 1;

  const handleBack = useCallback(() => {
    if (view === "backup") {
      setView("chats");
      return;
    }
    if (view === "chats") {
      if (!isStories && dialogs.current) {
        dialogs.select("");
        return;
      }
      setQ("");
      dialogs.setFilter("All chats");
      dialogs.listTop.current = 0;
      dialogs.choose([]);
      dialogs.select("");
      void reloadAccounts();
      setView("accounts");
      return;
    }
    if (view === "addAccount") {
      setView("accounts");
      return;
    }
    if (view === "auth" && canGoBackFromAuth) {
      setView("accounts");
      return;
    }
    telegramClose();
  }, [view, isStories, dialogs, reloadAccounts, canGoBackFromAuth]);

  useTelegramBackButton(handleBack);
  const page =
    view === "chats" && !isStories && dialogs.current ? "preview" : view;

  return (
    <div className="importerShell">
      <div className="importerPanel">
        {s.wait > 0 && <Cooldown until={s.wait} />}
        <PageSlider name={page} depth={pageDepth[page]}>
          {view === "accounts" && (
            <AccountsView
              accounts={accounts}
              online={online}
              subtitle={
                isStories
                  ? "Select a Telegram account to archive stories."
                  : "Select a Telegram account to archive chats."
              }
              stories={isStories}
              onSelect={(a) => {
                if (a.id === profile) {
                  setQ("");
                  setView(online || isStories ? "chats" : "auth");
                } else {
                  switchProfile(a.id, a.owner || isStories ? "chats" : "auth");
                }
              }}
              onAdd={() => setView("addAccount")}
            />
          )}
          {view === "addAccount" && <AddAccountView />}
          {view === "auth" && (
            <div className="importerScroll">
              <Telegram s={s} />
            </div>
          )}
          {view === "chats" &&
            (isStories ? (
              <StoryArchivePanel connected={online} />
            ) : dialogs.current ? (
              <LiveChat
                key={dialogs.current.id}
                chat={dialogs.current}
                back={() => dialogs.select("")}
                open={() => dialogs.select("")}
                start={() => start([dialogs.current!.id])}
                disabled={dialogs.busy}
              />
            ) : (
              <>
                <div className="importerSearchRow">
                  <div className="search importerSearch">
                    <Icon name="search" />
                    <input
                      aria-label="Search Telegram"
                      placeholder="Search Telegram"
                      value={q}
                      onChange={(e) => setQ(e.target.value)}
                    />
                    {q && (
                      <button
                        className="appIconBtn"
                        aria-label="Clear search"
                        onClick={() => setQ("")}
                      >
                        <Icon name="close" size={20} />
                      </button>
                    )}
                  </div>
                  {activeJob && (
                    <button
                      type="button"
                      className="appIconBtn"
                      title="Current backup"
                      aria-label="Current backup"
                      onClick={() => setView("backup")}
                    >
                      <Icon name="clouddownload" />
                    </button>
                  )}
                </div>
                <DialogList
                  dialogs={dialogs}
                  q={q}
                  start={start}
                  error={s.error}
                />
              </>
            ))}
          {view === "backup" && (
            <div className="importerScroll">
              <Backups s={s} start={start} focus />
            </div>
          )}
        </PageSlider>
      </div>
    </div>
  );
}

function AccountsView({
  accounts,
  online,
  subtitle,
  stories,
  onSelect,
  onAdd,
}: {
  accounts: Account[];
  online: boolean;
  subtitle: string;
  stories: boolean;
  onSelect: (a: Account) => void;
  onAdd: () => void;
}) {
  return (
    <div className="importerScroll accountPage">
      <div className="accountIntro">
        <Sticker name={stories ? "UtyanStories" : "Folders_1"} />
        <h2>{stories ? "Story Archive" : "Chat Archive"}</h2>
        <p>{subtitle}</p>
      </div>
      <div className="accountList">
        {accounts.map((a) => {
          const name = accountLabel(a);
          const connected = a.id === profile ? online || !!a.owner : !!a.owner;
          return (
            <button
              key={a.id}
              type="button"
              className="accountItem"
              onClick={() => onSelect(a)}
            >
              <span
                className="avatar accountIcon"
                style={{ backgroundColor: color(a.id + name) }}
              >
                {name
                  .trim()
                  .split(/\s+/)
                  .slice(0, 2)
                  .map((part) => Array.from(part)[0])
                  .join("")
                  .toUpperCase()}
              </span>
              <span className="clip flex">
                <b>{name}</b>
                <small>
                  {a.owner
                    ? "Telegram ID " + a.owner
                    : connected
                      ? "Connected"
                      : "Not connected"}
                </small>
              </span>
              <Icon name="next" size={20} />
            </button>
          );
        })}
        <button type="button" className="addAccount" onClick={onAdd}>
          <Icon name="adduser" />
          Add account
        </button>
      </div>
    </div>
  );
}

function AddAccountView() {
  const [busy, wait] = useState(false),
    [error, fail] = useState("");
  return (
    <div className="importerScroll">
      <article className="card">
        <h2>Add account</h2>
        <form
          className="credentials"
          onSubmit={async (e) => {
            e.preventDefault();
            wait(true);
            fail("");
            try {
              const value = new FormData(e.currentTarget).get("name");
              const result = await api<{ id: string }>("accounts", { value });
              switchProfile(result.id, "auth");
            } catch (err) {
              fail(String(err));
            } finally {
              wait(false);
            }
          }}
        >
          <label>
            <span>Local account name</span>
            <input
              maxLength={80}
              name="name"
              placeholder="Personal, Work…"
              autoFocus
            />
          </label>
          <p>Each account has its own chats, files and Telegram session.</p>
          {error && <p className="error">{error}</p>}
          <button disabled={busy} className="primary">
            {busy ? "Creating…" : "Continue to Telegram"}
            <ArrowRight size={19} />
          </button>
        </form>
      </article>
    </div>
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

createRoot(document.getElementById("root")!).render(<App />);
