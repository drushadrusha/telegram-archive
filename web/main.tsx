import { StoryArchivePanel } from "./stories";
import { SettingsApp } from "./settings";
import { profile, base, api, warn, color, type Status } from "./api";
import {
  telegramClose,
  useTelegramBackButton,
  useTelegramWebAppTheme,
} from "./telegramWebApp";
import { Loading } from "./loading";
import { useDialogs, DialogList, LiveChat } from "./dialogs";
import { Telegram, Backups, Cooldown } from "./backup";
import { Wallpaper, readWallpaper } from "./wallpaper";
import "./global.css";
import React, { useState, useEffect, useCallback } from "react";
import { createRoot } from "react-dom/client";
import {
  Archive,
  Search,
  ArrowLeft,
  ArrowRight,
  LockKeyhole,
  CloudDownload,
  Eye,
  EyeOff,
  ShieldCheck,
  Plus,
  ChevronRight,
  User,
  History,
  X,
} from "lucide-react";
import styles from "./style.module.css";

type Account = { id: string; label: string; display: string; owner?: string };
type View = "accounts" | "addAccount" | "auth" | "chats" | "backup";

const accountLabel = (a: Account) =>
  a.label || a.display || (a.id === "main" ? "Main account" : "New account");

function switchProfile(id: string, step: "chats" | "auth") {
  sessionStorage.setItem("profile", id);
  sessionStorage.setItem("autoStep", step);
  location.reload();
}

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
    [accounts, setAccounts] = useState<Account[]>(),
    [locked, lock] = useState(false),
    [setup, initialize] = useState(false),
    [notice, notify] = useState(""),
    [theme] = useState(localStorage.theme || "System");
  useTelegramWebAppTheme();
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
  const loadAccounts = useCallback(
    () =>
      api<Account[]>("accounts")
        .then(setAccounts)
        .catch(() => setAccounts([])),
    [],
  );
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
        await Promise.all([load(), loadAccounts()]);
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
  }, [locked, loadAccounts]);
  return (
    <main className={styles.app}>
      {(!s || !accounts) && <Wallpaper value="Auto" />}
      {locked ? (
        <Unlock
          setup={setup}
          enter={() => {
            initialize(false);
            lock(false);
          }}
        />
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
        <div className="day">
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
  const [wallpaper] = useState(readWallpaper);
  const dialogs = useDialogs(s, !isStories && view === "chats");
  const activeAccount = accounts.find((a) => a.id === profile);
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

  return (
    <>
      <Wallpaper value={wallpaper} />
      <div className="importerShell">
        <div className="importerPanel">
          {s.wait > 0 && <Cooldown until={s.wait} />}
          {view === "accounts" && (
            <AccountsView
              accounts={accounts}
              online={online}
              title={isStories ? "Story Archive" : "Chat Archive"}
              subtitle={
                isStories
                  ? "Select a Telegram account to archive stories."
                  : "Select a Telegram account to archive chats."
              }
              icon={isStories ? <History /> : <Archive />}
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
          {view === "addAccount" && (
            <AddAccountView onBack={() => setView("accounts")} />
          )}
          {view === "auth" && (
            <>
              <header className="appHeader">
                {canGoBackFromAuth && (
                  <button
                    type="button"
                    className="appIconBtn"
                    aria-label="Back to accounts"
                    onClick={() => setView("accounts")}
                  >
                    <ArrowLeft size={20} />
                  </button>
                )}
                <h1 className="appHeaderTitle">Connect account</h1>
                <span className="appHeaderSpacer" />
                <button
                  type="button"
                  className="appIconBtn"
                  aria-label="Close"
                  onClick={telegramClose}
                >
                  <X size={20} />
                </button>
              </header>
              <div className="importerScroll">
                <Telegram s={s} />
              </div>
            </>
          )}
          {view === "chats" &&
            (isStories ? (
              <>
                <header className="appHeader">
                  <button
                    type="button"
                    className="appIconBtn"
                    aria-label="Back to accounts"
                    onClick={() => {
                      void reloadAccounts();
                      setView("accounts");
                    }}
                  >
                    <ArrowLeft size={20} />
                  </button>
                  <span className="appHeaderText">
                    <h1 className="appHeaderTitle">
                      {activeAccount ? accountLabel(activeAccount) : "Stories"}
                    </h1>
                    <small>Select stories to archive</small>
                  </span>
                  <button
                    type="button"
                    className="appIconBtn"
                    aria-label="Close"
                    onClick={telegramClose}
                  >
                    <X size={20} />
                  </button>
                </header>
                <StoryArchivePanel connected={online} />
              </>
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
                <header className="appHeader">
                  <button
                    type="button"
                    className="appIconBtn"
                    aria-label="Back to accounts"
                    onClick={() => {
                      setQ("");
                      dialogs.choose([]);
                      dialogs.select("");
                      void reloadAccounts();
                      setView("accounts");
                    }}
                  >
                    <ArrowLeft size={20} />
                  </button>
                  <span className="appHeaderText">
                    <h1 className="appHeaderTitle">
                      {activeAccount ? accountLabel(activeAccount) : "Chats"}
                    </h1>
                    <small>Select chats to archive</small>
                  </span>
                  {activeJob && (
                    <button
                      type="button"
                      className="appIconBtn"
                      title="Current backup"
                      aria-label="Current backup"
                      onClick={() => setView("backup")}
                    >
                      <CloudDownload size={20} />
                    </button>
                  )}
                  <button
                    type="button"
                    className="appIconBtn"
                    aria-label="Close"
                    onClick={telegramClose}
                  >
                    <X size={20} />
                  </button>
                </header>
                <div className="search importerSearch">
                  <Search size={19} />
                  <input
                    placeholder="Search Telegram"
                    value={q}
                    onChange={(e) => setQ(e.target.value)}
                  />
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
            <>
              <header className="appHeader">
                <button
                  type="button"
                  className="appIconBtn"
                  aria-label="Back to chats"
                  onClick={() => setView("chats")}
                >
                  <ArrowLeft size={20} />
                </button>
                <h1 className="appHeaderTitle">Backup</h1>
                <span className="appHeaderSpacer" />
                <button
                  type="button"
                  className="appIconBtn"
                  aria-label="Close"
                  onClick={telegramClose}
                >
                  <X size={20} />
                </button>
              </header>
              <div className="importerScroll">
                <Backups s={s} start={start} focus />
              </div>
            </>
          )}
        </div>
      </div>
    </>
  );
}

function AccountsView({
  accounts,
  online,
  title = "Chat Archive",
  subtitle = "Select a Telegram account to archive chats.",
  onSelect,
  onAdd,
}: {
  accounts: Account[];
  online: boolean;
  title?: string;
  subtitle?: string;
  icon?: React.ReactNode;
  onSelect: (a: Account) => void;
  onAdd: () => void;
}) {
  return (
    <>
      <header className="appHeader">
        <h1 className="appHeaderTitle">{title}</h1>
        <span className="appHeaderSpacer" />
        <button
          type="button"
          className="appIconBtn"
          aria-label="Close"
          onClick={telegramClose}
        >
          <X size={20} />
        </button>
      </header>
      <div className="importerScroll accountPage">
        <p className="accountSubtitle">{subtitle}</p>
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
                  style={{ backgroundColor: color(a.id) }}
                >
                  {name ? name.slice(0, 1).toUpperCase() : <User size={22} />}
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
                <ChevronRight size={20} className="accountChevron" />
              </button>
            );
          })}
        </div>
        <div className="accountActions">
          <button type="button" className="primary" onClick={onAdd}>
            <Plus size={18} />
            Add account
          </button>
        </div>
      </div>
    </>
  );
}

function AddAccountView({ onBack }: { onBack: () => void }) {
  const [busy, wait] = useState(false),
    [error, fail] = useState("");
  return (
    <>
      <header className="appHeader">
        <button
          type="button"
          className="appIconBtn"
          aria-label="Back to accounts"
          onClick={onBack}
        >
          <ArrowLeft size={20} />
        </button>
        <h1 className="appHeaderTitle">Add account</h1>
        <span className="appHeaderSpacer" />
        <button
          type="button"
          className="appIconBtn"
          aria-label="Close"
          onClick={telegramClose}
        >
          <X size={20} />
        </button>
      </header>
      <div className="importerScroll">
        <article className="card">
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
              Local account name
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

createRoot(document.getElementById("root")!).render(<App />);
