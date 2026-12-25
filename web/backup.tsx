import { Icon, Sticker } from "./telegramUI";
import { Loading } from "./loading";
import {
  CategoryChoice,
  SelectionContext,
  Review,
  toggleFile,
  included,
  type Payload,
} from "./selection";
import React, { useEffect, useState } from "react";
import { QRCodeSVG } from "qrcode.react";
import { ArrowRight, HardDrive, Clock, LockKeyhole } from "lucide-react";

import {
  api,
  bytes,
  day,
  warn,
  type Status,
  type Job,
  type Stats,
  type Group,
} from "./api";
function ApiKeys({ saved }: { saved: () => void }) {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  return (
    <form
      className="credentials"
      onSubmit={async (e) => {
        e.preventDefault();
        const f = e.currentTarget;
        setBusy(true);
        setError("");
        try {
          await api("settings/telegram", Object.fromEntries(new FormData(f)));
          f.reset();
          sessionStorage.removeItem("loaded");
          saved();
        } catch (err) {
          setError((err as Error).message);
        } finally {
          setBusy(false);
        }
      }}
    >
      <p>
        Open{" "}
        <a href="https://my.telegram.org/apps" target="_blank" rel="noreferrer">
          API development tools
        </a>{" "}
        and enter your application credentials.
      </p>
      <label>
        <span>API ID</span>
        <input
          required
          name="apiID"
          inputMode="numeric"
          autoComplete="off"
          placeholder="Numeric application ID"
        />
      </label>
      <label>
        <span>API Hash</span>
        <input
          required
          type="password"
          name="apiHash"
          autoComplete="off"
          spellCheck={false}
          placeholder="32 hexadecimal characters"
        />
      </label>
      <small>
        Saved encrypted on this server. You’ll sign in to Telegram next.
      </small>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      <button disabled={busy} className="primary">
        {busy ? "Saving…" : "Save and connect"} <ArrowRight />
      </button>
    </form>
  );
}
export function Telegram({ s, back }: { s: Status; back?: () => void }) {
  const [saved, save] = useState(false),
    [val, set] = useState("");
  const action = (method: string) =>
    api("telegram/auth/" + method, { value: val })
      .then(() => set(""))
      .catch(warn);
  const step = s.state === "login" ? "phone" : s.state;
  return (
    <article className="card">
      {!s.qr && <Sticker name="TwoFactorSetupMonkeyIdle" />}
      <h2>Connect Telegram</h2>
      <p>
        This unofficial app uses the Telegram API to back up chats to your own
        storage.
      </p>
      {s.state === "unconfigured" ? (
        <>
          {saved ? (
            <p>Starting Telegram…</p>
          ) : (
            <ApiKeys saved={() => save(true)} />
          )}
          {back && (
            <button type="button" onClick={back}>
              Back
            </button>
          )}
        </>
      ) : s.state === "wrong account" ? (
        <button onClick={() => action("logout")}>
          Disconnect and use the original account
        </button>
      ) : s.qr ? (
        <>
          <div className="qr">
            <QRCodeSVG value={s.qr} size={206} />
          </div>
          <p>Open Settings → Devices → Link Desktop Device on your phone.</p>
        </>
      ) : ["phone", "code", "password"].includes(step) ? (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            action(step);
          }}
        >
          {step === "phone" && (
            <>
              <button
                className="primary"
                type="button"
                onClick={() => action("qr")}
              >
                <Icon name="qr" />
                Log in with QR code
              </button>
              <p>or use your phone number</p>
            </>
          )}
          <input
            required
            autoComplete="off"
            type={step === "password" ? "password" : "text"}
            value={val}
            onChange={(e) => set(e.target.value)}
            placeholder={
              step === "phone"
                ? "+1 234 567 890"
                : step === "code"
                  ? "Login code"
                  : "Two-step verification password"
            }
          />
          <button className="primary">
            Continue <ArrowRight />
          </button>
        </form>
      ) : (
        <p>
          <Loading>Connecting to Telegram…</Loading>
        </p>
      )}
      {s.error && <p className="error">{s.error}</p>}
      {["login", "connecting"].includes(s.state) && (
        <details>
          <summary>Edit API credentials</summary>
          <ApiKeys saved={() => warn("Credentials saved. Reconnecting…")} />
        </details>
      )}
      {["authorizing", "password", "code"].includes(step) && (
        <button onClick={() => action("reset")}>Cancel sign-in</button>
      )}
    </article>
  );
}
const colors = [
  "#389ce7",
  "#65c479",
  "#9a7de8",
  "#ffab4a",
  "#eb738b",
  "#48bdbc",
];
type FileRow = {
  chats?: string;
  key: string;
  name: string;
  size: number;
  title: string;
  id: number;
  saved: number;
};
function Category({
  job,
  chat,
  g,
  children,
}: {
  job: number;
  chat?: string;
  g: Group;
  children: React.ReactNode;
}) {
  const ctx = React.useContext(SelectionContext);
  const [files, set] = useState<FileRow[]>([]),
    [loading, wait] = useState(false),
    [error, fail] = useState("");
  async function more() {
    if (loading) return;
    wait(true);
    fail("");
    try {
      const q = new URLSearchParams({
        kind: g.kind,
        chat: chat || "",
        offset: String(files.length),
      });
      const rows = await api<FileRow[]>("scans/" + job + "/files?" + q);
      if (!rows.length) fail("This estimate is no longer available.");
      set([...files, ...rows]);
    } catch (e) {
      fail(String(e));
    } finally {
      wait(false);
    }
  }
  return (
    <details
      className="category"
      onToggle={(e) => {
        if (e.currentTarget.open && !files.length) void more();
      }}
    >
      <summary className="stat">{children}</summary>
      {files.map((f) => (
        <label className="fileLine" key={f.key}>
          {ctx && (
            <input
              className="mediaCheck"
              type="checkbox"
              aria-label={"Include " + (f.name || f.key)}
              disabled={!!f.saved}
              checked={!!f.saved || included(ctx.selection, g.kind, f.key)}
              onChange={() =>
                toggleFile(ctx.update, f.key, {
                  kind: g.kind,
                  size: f.size,
                  chats: JSON.parse(f.chats || "[]"),
                })
              }
            />
          )}
          <span>
            {f.name || f.key}
            <small>
              {f.title}
              {f.id > 0 ? " · #" + f.id : ""}
              {f.saved ? " · Already archived" : ""}
            </small>
          </span>
          <b>{f.size ? bytes(f.size) : "Unknown"}</b>
        </label>
      ))}
      {error && <small className="error">{error}</small>}
      {loading ? (
        <Loading>Loading files…</Loading>
      ) : (
        files.length < (g.originalCount ?? g.count) && (
          <button onClick={more}>Show more files</button>
        )
      )}
    </details>
  );
}
function Groups({
  groups,
  job,
  chat,
}: {
  groups: Group[];
  job?: number;
  chat?: string;
}) {
  return (
    <>
      <div className="bar">
        {groups.map((g, i) => (
          <i key={g.kind} style={{ background: colors[i % 6], flex: g.size }} />
        ))}
      </div>
      {groups.map((g, i) => {
        const content = (
          <>
            {job && !chat && <CategoryChoice group={g} />}
            <i style={{ background: colors[i % 6] }} />
            {g.kind}
            <small>
              {g.count.toLocaleString("en")}
              {g.originalCount !== undefined && g.originalCount !== g.count
                ? " / " + g.originalCount.toLocaleString("en")
                : ""}
              {g.unknown ? " · " + g.unknown + " unknown sizes" : ""}
            </small>
            <b>{bytes(g.size)}</b>
          </>
        );
        return job ? (
          <Category key={g.kind} job={job} g={g} chat={chat}>
            {content}
          </Category>
        ) : (
          <div className="stat" key={g.kind}>
            {content}
          </div>
        );
      })}
    </>
  );
}
function Estimate({ v, job }: { v: Stats; job?: number }) {
  return (
    <>
      <p>
        {v.count.toLocaleString("en")} messages{" "}
        {v.first && " · " + day(v.first) + " – " + day(v.last)}
      </p>
      <Groups groups={v.groups} job={job} chat={v.id} />
      {!job && !!v.excluded && (
        <small>
          {v.excluded} files excluded · {bytes(v.excludedBytes || 0)}
        </small>
      )}
      {v.unsupported > 0 && (
        <p className="error">
          {v.unsupported} messages have unavailable or unsupported media
        </p>
      )}
      {Object.entries({
        "Estimated metadata": v.metadata,
        "Estimated total": v.total,
        "Already archived": v.saved,
        "Additional space": v.required,
        "Available on media volume": v.free,
      }).map(([k, n]) => (
        <div key={k} className="stat">
          {k}
          <b>{bytes(n)}</b>
        </div>
      ))}
      {v.chats?.map((x) => (
        <details key={x.id || x.title}>
          <summary>{x.title}</summary>
          <Estimate v={x} job={x.id ? job : undefined} />
        </details>
      ))}
    </>
  );
}
export function Backups({
  s,
  start,
  focus,
  review,
}: {
  focus?: boolean;
  review?: () => void;
  s: Status;
  start: (ids: string[], full: boolean) => void;
}) {
  const [loaded, ready] = useState(false),
    [jobs, list] = useState<Job[]>([]),
    [issues, report] = useState<{ key: string; issue: string }[]>([]);
  const event = s.job[0];
  const current = jobs[0];
  const [error, fail] = useState("");
  const [revision, refresh] = useState(0);
  useEffect(() => {
    let active = true;
    api<Job[]>("backups")
      .then((data) => {
        if (active) {
          list(data);
          ready(true);
        }
      })
      .catch((e) => fail(e.message));
    return () => {
      active = false;
    };
  }, [event?.id, event?.state, revision]);
  useEffect(() => {
    if (current?.state === "Incomplete")
      api<typeof issues>("issues").then(report).catch(warn);
  }, [current?.id, current?.state]);
  const act = (path: string, selection?: Payload) =>
    api("backups" + (path ? "/" + current.id + "/" + path : ""), {
      id: current.id,
      ...selection,
    })
      .then(() => {
        fail("");
        refresh((n) => n + 1);
      })
      .catch((e) => fail(e.message));
  return (
    <article>
      {!focus && <h2>Backup history</h2>}
      {error && <p className="error">{error}</p>}
      {!error && !loaded && (
        <p>
          <Loading>{focus ? "Preparing scan…" : "Loading backups…"}</Loading>
        </p>
      )}
      {loaded && !focus && !current && (
        <p>
          No backups yet. Select chats in Telegram to start your first scan.
        </p>
      )}
      {(focus ? jobs.slice(0, 1) : jobs).map((j, i) => {
        const v: Stats | null = JSON.parse(j.estimate),
          a = event?.id === j.id && event.state === j.state ? event : j,
          ids: string[] = JSON.parse(j.selected);
        return (
          <section key={j.id}>
            <div className="stat">
              <strong>
                {a.approval > 0 && a.state === a.phase
                  ? "Waiting for Telegram approval"
                  : a.state}
              </strong>
              <small>
                #{j.id} · {day(j.created)}
              </small>
            </div>
            {a.issue && <p className="error">{a.issue}</p>}
            {a.approval > 0 && a.state === a.phase && (
              <p>
                Tap <b>Allow</b> in the export request on your phone. The
                archive checks automatically every 10 seconds and resumes after
                approval. Without approval, Telegram allows the export after{" "}
                {new Date(a.approval * 1000).toLocaleString("en")}.
              </p>
            )}
            {a.state === "Scanning" && !a.approval && (
              <p>
                <Loading>
                  {a.progress.toLocaleString("en")} messages scanned
                </Loading>
              </p>
            )}
            {!i && issues.length > 0 && a.state === "Incomplete" && (
              <details>
                <summary>View issues</summary>
                {issues.map((x) => (
                  <p key={x.key}>
                    {x.key} · {x.issue}
                  </p>
                ))}
              </details>
            )}
            {["Verifying", "Cancelling"].includes(a.state) && (
              <div
                role="progressbar"
                aria-label={a.state}
                className="runningBar"
              />
            )}
            {a.state === "Downloading" && (
              <>
                <progress value={a.progress} max={v ? v.required : 1} />
                <p>{bytes(a.progress)} transferred</p>
              </>
            )}
            {v &&
              (a.state === "Awaiting confirmation" ? (
                !focus ? (
                  <button onClick={review}>Review backup</button>
                ) : (
                  <>
                    <Review
                      key={j.id}
                      job={j.id}
                      original={v}
                      start={(payload) => act("", payload)}
                    >
                      {(stats) => (
                        <>
                          <Estimate v={stats} job={j.id} />
                          <p>
                            Sizes are estimates. Previews may use additional
                            space. Keep 512 MiB free.
                          </p>
                          {(v.linked || [])
                            .filter((c) => !ids.includes(c.id))
                            .map((c) => (
                              <button
                                key={c.id}
                                onClick={async () => {
                                  await act("cancel");
                                  for (let n = 0; n < 60; n++) {
                                    await new Promise((r) =>
                                      setTimeout(r, 1000),
                                    );
                                    if (
                                      (await api<Status>("status")).job[0]
                                        .state === "Cancelled"
                                    ) {
                                      start([...ids, c.id], true);
                                      return;
                                    }
                                  }
                                  warn(
                                    "Cancellation pending. Select the discussion group in Telegram once ready.",
                                  );
                                }}
                              >
                                Include discussion group “{c.title}” and rescan
                              </button>
                            ))}
                        </>
                      )}
                    </Review>
                  </>
                )
              ) : (
                <details>
                  <summary>
                    {ids.length} chats · {bytes(v.total)}
                  </summary>
                  <Estimate v={v} />
                </details>
              ))}
            {!i && (focus || a.state !== "Awaiting confirmation") && (
              <div className="line">
                {["Scanning", "Downloading", "Verifying"].includes(a.state) && (
                  <button onClick={() => act("pause")}>Pause</button>
                )}
                {a.state === "Paused" && (
                  <button onClick={() => act("resume")}>Resume</button>
                )}
                {a.state === "Incomplete" && (
                  <button onClick={() => act("retry")}>
                    Retry failed files
                  </button>
                )}
                {![
                  "Completed",
                  "Cancelled",
                  "Cancelling",
                  "Incomplete",
                ].includes(a.state) && (
                  <button onClick={() => act("cancel")}>Cancel</button>
                )}
              </div>
            )}
          </section>
        );
      })}
    </article>
  );
}
export function Cooldown({ until }: { until: number }) {
  const [now, tick] = useState(Date.now());
  useEffect(() => {
    const t = setInterval(() => tick(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  const n = until - Math.floor(now / 1000);
  return n > 0 ? (
    <div className="cool">
      <Clock />
      Telegram cooldown · {Math.floor(n / 3600)}h {Math.floor(n / 60) % 60}m{" "}
      {n % 60}s left
    </div>
  ) : null;
}
export function Storage() {
  const [error, fail] = useState("");
  const [v, set] = useState<{
    free: number;
    database: number;
    groups: Group[];
  }>();
  useEffect(() => {
    api<NonNullable<typeof v>>("storage")
      .then(set)
      .catch((e) => fail(e.message));
  }, []);
  return (
    <article>
      <h2>Storage</h2>
      {!v &&
        (error ? (
          <p className="error">{error}</p>
        ) : (
          <Loading>Checking storage…</Loading>
        ))}
      {v && (
        <>
          <div className="line">
            <HardDrive />
            {bytes(v.groups.reduce((a, g) => a + g.size, 0))} of original media
          </div>
          <Groups groups={v.groups} />
          <p>{bytes(v.free)} available for media</p>
          <p>{bytes(v.database)} available on database volume</p>
        </>
      )}
    </article>
  );
}
export function Settings({
  children,
  s,
  theme,
  change,
}: {
  s: Status;
  children: React.ReactNode;
  theme: string;
  change: (t: string) => void;
}) {
  return (
    <article>
      <h2>Settings</h2>
      <h3>Appearance</h3>
      <div className="tabs">
        {["System", "Light", "Dark"].map((t) => (
          <button
            key={t}
            className={theme === t ? "active" : ""}
            onClick={() => change(t)}
          >
            {t}
          </button>
        ))}
      </div>
      {children}
      <h3>Telegram · {s.state}</h3>
      {["login", "connecting", "unconfigured"].includes(s.state) && (
        <details>
          <summary>
            {s.state === "unconfigured"
              ? "Set up Telegram"
              : "Edit API credentials"}
          </summary>
          <ApiKeys
            saved={() => warn("Credentials saved. Open Telegram to sign in.")}
          />
        </details>
      )}
      <p>
        Backups run manually, one at a time. Requests automatically pause during
        Telegram cooldowns.
      </p>
      {s.state === "ready" && (
        <button
          onClick={() =>
            api("telegram/auth/logout", {})
              .then(() => sessionStorage.clear())
              .catch(warn)
          }
        >
          Disconnect Telegram
        </button>
      )}
      <h3>Telegram request interval</h3>
      <div className="tabs">
        {[600, 1200, 2400].map((ms) => (
          <button
            key={ms}
            className={s.pace === ms ? "active" : ""}
            onClick={() =>
              api("settings/pace", { value: String(ms) }).catch(warn)
            }
          >
            {ms / 1000} s
          </button>
        ))}
      </div>
      <p>
        Minimum pause after each Telegram API response. Longer pauses slow down
        previews and backups. Telegram can require additional waits. Reading
        your local archive is unaffected.
      </p>
      <h3>Archive password</h3>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          const f = e.currentTarget;
          api("auth/password", Object.fromEntries(new FormData(f)))
            .then(() => {
              f.reset();
              warn("Password updated");
            })
            .catch(warn);
        }}
      >
        <input
          required
          name="password"
          type="password"
          placeholder="Current password"
        />
        <input
          required
          minLength={12}
          name="value"
          type="password"
          placeholder="New password · 12+ characters"
        />
        <button>Change password</button>
      </form>
      <button
        className="primary"
        onClick={() =>
          api("auth/logout", {})
            .then(() => location.reload())
            .catch(warn)
        }
      >
        <LockKeyhole />
        Lock archive
      </button>
    </article>
  );
}
