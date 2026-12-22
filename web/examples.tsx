import React, { useState } from "react";
import { ArrowLeft, BookOpen, X } from "lucide-react";
import { Bubble } from "./archive";
import { type Asset, type Msg, type Entity, warn } from "./api";

const tabs = ["Messages", "Media", "Simplified", "Unavailable"] as const;
type Tab = (typeof tabs)[number];
type Example = { label: string; message: Msg; note?: string };
const types: Record<string, string> = {
  jpg: "image/jpeg",
  gif: "image/gif",
  mp4: "video/mp4",
  webp: "image/webp",
  webm: "video/webm",
  tgs: "application/x-tgsticker",
  mp3: "audio/mpeg",
  ogg: "audio/ogg",
  txt: "text/plain",
};
function asset(Name: string, Kind: string, Size: number): Asset {
  return {
    Key: "demo/" + Name,
    Name,
    Kind,
    Size,
    Mime: types[Name.split(".").pop()!],
    Wave:
      Kind === "Voice" ? "+nOc9ebcm/w//tXrAfrnt2/dce14o64TAHRre30F" : undefined,
  };
}
const photo = asset("lake.jpg", "Photos", 38693),
  second = asset("lake1.jpg", "Photos", 38157),
  third = asset("lake2.jpg", "Photos", 33670),
  clip = asset("dusk.mp4", "Videos", 84041);
function entities(text: string, parts: Record<string, string>): Entity[] {
  return Object.entries(parts).map(([phrase, type]) => {
    const start = text.indexOf(phrase);
    return { start, end: start + phrase.length, type: "messageEntity" + type };
  });
}
let seq = 0;
function sample(
  label: string,
  Text: string,
  fields: Partial<Msg> = {},
  note?: string,
): Example {
  const ID = ++seq;
  return {
    label,
    note,
    message: {
      ID,
      Chat: "demo",
      Author: "Maya",
      Sender: "demo1",
      Date: 1781632800 + ID * 120,
      Text,
      Info: "",
      Service: "",
      Album: "",
      Edited: 0,
      Reply: 0,
      Topic: 0,
      Forward: "",
      Out: false,
      Spoiler: false,
      Unavailable: false,
      Entities: [],
      Reactions: [],
      Assets: [],
      ...fields,
    },
  };
}
const formatted =
  "Meet at the west shore by sunset. Bring a camera and a jacket.";
const code = "Trip folder: lake-06\n\nphotos/\nvoice-notes/";
const text = "The surprise is a midnight picnic. Tap to reveal it.";
const link = "https://telegram.org";
const messages = [
  sample("Photo with caption", "We made it just in time.", {
    Assets: [photo],
    Reactions: ["❤ 4", "🔥 2"],
  }),
  sample(
    "Reply",
    "That light is incredible!",
    { Reply: 1, Out: true },
    "Tap the reply to return to the original message.",
  ),
  sample("Text formatting", formatted, {
    Entities: entities(formatted, {
      "west shore": "Bold",
      sunset: "Italic",
      camera: "Underline",
      "a jacket": "Strike",
    }),
  }),
  sample("Forwarded message", "The trail is open until 9 pm.", {
    Forward: "Lake trail updates",
    Author: "Leo",
    Sender: "demo2",
  }),
  sample("Spoiler", text, {
    Entities: entities(text, { "a midnight picnic": "Spoiler" }),
  }),
  sample("Inline code and preformatted text", code, {
    Entities: entities(code, {
      "lake-06": "Code",
      "photos/\nvoice-notes/": "Pre",
    }),
  }),
  sample("Link and named link", link + " · Open the website", {
    Entities: [
      ...entities(link, { [link]: "Url" }),
      {
        start: link.length + 3,
        end: link.length + 19,
        type: "messageEntityTextUrl",
        url: link,
      },
    ],
  }),
  sample("Custom emoji", "Back at camp ⭐", {
    Entities: [
      {
        start: 13,
        end: 14,
        type: "messageEntityCustomEmoji",
        emoji: "demo/orbit.tgs",
        mime: types.tgs,
      },
    ],
  }),
  sample(
    "Edited message",
    "Meet at 7:30 by the dock.",
    { Edited: 1781634100, Out: true },
    "Select the timestamp to see an earlier version.",
  ),
  sample("Plain text", "See you there!"),
];
const media = [
  sample("Photo album", "Three views of the lake", {
    Album: "101",
    Assets: [photo, second, third],
  }),
  sample("Video", "Watch the birds fly past.", { Assets: [clip] }),
  sample("Video message", "", {
    Out: true,
    Assets: [asset("round.mp4", "Video messages", 107887)],
  }),
  sample("Voice message", "", { Assets: [asset("lake.ogg", "Voice", 50356)] }),
  sample("Music", "Blue hour", {
    Assets: [asset("blue-hour.mp3", "Music", 64612)],
  }),
  sample("Document", "", { Assets: [asset("itinerary.txt", "Files", 86)] }),
  sample("GIF", "", { Assets: [asset("lake.gif", "GIFs", 71740)] }),
  sample("Static sticker · WEBP", "", {
    Assets: [asset("star.webp", "Stickers", 3560)],
  }),
  sample("Animated sticker · TGS", "", {
    Out: true,
    Assets: [asset("orbit.tgs", "Stickers", 351)],
  }),
  sample("Video sticker · WEBM", "", {
    Assets: [asset("star.webm", "Stickers", 35793)],
  }),
  sample("Media spoiler", "Tap to reveal the photo.", {
    Spoiler: true,
    Assets: [third],
  }),
  sample(
    "Live photo",
    "",
    { Assets: [photo, clip] },
    "The image and motion clip appear as separate attachments.",
  ),
  sample(
    "Unlocked paid media",
    "",
    { Assets: [second] },
    "Only media already accessible to the account can be saved.",
  ),
];
const topic = sample(
  "Forum topic",
  "",
  { Service: "created the topic “Weekend plans”", Info: "Weekend plans" },
  "Topics link back to the opening message in the main history.",
);
const simplified = [
  sample(
    "Poll",
    "",
    {
      Info: "Which trail should we take?\n○ West shore · 8\n○ Forest path · 5",
    },
    "Vote counts reflect the scan. Voting is disabled.",
  ),
  sample(
    "Reactions",
    "West shore it is!",
    { Reactions: ["👍 8", "❤ 3", "⭐ 2"] },
    "Emoji and star totals are shown without a voter list or animated custom reactions.",
  ),
  sample(
    "Location and live location",
    "",
    {
      Info: "Location · 46.460000, 6.560000",
      Location: { Lat: 46.46, Long: 6.56, Live: true },
    },
    "Live locations show the last saved point. Load street details from OpenStreetMap or use the offline overview.",
  ),
  sample(
    "Venue",
    "",
    {
      Info: "Ouchy · Lausanne, Switzerland",
      Location: {
        Lat: 46.5068,
        Long: 6.6264,
        Title: "Ouchy",
        Address: "Lausanne, Switzerland",
      },
    },
    "Open the venue in OpenStreetMap for directions.",
  ),
  sample(
    "Contact",
    "",
    { Info: "Maya Rivers · +1 202 555 0142" },
    "Contact details appear as text.",
  ),
  sample(
    "Dice and animated games",
    "",
    { Info: "🎲 5" },
    "Only the final roll is shown.",
  ),
  sample(
    "Game",
    "",
    { Info: "Sunset chase", Assets: [second] },
    "The title and accessible media are saved. The game cannot be played.",
  ),
  sample(
    "Website preview",
    link,
    { Info: "Telegram Messenger", Entities: entities(link, { [link]: "Url" }) },
    "The title and available attachments are local. Opening the link requires internet access.",
  ),
  topic,
  sample("Forum reply", "Should we bring a thermos?", {
    Topic: topic.message.ID,
    Reply: topic.message.ID,
  }),
  sample(
    "Service event",
    "",
    { Service: "added Leo to the group" },
    "Group changes appear as service messages in the conversation.",
  ),
  sample("Group photo changed", "", {
    Service: "changed the group photo",
    Assets: [third],
  }),
  sample(
    "Reply outside the archive",
    "I’ll get the tickets.",
    { Reply: 8123 },
    "The original message is unavailable. Only its number is known.",
  ),
  sample(
    "Bot keyboard",
    "Select your departure time.",
    {},
    "The message text remains. Interactive bot buttons are omitted.",
  ),
];
const unavailable = [
  sample(
    "Unavailable attachment",
    "The original file could not be retrieved.",
    { Unavailable: true },
    "A missing or unsupported attachment can leave a caption and a placeholder.",
  ),
  sample(
    "Locked paid media",
    "",
    { Unavailable: true },
    "No locked content is downloaded.",
  ),
  ...[
    "Invoice",
    "Story",
    "Giveaway",
    "GiveawayResults",
    "ToDo",
    "VideoStream",
    "Widget",
    "Box",
    "Unsupported",
  ].map((type) =>
    sample(type.replace(/([a-z])([A-Z])/g, "$1 $2"), "", {
      Info: "messageMedia" + type,
      Unavailable: true,
    }),
  ),
];
const examples: Record<Tab, Example[]> = {
  Messages: messages,
  Media: media,
  Simplified: simplified,
  Unavailable: unavailable,
};
export function ExampleRow({
  open,
  active,
}: {
  open: () => void;
  active: boolean;
}) {
  return (
    <button className={"chat " + (active ? "selected" : "")} onClick={open}>
      <span className="avatar demoIcon">
        <BookOpen />
      </span>
      <span>
        <b>Message examples</b>
        <small>Media, formatting and limitations</small>
      </span>
      <small>Demo</small>
    </button>
  );
}
export function ExampleChat({ back }: { back: () => void }) {
  const [tab, set] = useState<Tab>("Messages"),
    [old, history] = useState(false),
    [target, jump] = useState(0);
  const items = examples[tab].map((x) => x.message);
  const go = (id: number) => {
    const node = document.getElementById("example-" + id);
    if (!node) {
      warn("Original message is not in the archive");
      return;
    }
    jump(id);
    node.scrollIntoView({ block: "center" });
  };
  return (
    <div className="thread">
      <header>
        <button onClick={back} aria-label="Back to archive">
          <ArrowLeft />
        </button>
        <span className="avatar demoIcon">
          <BookOpen />
        </span>
        <div>
          <b>Message examples</b>
          <small>Demo chat · Local samples</small>
        </div>
      </header>
      <div className="tabs demoTabs">
        {tabs.map((t) => (
          <button
            key={t}
            className={tab === t ? "active" : ""}
            onClick={() => {
              set(t);
              jump(0);
              history(false);
            }}
          >
            {t}
          </button>
        ))}
      </div>
      <div className="scroll demoList" key={tab}>
        {tab === "Unavailable" && (
          <div className="demoNote">
            <b>Excluded from backups</b>
            <p>
              Secret chats, deleted history, protected messages and disappearing
              media are skipped. They leave no example bubble in a real archive.
            </p>
            <b>Unsupported attachments</b>
            <p>
              The examples below show how a decoded message can survive without
              a usable attachment. The archive keeps its raw Telegram data when
              available.
            </p>
          </div>
        )}
        {examples[tab].map(({ label, message: m, note }) => (
          <div className="row" id={"example-" + m.ID} key={m.ID}>
            <div className="day">{label}</div>
            <Bubble
              m={m}
              items={items}
              jump={go}
              highlight={target === m.ID}
              versions={() =>
                m.Edited ? history(true) : warn("No previous versions")
              }
            />
            {note && <div className="demoNote">{note}</div>}
          </div>
        ))}
      </div>
      {old && (
        <div className="overlay" onClick={() => history(false)}>
          <article>
            <button aria-label="Close" onClick={() => history(false)}>
              <X />
            </button>
            <h3>Previous version</h3>Meet at 7 by the dock.
          </article>
        </div>
      )}
    </div>
  );
}
