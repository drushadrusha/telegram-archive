import React from "react";
import keys from "./emoji-index.json";

const index = new Map(keys.map((key, i) => [key, i]));
const segmenter = new Intl.Segmenter(undefined, { granularity: "grapheme" });
const candidate = /[\p{Extended_Pictographic}\p{Regional_Indicator}\u20e3]/u;

export function emojiText(text: string): React.ReactNode {
  if (!candidate.test(text)) return text;
  return Array.from(segmenter.segment(text), ({ segment, index: offset }) => {
    if (!candidate.test(segment) || segment.includes("\ufe0e")) return segment;
    const key = Array.from(segment.replaceAll("\ufe0f", ""), (char) =>
      char.codePointAt(0)!.toString(16).padStart(4, "0"),
    ).join("-");
    const i = index.get(key);
    if (i === undefined) return segment;
    return (
      <span
        key={offset}
        className="unicodeEmoji"
        style={{
          backgroundImage: `url(/emoji/${Math.floor(i / 256)}.webp)`,
          backgroundPosition: `${((i % 16) / 15) * 100}% ${((Math.floor(i / 16) % 16) / 15) * 100}%`,
        }}
      >
        {segment}
      </span>
    );
  });
}
