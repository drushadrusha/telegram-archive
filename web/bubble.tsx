import React from "react";
import { Icon } from "./telegramUI";
import { emojiText } from "./emoji";
import { base, color, time, type Chat, type Msg } from "./api";
import { LocationInfo } from "./location";
import { Media, Rich } from "./media";

export function Avatar({ c }: { c: Chat }) {
  return (
    <span className="avatar" style={{ backgroundColor: color(c.id) }}>
      {c.avatar ? (
        <img src={base + "media/" + c.avatar} alt="" />
      ) : c.title === "Saved Messages" ? (
        <Icon name="savedmessages" />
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

export function Bubble({
  live = false,
  m,
  items,
  jump,
  group = false,
  continued = false,
  highlight = false,
  showAuthor = true,
}: {
  m: Msg;
  items: Msg[];
  jump: (id: number) => void;
  versions?: (id: number) => void;
  live?: boolean;
  group?: boolean;
  continued?: boolean;
  highlight?: boolean;
  showAuthor?: boolean;
}) {
  if (m.Service) {
    return (
      <div className={"event " + (highlight ? "highlight" : "")}>
        <div className="eventText" title={time(m.Date)}>
          <b>{emojiText(m.Author)}</b> {emojiText(m.Service)}
          {m.Reply > 0 && (
            <button onClick={() => jump(m.Reply)}>View message</button>
          )}
        </div>
        {!live && m.Assets?.map((a, i) => <Media key={i} a={a} />)}
      </div>
    );
  }
  const bare =
    !live &&
    m.Assets?.some((a) => ["Stickers", "Video messages"].includes(a.Kind));
  return (
    <div className="plainMessage">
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
        {!group && !m.Out && m.Author && showAuthor && (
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
        <span className="timestamp">{time(m.Date)}</span>
      </div>
    </div>
  );
}
