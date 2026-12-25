import { Icon, Sticker } from "./telegramUI";
import { emojiText } from "./emoji";
import { Loading } from "./loading";
import { base } from "./api";
import { usePosition, ToBottom } from "./position";
import React, { useEffect, useState, useRef } from "react";
import {
  RefreshCw,
  CloudCheck,
  Cloud,
  CloudAlert,
  Archive,
  ArrowRight,
} from "lucide-react";
import {
  api,
  day,
  time,
  warn,
  miniAppAuthHeaders,
  type Status,
  type Chat,
  type Msg,
} from "./api";
import { Avatar, Bubble } from "./bubble";
import { useTelegramMainButton } from "./telegramWebApp";

export function useDialogs(s: Status, active: boolean) {
  const listTop = useRef(0);
  const [filter, setFilter] = useState("All chats");
  const [items, set] = useState<Chat[]>([]),
    [selected, select] = useState(""),
    [chosen, choose] = useState<string[]>([]);
  const online = s.state === "ready" || s.state === "loading";
  const job = s.job[0]?.state;
  const loading = s.state === "loading";
  const busy =
    loading ||
    ["Scanning", "Downloading", "Verifying", "Cancelling"].includes(job);
  const scanned = useRef(false);
  function refresh() {
    api("telegram/dialogs", {}).catch(warn);
  }
  useEffect(() => {
    if (!online) {
      set([]);
      select("");
      choose([]);
      scanned.current = false;
      return;
    }
    if (!active || loading) return;
    let stale = false;
    api<Chat[]>("telegram/dialogs")
      .then((rows) => {
        if (stale) return;
        rows.sort((a, b) => (a.rank ?? Infinity) - (b.rank ?? Infinity));
        set(rows);
        choose((ids) => ids.filter((id) => rows.some((c) => c.id === id)));
        if (!scanned.current && !busy && !s.error) {
          scanned.current = true;
          refresh();
        }
      })
      .catch(warn);
    return () => {
      stale = true;
    };
  }, [online, active, loading, s.revision, job]);
  const current = items.find((c) => c.id === selected);
  return {
    listTop,
    filter,
    setFilter,
    items,
    current,
    online,
    select,
    chosen,
    choose,
    loading,
    busy,
    refresh,
  };
}

// Fetch visible profile photos one at a time. Leave the embedded thumbnail
// on screen until the full small avatar arrives.
let pending = Promise.resolve();
function Photo({ c }: { c: Chat }) {
  const ref = useRef<HTMLSpanElement>(null);
  const [url, set] = useState("");
  useEffect(() => {
    if (!c.photo) return;
    let object = "",
      abort: AbortController | undefined;
    const observer = new IntersectionObserver(([entry]) => {
      if (!entry.isIntersecting) {
        abort?.abort();
        return;
      }
      const controller = new AbortController();
      abort = controller;
      const signal = controller.signal;
      pending = pending
        .then(async () => {
          if (signal.aborted || object) return;
          const res = await fetch(
            base +
              "telegram/photo?chat=" +
              encodeURIComponent(c.id) +
              "&photo=" +
              encodeURIComponent(c.photo!),
            { signal, headers: miniAppAuthHeaders() },
          );
          if (!res.ok) return;
          const blob = await res.blob();
          if (signal.aborted) return;
          object = URL.createObjectURL(blob);
          set(object);
          observer.disconnect();
        })
        .catch(() => {});
    });
    observer.observe(ref.current!);
    return () => {
      observer.disconnect();
      abort?.abort();
      if (object) URL.revokeObjectURL(object);
    };
  }, [c.id, c.photo]);
  return (
    <span className="dialogPhoto" ref={ref}>
      {url || c.thumb ? (
        <span className="avatar">
          <img src={url || c.thumb} alt="" />
        </span>
      ) : (
        <Avatar c={c} />
      )}
    </span>
  );
}
function backupLabel(c: Chat) {
  return c.backup === "Incomplete"
    ? "Incomplete"
    : c.archived
      ? "Backed up"
      : "Not backed up";
}
export function DialogList({
  dialogs: d,
  q,
  start,
  error,
}: {
  dialogs: ReturnType<typeof useDialogs>;
  q: string;
  start: (ids: string[]) => void;
  error: string;
}) {
  const { filter, listTop } = d;
  const list = useRef<HTMLDivElement>(null);
  React.useLayoutEffect(() => {
    if (list.current) list.current.scrollTop = listTop.current;
  }, [listTop]);
  const { nativeMain, nativeSecondary } = useTelegramMainButton(
    d.chosen.length > 0,
    `Scan ${d.chosen.length} selected`,
    d.busy,
    () => start(d.chosen),
    { text: "Clear", onClick: () => d.choose([]) },
  );
  const rows = d.items.filter(
    (c) =>
      c.title.toLowerCase().includes(q.trim().toLowerCase()) &&
      (filter === "All chats" ||
        (filter === "Telegram archive"
          ? !!c.folder
          : backupLabel(c) === filter)),
  );
  return (
    <>
      <div className="dialogTools">
        <label className="dialogFilter">
          {filter}
          <Icon name="down" size={18} />
          <select
            aria-label="Filter Telegram chats"
            value={filter}
            onChange={(e) => d.setFilter(e.target.value)}
          >
            {[
              "All chats",
              "Backed up",
              "Not backed up",
              "Incomplete",
              "Telegram archive",
            ].map((t) => (
              <option key={t}>{t}</option>
            ))}
          </select>
        </label>
        <small>
          {d.loading ? (
            <Loading>Refreshing…</Loading>
          ) : (
            rows.length.toLocaleString("en")
          )}
        </small>
        <button title="Refresh chats" disabled={d.busy} onClick={d.refresh}>
          <RefreshCw />
        </button>
      </div>
      {error && <small className="error">{error}</small>}
      <div
        className="list"
        ref={list}
        onScroll={(e) => {
          listTop.current = e.currentTarget.scrollTop;
        }}
      >
        {rows.map((c) => {
          const checked = d.chosen.includes(c.id);
          const toggle = () =>
            d.choose((ids) =>
              checked ? ids.filter((id) => id !== c.id) : [...ids, c.id],
            );
          const BackupIcon =
            c.backup === "Incomplete"
              ? CloudAlert
              : c.archived
                ? CloudCheck
                : Cloud;
          return (
            <div
              key={c.id}
              className={checked ? "dialogRow checked" : "dialogRow"}
            >
              <button className="chat" onClick={() => d.select(c.id)}>
                <Photo c={c} key={c.photo || c.id} />
                <span>
                  <b>{emojiText(c.title)}</b>
                  <small>{emojiText(c.snippet || c.kind)}</small>
                  <small
                    className={
                      "backupLabel " +
                      (c.backup === "Incomplete"
                        ? "incomplete"
                        : c.archived
                          ? "saved"
                          : "")
                    }
                  >
                    <BackupIcon />
                    {backupLabel(c)}
                    {c.folder ? (
                      <Archive aria-label="In Telegram archive" />
                    ) : null}
                  </small>
                </span>
                {c.date ? (
                  <small className="dialogTime">
                    {day(c.date) === day(Date.now() / 1000)
                      ? time(c.date)
                      : new Date(c.date * 1000).toLocaleDateString("en", {
                          month: "short",
                          day: "numeric",
                        })}
                  </small>
                ) : null}
              </button>
              <button
                className="pickChat"
                aria-label={"Select " + c.title + " for backup"}
                aria-pressed={checked}
                onClick={toggle}
              >
                <span className={"checkbox " + (checked ? "yes" : "")}>
                  {checked && <Icon name="check" />}
                </span>
              </button>
            </div>
          );
        })}
        {!rows.length && (
          <div className="empty">
            {d.loading ? (
              <Loading>Loading Telegram chats…</Loading>
            ) : (
              <>
                <Sticker name="UtyanSearch" />
                No chats found
              </>
            )}
          </div>
        )}
      </div>
      {d.chosen.length > 0 && !nativeSecondary && (
        <div className="scanBar">
          <button onClick={() => d.choose([])}>Clear</button>
          {!nativeMain && (
            <button
              className="primary"
              disabled={d.busy}
              onClick={() => start(d.chosen)}
            >
              Scan {d.chosen.length} selected <ArrowRight />
            </button>
          )}
        </div>
      )}
    </>
  );
}

export function LiveChat({
  chat,
  back,
  open,
  start,
  disabled,
}: {
  chat: Chat;
  back: () => void;
  open: () => void;
  start: () => void;
  disabled: boolean;
}) {
  const [items, set] = useState<Msg[]>(),
    [error, fail] = useState(""),
    [version, refresh] = useState(0);
  const { container: history, saved } = usePosition(
    "telegram-position:" + chat.id,
    true,
  );
  const [away, setAway] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    set(undefined);
    fail("");
    api<Msg[]>(
      "telegram/preview?chat=" + encodeURIComponent(chat.id),
      undefined,
      controller.signal,
    )
      .then((rows) => {
        if (!controller.signal.aborted) set(rows);
      })
      .catch((e) => {
        if (!controller.signal.aborted) fail(e.message);
      });
    return () => controller.abort();
  }, [chat.id, version]);
  React.useLayoutEffect(() => {
    const el = history.current;
    if (!el || !items) return;
    const row =
      saved && !version
        ? el.querySelector<HTMLElement>('[data-message="' + saved.id + '"]')
        : null;
    el.scrollTop = row
      ? el.scrollTop +
        row.getBoundingClientRect().top -
        el.getBoundingClientRect().top +
        saved!.offset
      : el.scrollHeight;
    setAway(el.scrollHeight - el.clientHeight - el.scrollTop > 65);
  }, [items]);
  function jump(id: number) {
    const row = document.getElementById("live-" + id);
    if (row) row.scrollIntoView({ block: "center" });
    else warn("This message is outside the recent preview.");
  }
  return (
    <div className="thread">
      <div className="liveChatBar">
        <Photo c={chat} key={chat.photo || chat.id} />
        <span className="appHeaderText">
          <b className="appHeaderTitle">{emojiText(chat.title)}</b>
          <small>
            {chat.kind} · {backupLabel(chat)}
          </small>
        </span>
        <button
          type="button"
          className="appIconBtn"
          title="Refresh messages"
          aria-label="Refresh messages"
          onClick={() => refresh((n) => n + 1)}
          disabled={!items && !error}
        >
          <RefreshCw size={18} />
        </button>
      </div>
      <div className="history">
        <div
          className="scroll liveHistory"
          ref={(el) => {
            history.current = el;
          }}
          onScroll={(e) => {
            const el = e.currentTarget;
            setAway(el.scrollHeight - el.clientHeight - el.scrollTop > 65);
          }}
        >
          <div className="day">
            {error ||
              (!items ? (
                <Loading>Loading messages…</Loading>
              ) : items.length ? (
                "Recent messages · Read only"
              ) : (
                "No messages available for preview"
              ))}
          </div>
          {items?.map((m, i) => {
            const prev = items[i - 1],
              next = items[i + 1];
            const connected = (other?: Msg) =>
              !!other &&
              !other.Service &&
              !m.Service &&
              m.Sender === other.Sender &&
              m.Out === other.Out &&
              Math.abs(m.Date - other.Date) < 300 &&
              day(m.Date) === day(other.Date);
            return (
              <div
                key={m.ID}
                id={"live-" + m.ID}
                data-message={m.ID}
                className={next ? "row" : "row lastRow"}
              >
                {(!prev || day(prev.Date) !== day(m.Date)) && (
                  <div className="day">{day(m.Date)}</div>
                )}
                <Bubble
                  live
                  m={m}
                  items={items}
                  jump={jump}
                  versions={() => {}}
                  group={connected(prev)}
                  continued={connected(next)}
                  showAuthor={chat.kind !== "Private"}
                />
              </div>
            );
          })}
        </div>
        {away && (
          <ToBottom
            go={() => {
              const el = history.current;
              if (el) el.scrollTop = el.scrollHeight;
            }}
          />
        )}
      </div>
      <footer>
        {chat.archived ? (
          <button onClick={open}>Open archive</button>
        ) : (
          <span>Telegram preview</span>
        )}
        <button disabled={disabled} onClick={start}>
          {chat.archived ? "Update Backup" : "Scan chat"} <ArrowRight />
        </button>
      </footer>
    </div>
  );
}
