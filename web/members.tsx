import { emojiText } from "./emoji";
import { Loading } from "./loading";
import { base } from "./api";
import React, { createContext, useEffect, useMemo, useState } from "react";
import { RefreshCw, UserRound, Copy } from "lucide-react";
import { api, color, warn, type Chat, type Msg, day, time } from "./api";
import { Alias } from "./controls";
export type Person = {
  alias?: string;
  id: string;
  name: string;
  username?: string;
  avatar?: string;
  role?: string;
  deleted?: number;
  self?: number;
  author?: number;
  chats?: { id: string; title: string; role: string; kind: string }[];
};
type Roster = {
  checked?: number;
  pending?: number;
  pictures?: number;
  issue?: string;
  people: Person[];
};
export const People = createContext<{
  byID: Map<string, Person>;
  show: (p: Person) => void;
} | null>(null);
export function useRoster(chat: Chat) {
  const group = chat.kind === "Group" || chat.kind === "Supergroup";
  const [data, set] = useState<Roster>({ people: [] }),
    [version, reload] = useState(0);
  useEffect(() => {
    if (!group) return;
    let stale = false,
      t: number | undefined;
    async function load() {
      try {
        const next = await api<Roster>(
          "members?chat=" + encodeURIComponent(chat.id),
        );
        if (stale) return;
        set(next);
        if (next.pending || next.pictures) t = window.setTimeout(load, 3500);
      } catch (e) {
        if (!stale) warn(e);
      }
    }
    void load();
    return () => {
      stale = true;
      clearTimeout(t);
    };
  }, [group, chat.id, chat.count, version]);
  const byID = useMemo(
    () => new Map(data.people.map((p) => [p.id, p])),
    [data],
  );
  async function refresh() {
    try {
      await api("members/refresh", { value: chat.id });
      reload((x) => x + 1);
    } catch (e) {
      warn(e);
    }
  }
  return {
    group,
    data,
    byID,
    refresh,
    count: data.people.filter((p) => p.role).length,
  };
}
export function fallback(m: Msg): Person {
  return {
    id: m.Sender,
    name: m.Author || (m.Out ? "You" : "User " + m.Sender.slice(1)),
    self: m.Out ? 1 : 0,
    author: 1,
  };
}
export function display(p: Person) {
  if (p.alias) return p.alias;
  return p.deleted
    ? "Deleted account · " + p.id.slice(1)
    : p.name + (p.self ? " (you)" : "");
}
export function Portrait({ p }: { p: Person }) {
  const [broken, set] = useState("");
  const abbrev = p.name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((s) => Array.from(s)[0])
    .join("")
    .toUpperCase();
  return (
    <span className="avatar" style={{ backgroundColor: color(p.id) }}>
      {p.avatar && broken !== p.avatar ? (
        <img
          alt=""
          loading="lazy"
          src={base + "media/" + p.avatar}
          onError={() => set(p.avatar!)}
        />
      ) : p.deleted ? (
        <UserRound />
      ) : (
        abbrev
      )}
    </span>
  );
}
export function MemberList({
  roster,
  show,
}: {
  roster: ReturnType<typeof useRoster>;
  show: (p: Person) => void;
}) {
  const [filter, search] = useState(""),
    [max, limit] = useState(80);
  const { data, count, refresh } = roster;
  const needle = filter.trim().toLowerCase().replace(/^@/, "");
  const matches = data.people.filter((p) =>
    [display(p), p.username, p.id.slice(1)].some((s) =>
      s?.toLowerCase().includes(needle),
    ),
  );
  const participants = matches.filter((p) => p.role),
    authors = matches.filter((p) => !p.role && p.author);
  const row = (p: Person) => (
    <button key={p.id} className="chat person" onClick={() => show(p)}>
      <Portrait p={p} />
      <span>
        <b>
          {emojiText(p.name)}
          {p.self ? " (you)" : ""}
        </b>
        <small>
          {p.username ? "@" + p.username + " · " : ""}ID {p.id.slice(1)}
        </small>
      </span>
      {p.role && p.role !== "Member" && <small>{p.role}</small>}
    </button>
  );
  return (
    <div className="roster">
      <div className="line">
        <strong>
          {count} {count === 1 ? "member" : "members"}
        </strong>
        <button
          onClick={refresh}
          title="Refresh members"
          disabled={!!data.pending}
        >
          <RefreshCw size={17} />
          Refresh
        </button>
      </div>
      <small>
        {data.pending
          ? "Waiting for Telegram to refresh members…"
          : data.checked
            ? "Saved " + day(data.checked) + " · " + time(data.checked)
            : "No membership snapshot yet"}
      </small>
      {data.issue && <p>{data.issue}</p>}
      <input
        type="search"
        placeholder="Search name, username or ID"
        value={filter}
        onChange={(e) => {
          search(e.target.value);
          limit(80);
        }}
      />
      {participants.slice(0, max).map(row)}
      {authors.length > 0 && (
        <>
          <h3>Other authors</h3>
          <small>
            They wrote messages here but aren’t in the visible member list.
          </small>
          {authors.slice(0, max).map(row)}
        </>
      )}
      {Math.max(participants.length, authors.length) > max && (
        <button onClick={() => limit(max + 80)}>Show more</button>
      )}
      {filter && !matches.length && <small>No matches</small>}
    </div>
  );
}
type Navigation = { openChat: (id: string) => void };
export function Directory({ openChat }: Navigation) {
  const [all, set] = useState<Person[]>(),
    [selected, select] = useState<Person>(),
    [q, filter] = useState(""),
    [limit, more] = useState(80);
  useEffect(() => {
    api<Person[]>("people")
      .then((list) =>
        set(list.sort((a, b) => display(a).localeCompare(display(b)))),
      )
      .catch(warn);
  }, []);
  const term = q.trim().toLowerCase().replace(/^@/, "");
  const matches = all?.filter((p) =>
    [display(p), p.username, p.id.slice(1)].some((s) =>
      s?.toLowerCase().includes(term),
    ),
  );
  return (
    <section className="directory roster">
      {selected ? (
        <>
          <button onClick={() => select(undefined)}>← All people</button>
          <Profile p={selected} openChat={openChat} />
        </>
      ) : (
        <>
          <input
            type="search"
            placeholder="Search name, username or ID"
            value={q}
            onChange={(e) => {
              filter(e.target.value);
              more(80);
            }}
          />
          <p>
            <small>
              {!all ? (
                <Loading>Loading people…</Loading>
              ) : !all.length ? (
                "Back up a chat to see people here."
              ) : !matches?.length ? (
                "No matches"
              ) : (
                matches.length +
                (matches.length === 1 ? " person" : " people") +
                " · Archived participants and authors"
              )}
            </small>
          </p>
          {matches?.slice(0, limit).map((p) => (
            <button
              key={p.id}
              className="chat person"
              onClick={() => select(p)}
            >
              <Portrait p={p} />
              <span>
                <b>{display(p)}</b>
                <small>
                  {p.username ? "@" + p.username + " · " : ""}ID {p.id.slice(1)}
                </small>
              </span>
              <small>
                {p.chats?.length} {p.chats?.length === 1 ? "chat" : "chats"}
              </small>
            </button>
          ))}
          {matches && matches.length > limit && (
            <button onClick={() => more(limit + 80)}>Show more</button>
          )}
        </>
      )}
    </section>
  );
}
export function Profile({
  p: person,
  openChat,
  privateChat = false,
}: { p: Person; privateChat?: boolean } & Navigation) {
  const [details, setDetails] = useState<Person>();
  const [failed, fail] = useState(false);
  useEffect(() => {
    if (person.chats) return;
    const request = new AbortController();
    api<Person[]>(
      "people?id=" + encodeURIComponent(person.id),
      undefined,
      request.signal,
    )
      .then(([user]) => {
        if (user) setDetails(user);
        else fail(true);
      })
      .catch(() => {
        if (!request.signal.aborted) fail(true);
      });
    return () => request.abort();
  }, [person.id, person.chats]);
  const p = {
    ...details,
    ...person,
    avatar: person.avatar || details?.avatar,
    username: person.username || details?.username,
  };
  const links = privateChat
    ? p.chats?.filter((c) => c.kind === "Group" || c.kind === "Supergroup")
    : p.chats;
  const id = p.id.slice(1);
  return (
    <div className="profile memberProfile">
      <Portrait p={p} />
      <h2>
        {emojiText(p.name)}
        {p.self ? " (you)" : ""}
      </h2>
      <small>
        {p.role || (p.chats ? "Archived participant" : "Archived author")}
      </small>
      <dl>
        <dt>Telegram ID</dt>
        <dd>
          {id}
          <button
            title="Copy ID"
            onClick={() =>
              navigator.clipboard
                ?.writeText(id)
                .then(() => warn("ID copied"))
                .catch(warn)
            }
          >
            <Copy />
          </button>
        </dd>
        <dt>Username</dt>
        <dd>
          {p.username
            ? "@" + p.username
            : !links && !failed
              ? "Loading…"
              : "Unavailable"}
        </dd>
      </dl>
      {/^u[0-9]+$/.test(p.id) && (
        <Alias key={p.id} id={p.id} name={p.name} alias={p.alias} />
      )}
      {!!p.deleted && (
        <p>
          Telegram marked this account as deleted. Its original name and photo
          are unavailable.
        </p>
      )}
      {!links &&
        (failed ? (
          <small>Could not load archived chats.</small>
        ) : (
          <Loading>Loading chats…</Loading>
        ))}
      {links && (privateChat || links.length > 0) && (
        <section className="sharedChats">
          <h3>
            {privateChat ? "Groups in common" : "Archived chats"} ·{" "}
            {links.length}
          </h3>
          {!links.length && (
            <small>No shared groups found in this archive.</small>
          )}
          {links.map((c) => (
            <button className="chat" key={c.id} onClick={() => openChat(c.id)}>
              <span>
                <b>{emojiText(c.title)}</b>
                <small>{c.role}</small>
              </span>
              ›
            </button>
          ))}
        </section>
      )}
    </div>
  );
}
