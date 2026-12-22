import { emojiText } from "./emoji";
import { Actions, Alias } from "./controls";
import { Loading } from "./loading";
import { base, reader } from "./api";
import { LocationInfo } from "./location";
import {
  People,
  useRoster,
  Person,
  Profile,
  MemberList,
  display,
  Portrait,
  fallback,
} from "./members";
import React, { useEffect, useState, useRef } from "react";
import { usePosition, ToBottom } from "./position";
import { Virtuoso, type VirtuosoHandle } from "react-virtuoso";
import {
  ArrowLeft,
  Search,
  X,
  PanelRight,
  LockKeyhole,
  History,
  RefreshCw,
  Bookmark,
  CheckCheck,
} from "lucide-react";
import {
  api,
  color,
  day,
  time,
  preview,
  warn,
  type Row,
  type Chat,
  type Msg,
} from "./api";
import { Media, Rich } from "./media";
export function Avatar({ c }: { c: Chat }) {
  return (
    <span className="avatar" style={{ backgroundColor: color(c.id) }}>
      {c.avatar ? (
        <img src={base + "media/" + c.avatar} />
      ) : c.title === "Saved Messages" ? (
        <Bookmark />
      ) : (
        c.title
          .split(" ")
          .slice(0, 2)
          .map((x) => x[0])
          .join("")
          .toUpperCase()
      )}
    </span>
  );
}
export function Results({
  chat = "",
  kind = "",
  query = "",
  open,
}: {
  chat?: string;
  kind?: string;
  query?: string;
  open: (m: Msg) => void;
}) {
  const [list, set] = useState<Row[]>([]),
    [searching, wait] = useState(true);
  const path = kind
    ? "archive/chats/" + chat + "/messages?kind=" + encodeURIComponent(kind)
    : "archive/search?q=" + encodeURIComponent(query) + "&chat=" + chat;
  useEffect(() => {
    let stop = false;
    wait(true);
    set([]);
    const t = setTimeout(
      () =>
        api<Row[]>(path)
          .then((x) => {
            if (!stop) set(x);
          })
          .catch(warn)
          .finally(() => {
            if (!stop) wait(false);
          }),
      250,
    );
    return () => {
      stop = true;
      clearTimeout(t);
    };
  }, [path]);
  return (
    <>
      {list.map((r) => {
        const m: Msg = JSON.parse(r.body);
        return (
          <button
            className="chat"
            key={m.Chat + "/" + m.ID}
            onClick={() => open(m)}
          >
            <span>
              <b>{m.Author || "Message"}</b>
              <small>{r.transcript || preview(m)}</small>
            </span>
            <small>{day(m.Date)}</small>
          </button>
        );
      })}
      {!list.length ? (
        <p className="empty">
          {searching ? <Loading>Searching…</Loading> : "No messages found"}
        </p>
      ) : (
        list.length % 80 === 0 && (
          <button
            onClick={() =>
              api<Row[]>(
                path +
                  "&before=" +
                  (kind
                    ? JSON.parse(list.at(-1)!.body).ID
                    : list.at(-1)!.cursor),
              )
                .then((x) =>
                  x.length ? set([...list, ...x]) : warn("End of results"),
                )
                .catch(warn)
            }
          >
            Load more
          </button>
        )
      )}
    </>
  );
}
export function Conversation({
  openChat,
  chat,
  back,
  start,
  target,
}: {
  openChat: (id: string) => void;
  chat: Chat;
  back: () => void;
  start: (full: boolean) => void;
  target: number;
}) {
  const roster = useRoster(chat);
  const info = roster.group ? "Members" : "Media";
  const [selected, select] = useState<Person>();
  const show = (p: Person) => {
    select(p);
    panel("Profile");
  };
  const [side, panel] = useState(""),
    [query, search] = useState(""),
    [versions, history] = useState<Msg[]>([]),
    [anchor, jump] = useState<{ id: number; date: number; latest?: boolean }>({
      id: target,
      date: 0,
    });
  useEffect(() => {
    jump({ id: target, date: 0 });
  }, [target]);
  const memberProfile = side === "Profile" && roster.group;
  const go = (id: number) => {
    panel("");
    jump({ id, date: 0, latest: id === 0 });
  };
  return (
    <People.Provider value={roster.group ? { byID: roster.byID, show } : null}>
      <div className="conversation">
        <div className="thread">
          <header>
            <button className="mobile" onClick={back}>
              <ArrowLeft />
            </button>
            <button
              className="line flex"
              onClick={() =>
                chat.kind === "Private"
                  ? show({
                      id: chat.id,
                      name: chat.title,
                      alias: chat.alias,
                      avatar: chat.avatar,
                      role: "Private chat",
                    })
                  : panel(info)
              }
            >
              <Avatar c={chat} />
              <span className="clip">
                <b>{emojiText(chat.title)}</b>
                <small>
                  {chat.count?.toLocaleString("en")} messages
                  {roster.group &&
                    !!roster.data.checked &&
                    " · " +
                      roster.count +
                      (roster.count === 1 ? " member" : " members")}
                </small>
              </span>
            </button>
            <button title="Search chat" onClick={() => panel("Search")}>
              <Search />
            </button>
            <button
              title="Chat info"
              onClick={() => panel(side && side !== "Profile" ? "" : info)}
            >
              <PanelRight />
            </button>
          </header>
          <HistoryList
            key={
              anchor.id +
              "-" +
              anchor.date +
              "-" +
              chat.count +
              "-" +
              !!anchor.latest
            }
            chat={chat}
            anchor={anchor}
            jump={go}
            versions={async (id) => {
              try {
                const x = await api<Row[]>(
                  "archive/chats/" + chat.id + "/messages?versions=" + id,
                );
                history(x.map((r) => JSON.parse(r.body)));
                panel("History");
              } catch (e) {
                warn(e);
              }
            }}
          />
          <footer>
            <LockKeyhole size={15} />
            Archived chat · Read only
            <button onClick={() => start(false)}>
              <RefreshCw size={16} />
              Update Backup
            </button>
          </footer>
        </div>
        {side && (
          <aside className="info" key={side}>
            <header>
              <button
                aria-label={memberProfile ? "Back to members" : "Close panel"}
                onClick={() => panel(memberProfile ? "Members" : "")}
              >
                {memberProfile ? <ArrowLeft /> : <X />}
              </button>
              <b>
                {side === "Profile"
                  ? "Profile"
                  : side === "Search"
                    ? "Search chat"
                    : side === "History"
                      ? "Previous versions"
                      : "Chat info"}
              </b>
            </header>
            {side === "Profile" && selected ? (
              <Profile
                openChat={(id) => {
                  panel("");
                  openChat(id);
                }}
                key={selected.id}
                privateChat={chat.kind === "Private"}
                p={roster.byID.get(selected.id) || selected}
              />
            ) : side === "History" ? (
              versions.length ? (
                versions.map((m, i) => (
                  <div className="block" key={i}>
                    <LocationInfo m={m} />
                    <Rich m={m} />
                    {m.Assets?.map((a) => (
                      <Media key={a.Key} a={a} />
                    ))}
                  </div>
                ))
              ) : (
                <p className="empty">No previous versions</p>
              )
            ) : side === "Search" ? (
              <>
                <input
                  placeholder="Search messages"
                  autoFocus
                  value={query}
                  onChange={(e) => search(e.target.value)}
                />
                <label>
                  Jump to date
                  <input
                    type="date"
                    onChange={(e) => {
                      if (e.target.value) {
                        jump({
                          id: 0,
                          date:
                            new Date(e.target.value + "T00:00:00").getTime() /
                            1000,
                        });
                        panel("");
                      }
                    }}
                  />
                </label>
                {query && (
                  <Results
                    query={query}
                    chat={chat.id}
                    open={(m) => go(m.ID)}
                  />
                )}
              </>
            ) : (
              <>
                <div className="profile">
                  <Avatar c={chat} />
                  <h2>{emojiText(chat.title)}</h2>
                  <small>{chat.kind}</small>
                  {chat.kind === "Private" && (
                    <Alias id={chat.id} name={chat.title} alias={chat.alias} />
                  )}
                  <button onClick={() => start(true)}>Full Rescan</button>
                </div>
                <div className="tabs">
                  {[
                    ...(roster.group ? ["Members"] : []),
                    "Media",
                    "Files",
                    "Links",
                    "Music",
                    "Voice",
                  ].map((t) => (
                    <button
                      key={t}
                      className={side === t ? "active" : ""}
                      onClick={() => panel(t)}
                    >
                      {t}
                    </button>
                  ))}
                </div>
                {side === "Members" ? (
                  <MemberList roster={roster} show={show} />
                ) : (
                  <Results kind={side} chat={chat.id} open={(m) => go(m.ID)} />
                )}
              </>
            )}
          </aside>
        )}
      </div>
    </People.Provider>
  );
}
function albums(items: Msg[], anchor: number) {
  const result: Msg[] = [];
  for (const m of items) {
    const previous = result.at(-1);
    if (
      m.Album &&
      previous?.Album === m.Album &&
      !m.Text &&
      !m.Info &&
      m.ID !== anchor &&
      !m.Reactions?.length
    ) {
      previous.parts!.push(m);
      previous.Assets = [...(previous.Assets || []), ...(m.Assets || [])];
      previous.Spoiler = previous.Spoiler || m.Spoiler;
    } else result.push({ ...m, parts: [m] });
  }
  return result;
}
function HistoryList({
  chat,
  anchor,
  jump,
  versions,
}: {
  chat: Chat;
  anchor: { id: number; date: number; latest?: boolean };
  jump: (id: number) => void;
  versions: (id: number) => void;
}) {
  const [pending, loading] = useState(true);
  const [menu, showMenu] = useState(0);
  const [items, set] = useState<Msg[]>([]),
    [index, first] = useState(1e10),
    [latest, end] = useState(false);
  const { saved, container } = usePosition(
    "archive-position:" + chat.id,
    !anchor.id && !anchor.date && !anchor.latest,
  );
  const list = useRef<VirtuosoHandle>(null);
  const [away, setAway] = useState(false);
  const initial = useRef<
    { index: number; align: "start" | "end"; offset?: number } | undefined
  >(undefined);
  const oldest = useRef(0),
    newest = useRef(0);
  const busy = useRef(false),
    older = useRef(true),
    newer = useRef(!!(anchor.date || anchor.id));
  const path = "archive/chats/" + chat.id + "/messages?";
  const read = async (q: string) =>
    (await api<Row[]>(path + q)).map((r) => {
      const m = JSON.parse(r.body) as Msg;
      if (r.layout)
        for (const a of m.Assets ?? []) Object.assign(a, r.layout[a.Key]);
      return m;
    });
  async function page(dir: string) {
    if (
      busy.current ||
      (dir === "before" && !older.current) ||
      (dir === "after" && !newer.current)
    )
      return;
    busy.current = true;
    try {
      const q =
        dir === "before"
          ? "before=" + oldest.current
          : dir === "after"
            ? "after=" + newest.current
            : anchor.date
              ? "date=" + anchor.date
              : anchor.id
                ? "before=" + (anchor.id + 1)
                : "";
      if (dir === "initial" && saved) {
        const [previous, following] = await Promise.all([
          read("before=" + (saved.id + 1)),
          read("after=" + saved.id),
        ]);
        if (previous[0]?.ID === saved.id) {
          older.current = previous.length === 80;
          newer.current = following.length === 80;
          newest.current = following.at(-1)?.ID ?? saved.id;
          oldest.current = previous.at(-1)!.ID;
          const batch = albums([...previous.reverse(), ...following], saved.id);
          initial.current = {
            index: batch.findIndex((m) => m.ID === saved.id),
            align: "start",
            offset: saved.offset,
          };
          first((n) => n - batch.length);
          set(batch);
          end(!newer.current);
          return;
        }
      }
      const data = await read(q);
      if (dir === "after") {
        newer.current = data.length === 80;
        newest.current = data.at(-1)?.ID || newest.current;
        set((prev) => [...prev, ...albums(data, anchor.id)]);
        end(!newer.current);
      } else {
        older.current = data.length === 80;
        if (dir === "initial") {
          newest.current = data[0]?.ID || 0;
          if (anchor.id && newest.current !== anchor.id)
            warn("Original message is not in the archive");
        }
        oldest.current = data.at(-1)?.ID || oldest.current;
        const batch = albums(data.reverse(), anchor.id);
        first((n) => n - batch.length);
        set((prev) => [...batch, ...prev]);
        end(!newer.current);
      }
    } catch (e) {
      warn(e);
    } finally {
      busy.current = false;
    }
  }
  useEffect(() => {
    void page("initial").finally(() => loading(false));
  }, []);
  return (
    <div className="history">
      {pending && (
        <div className="day">
          <Loading>Loading messages…</Loading>
        </div>
      )}
      {items.length > 0 && (
        <Virtuoso
          ref={list}
          scrollerRef={(el) => {
            container.current = el instanceof HTMLElement ? el : null;
          }}
          atBottomThreshold={65}
          atBottomStateChange={(bottom) => setAway(!bottom)}
          data={items}
          firstItemIndex={index}
          initialTopMostItemIndex={
            initial.current ?? { index: items.length - 1, align: "end" }
          }
          alignToBottom
          increaseViewportBy={{ top: 800, bottom: 450 }}
          minOverscanItemCount={{ top: 4, bottom: 2 }}
          defaultItemHeight={60}
          skipAnimationFrameInResizeObserver
          startReached={() => void page("before")}
          endReached={() => void page("after")}
          computeItemKey={(_, m) => m.ID}
          itemContent={(i, m) => {
            const prev = items[i - index - 1],
              next = items[i - index + 1];
            const sep = !prev || day(m.Date) !== day(prev.Date);
            const connected = (other?: Msg) =>
              !!other &&
              !other.Service &&
              !m.Service &&
              other.Sender === m.Sender &&
              other.Out === m.Out &&
              Math.abs(m.Date - other.Date) < 300 &&
              day(m.Date) === day(other.Date);
            const group = connected(prev);
            return (
              <div
                data-message={m.ID}
                onContextMenu={(e) => {
                  if (!window.getSelection()?.toString()) {
                    e.preventDefault();
                    showMenu(m.ID);
                  }
                }}
                className={"row" + (!next && latest ? " lastRow" : "")}
              >
                {sep && <div className="day">{day(m.Date)}</div>}
                <Bubble
                  m={m}
                  items={items}
                  jump={jump}
                  versions={versions}
                  group={group}
                  continued={connected(next)}
                  highlight={m.ID === anchor.id}
                  showAuthor={chat.kind !== "Private"}
                />
                <Actions m={m} show={showMenu} open={menu === m.ID} />
              </div>
            );
          }}
        />
      )}
      {items.length > 0 && (away || !latest) && (
        <ToBottom
          go={() =>
            latest
              ? list.current?.scrollToIndex({ index: "LAST", align: "end" })
              : jump(0)
          }
        />
      )}
    </div>
  );
}

export function Bubble({
  live = false,
  m,
  items,
  jump,
  versions,
  group = false,
  continued = false,
  highlight = false,
  showAuthor = true,
}: {
  m: Msg;
  items: Msg[];
  jump: (id: number) => void;
  versions: (id: number) => void;
  live?: boolean;
  group?: boolean;
  continued?: boolean;
  highlight?: boolean;
  showAuthor?: boolean;
}) {
  const people = React.useContext(People);
  const sender = people?.byID.get(m.Sender) || fallback(m);
  const label = people ? display(sender) : m.Author;
  const open = () => people?.show(sender);
  if (m.Service)
    return (
      <div className={"event " + (highlight ? "highlight" : "")}>
        <div className="eventText" title={time(m.Date)}>
          {people ? (
            <button onClick={open}>{emojiText(label)}</button>
          ) : (
            <b>{emojiText(label)}</b>
          )}{" "}
          {emojiText(m.Service)}
          {m.Reply > 0 && (
            <button onClick={() => jump(m.Reply)}>View message</button>
          )}
        </div>
        {!live && m.Assets?.map((a, i) => <Media key={i} a={a} />)}
      </div>
    );
  const bare =
    !live &&
    m.Assets?.some((a) => ["Stickers", "Video messages"].includes(a.Kind));
  const avatar =
    people &&
    !m.Out &&
    (continued ? (
      <span className="avatarSpace" />
    ) : (
      <button
        className="speakerPhoto"
        onClick={open}
        aria-label={"View profile of " + label}
      >
        <Portrait p={sender} />
      </button>
    ));
  return (
    <div
      className={people ? "speaker " + (m.Out ? "mine" : "") : "plainMessage"}
    >
      {!m.Out && avatar}
      <div
        className={
          "bubble " +
          (m.Out ? "out " : "") +
          (group ? "group " : "") +
          (continued ? "continued " : "tail ") +
          (bare ? "bare " : "") +
          (highlight ? "highlight" : "")
        }
      >
        {people
          ? !group &&
            !m.Out && (
              <button
                className="speakerName"
                onClick={open}
                style={{
                  color: `color-mix(in srgb, ${color(sender.id)} 63%, var(--ink))`,
                }}
              >
                {emojiText(label)}
                {sender.username && <span>@{sender.username}</span>}
              </button>
            )
          : !group &&
            !m.Out &&
            m.Author &&
            showAuthor && (
              <strong
                style={{
                  color: `color-mix(in srgb, ${color(m.Sender)} 63%, var(--ink))`,
                }}
              >
                {emojiText(m.Author)}
              </strong>
            )}
        {m.Forward && <strong>↪ {emojiText(m.Forward)}</strong>}
        {m.Topic > 0 && (
          <button onClick={() => jump(m.Topic)}>Topic #{m.Topic}</button>
        )}
        {m.Reply > 0 && (
          <button className="reply" onClick={() => jump(m.Reply)}>
            ↩{" "}
            {emojiText(
              items.find((v) => v.ID === m.Reply)?.Text || "Message #" + m.Reply,
            )}
          </button>
        )}
        {m.Assets && (
          <div
            className={
              (m.Spoiler ? "hidden " : "") +
              (m.Album && m.Assets.length > 1 ? "album" : "")
            }
            onClick={(e) => e.currentTarget.classList.remove("hidden")}
          >
            {m.Assets.map((a, i) =>
              live ? (
                <div className="liveAttachment" key={i}>
                  {m.Thumbnail && <img src={m.Thumbnail} alt="" />}
                  {a.Name || a.Kind}
                </div>
              ) : (
                <Media a={a} key={i} />
              ),
            )}
          </div>
        )}
        {m.Unavailable && <small>Media unavailable</small>}
        {(m.Location || m.Info) && <LocationInfo m={m} />}
        <Rich m={m} />
        {m.Reactions?.map((r, i) => (
          <span className="reaction" key={i}>
            {emojiText(r)}
          </span>
        ))}
        {live || reader ? (
          <span className="timestamp">{time(m.Date)}</span>
        ) : (
          <button
            className="timestamp"
            title="Previous versions"
            onClick={() => versions(m.ID)}
          >
            {m.Edited > 0 && <History size={12} />} {time(m.Date)}{" "}
            {m.Out && <CheckCheck size={16} />}
          </button>
        )}
      </div>
    </div>
  );
}
