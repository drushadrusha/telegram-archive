import "@telegram-apps/telegram-ui/dist/styles.css";
import React, { useEffect, useState } from "react";
import {
  AppRoot,
  Avatar,
  Badge,
  Banner,
  Button,
  Cell,
  Checkbox,
  Input,
  List,
  Placeholder,
  Progress,
  Section,
  Spinner,
} from "@telegram-apps/telegram-ui";
import {
  CheckCircle2,
  CloudDownload,
  ExternalLink,
  Lock,
  Pause,
  Play,
  RefreshCw,
  Square,
} from "lucide-react";
import { api, color, type Chat, type Job, type Status } from "./api";

type TGTheme = "light" | "dark";

function detectAppearance(): TGTheme {
  return window.matchMedia?.("(prefers-color-scheme: dark)").matches
    ? "dark"
    : "light";
}

function initials(title: string) {
  return (title || "?")
    .split(/\s+/)
    .slice(0, 2)
    .map((p) => p[0] || "")
    .join("")
    .toUpperCase();
}

export function MiniApp() {
  const [appearance, setAppearance] = useState<TGTheme>(detectAppearance);
  const [locked, setLocked] = useState<boolean | null>(null);
  const [setup, setSetup] = useState(false);
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [authError, setAuthError] = useState("");
  const [status, setStatus] = useState<Status | null>(null);
  const [chats, setChats] = useState<Chat[]>([]);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [filter, setFilter] = useState("");
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");

  useEffect(() => {
    const mq = window.matchMedia?.("(prefers-color-scheme: dark)");
    if (!mq) return;
    const onChange = (e: MediaQueryListEvent) =>
      setAppearance(e.matches ? "dark" : "light");
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, []);

  useEffect(() => {
    const onLocked = () => setLocked(true);
    window.addEventListener("locked", onLocked);
    api<{ needed: boolean }>("auth/setup")
      .then((res) => {
        setSetup(res.needed);
        if (res.needed) {
          setLocked(true);
          return;
        }
        return api<Status>("status")
          .then((s) => {
            setStatus(s);
            setLocked(false);
          })
          .catch(() => setLocked(true));
      })
      .catch(() => setLocked(true));
    return () => window.removeEventListener("locked", onLocked);
  }, []);

  useEffect(() => {
    if (locked !== false) return;
    loadDialogs();
    const timer = window.setInterval(() => {
      api<Status>("status")
        .then(setStatus)
        .catch(() => {});
    }, 3000);
    return () => clearInterval(timer);
  }, [locked]);

  function loadDialogs() {
    api<Chat[]>("telegram/dialogs")
      .then((list) => setChats(Array.isArray(list) ? list : []))
      .catch(() => {
        api<Chat[]>("chats")
          .then((list) => setChats(Array.isArray(list) ? list : []))
          .catch(() => {});
      });
  }

  async function unlock(e: React.FormEvent) {
    e.preventDefault();
    setAuthError("");
    if (setup && password !== confirm) {
      setAuthError("Passwords do not match.");
      return;
    }
    setBusy(true);
    try {
      await api(
        setup ? "auth/setup" : "auth/login",
        setup ? { password } : { password, value: "" },
      );
      const s = await api<Status>("status");
      setStatus(s);
      setSetup(false);
      setLocked(false);
      setPassword("");
      setConfirm("");
    } catch (err) {
      setAuthError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  async function refreshDialogs() {
    setBusy(true);
    setNotice("");
    try {
      await api("telegram/dialogs", {});
      loadDialogs();
    } catch (err) {
      setNotice(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  async function scanSelected() {
    if (!selected.size) return;
    setBusy(true);
    setNotice("");
    try {
      await api("scans", { chats: Array.from(selected), full: false });
      setStatus(await api<Status>("status"));
      setSelected(new Set());
      setNotice("Scan started.");
    } catch (err) {
      setNotice(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  async function jobAction(job: Job, action: "start" | "pause" | "resume" | "cancel") {
    setBusy(true);
    setNotice("");
    try {
      if (action === "start") {
        await api("backups", { id: job.id });
      } else {
        await api("backups/" + action, { id: job.id });
      }
      setStatus(await api<Status>("status"));
    } catch (err) {
      setNotice(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  function toggleChat(id: string) {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  const activeJob = status?.job?.[0];
  const filtered = chats.filter((c) =>
    c.title.toLowerCase().includes(filter.trim().toLowerCase()),
  );

  return (
    <AppRoot appearance={appearance} platform="base">
      <div
        style={{
          minHeight: "100vh",
          background: "var(--tgui--secondary_bg_color)",
          color: "var(--tgui--text_color)",
          paddingBottom: 24,
        }}
      >
        {locked === null ? (
          <Placeholder
            header="Archive Manager"
            description="Connecting to local archive…"
          >
            <Spinner size="l" />
          </Placeholder>
        ) : locked ? (
          <List>
            <Placeholder
              header={setup ? "Create archive password" : "Unlock Archive"}
              description={
                setup
                  ? "Choose a password (12+ characters) to protect local access."
                  : "Enter your archive password to manage chats and backups."
              }
            >
              <Lock size={40} opacity={0.7} />
            </Placeholder>
            <form onSubmit={unlock}>
              <Section>
                <Input
                  type="password"
                  header="Archive password"
                  placeholder="Enter password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                />
                {setup && (
                  <Input
                    type="password"
                    header="Confirm password"
                    placeholder="Repeat password"
                    value={confirm}
                    onChange={(e) => setConfirm(e.target.value)}
                  />
                )}
              </Section>
              {authError && (
                <Section>
                  <Banner type="section" header={authError} />
                </Section>
              )}
              <div style={{ padding: "12px 16px" }}>
                <Button type="submit" size="l" stretched disabled={busy}>
                  {setup ? "Create password" : "Unlock"}
                </Button>
              </div>
            </form>
          </List>
        ) : (
          <List>
            <Section
              header="Archive Manager"
              footer={`Telegram status: ${status?.state || "unknown"}`}
            >
              <Cell
                subtitle={
                  status?.state === "ready"
                    ? "Connected to Telegram API"
                    : status?.error || "Open full settings to connect Telegram"
                }
                after={
                  <Button
                    size="s"
                    mode="bezeled"
                    before={<ExternalLink size={16} />}
                    onClick={() => window.open("/", "_blank")}
                  >
                    Full UI
                  </Button>
                }
              >
                {status?.state === "ready" ? (
                  <span style={{ display: "inline-flex", gap: 6, alignItems: "center" }}>
                    <CheckCircle2 size={16} color="var(--tgui--link_color)" />
                    Connected
                  </span>
                ) : (
                  "Telegram disconnected"
                )}
              </Cell>
            </Section>

            {notice && (
              <Section>
                <Banner type="section" header={notice} />
              </Section>
            )}

            {activeJob && (
              <Section header={`Backup job #${activeJob.id}`}>
                <Cell
                  subtitle={`${activeJob.phase || activeJob.state}${activeJob.issue ? " · " + activeJob.issue : ""}`}
                >
                  {activeJob.state}
                </Cell>
                <div style={{ padding: "4px 16px 12px" }}>
                  <Progress value={Math.max(0, Math.min(100, activeJob.progress || 0))} />
                </div>
                <div
                  style={{
                    display: "flex",
                    gap: 8,
                    padding: "0 16px 12px",
                    flexWrap: "wrap",
                  }}
                >
                  {activeJob.state === "ready" && (
                    <Button
                      size="s"
                      before={<CloudDownload size={16} />}
                      disabled={busy}
                      onClick={() => jobAction(activeJob, "start")}
                    >
                      Start Backup
                    </Button>
                  )}
                  {activeJob.state === "running" && (
                    <Button
                      size="s"
                      mode="bezeled"
                      before={<Pause size={16} />}
                      disabled={busy}
                      onClick={() => jobAction(activeJob, "pause")}
                    >
                      Pause
                    </Button>
                  )}
                  {activeJob.state === "paused" && (
                    <Button
                      size="s"
                      before={<Play size={16} />}
                      disabled={busy}
                      onClick={() => jobAction(activeJob, "resume")}
                    >
                      Resume
                    </Button>
                  )}
                  {["ready", "running", "paused", "scanning"].includes(
                    activeJob.state,
                  ) && (
                    <Button
                      size="s"
                      mode="plain"
                      before={<Square size={16} />}
                      disabled={busy}
                      onClick={() => jobAction(activeJob, "cancel")}
                    >
                      Cancel
                    </Button>
                  )}
                </div>
              </Section>
            )}

            <Section
              header={`Chats (${filtered.length})`}
              footer={
                selected.size > 0
                  ? `${selected.size} selected for scan`
                  : "Select chats to scan and back up"
              }
            >
              <Input
                placeholder="Filter chats…"
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
              />
              <div
                style={{
                  display: "flex",
                  gap: 8,
                  padding: "8px 16px 12px",
                }}
              >
                <Button
                  size="s"
                  mode="bezeled"
                  before={<RefreshCw size={16} />}
                  disabled={busy}
                  onClick={refreshDialogs}
                >
                  Refresh
                </Button>
                <Button
                  size="s"
                  before={<CloudDownload size={16} />}
                  disabled={busy || selected.size === 0}
                  onClick={scanSelected}
                >
                  Scan selected ({selected.size})
                </Button>
              </div>
              {filtered.length === 0 ? (
                <Cell subtitle="Connect Telegram or open Full UI to import chats.">
                  No chats found
                </Cell>
              ) : (
                filtered.slice(0, 100).map((c) => {
                  const isChecked = selected.has(c.id);
                  const badge = c.archived
                    ? "Archived"
                    : c.backup === "incomplete"
                      ? "Incomplete"
                      : "";
                  return (
                    <Cell
                      key={c.id}
                      Component="label"
                      before={
                        <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
                          <Checkbox
                            checked={isChecked}
                            onChange={() => toggleChat(c.id)}
                          />
                          <Avatar
                            size={40}
                            acronym={initials(c.title)}
                            style={{ background: color(c.id) }}
                          />
                        </div>
                      }
                      subtitle={c.kind || "Chat"}
                      after={
                        badge ? (
                          <Badge type="number" mode="secondary">
                            {badge}
                          </Badge>
                        ) : undefined
                      }
                    >
                      {c.title}
                    </Cell>
                  );
                })
              )}
            </Section>
          </List>
        )}
      </div>
    </AppRoot>
  );
}
