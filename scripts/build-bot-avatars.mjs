// Run with Node and librsvg after checking out Telegram Web K (webk/build.sh).
// Source: Web K tgico.svg and src/scss/base.scss, GPLv3 (web/public/webk/NOTICE.txt).
import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";

const root = new URL("../", import.meta.url);
const font = readFileSync(
  new URL("webk/upstream/public/assets/fonts/tgico.svg", root),
  "utf8",
);

// Web K peer colors and premium gradient. Sizes are relative to tgico's 1024-unit em.
const bots = [
  ["chat_archive", "archive_filled", 0.63, ["#5CAFFA", "#408ACF"]],
  ["story_archive", "stories_archive", 0.61, ["#88D93A", "#30B73B"]],
  ["settings", "settings_filled", 0.6, ["#FEBB5B", "#F68136"]],
  ["ai", "ai_filled", 0.62, ["#6B93FF", "#976FFF", "#E46ACE"]],
];

for (const [name, glyph, size, colors] of bots) {
  const path = font.match(
    new RegExp('glyph-name="' + glyph + '" d="([^"]+)"'),
  )?.[1];
  if (!path) throw new Error("Missing Telegram glyph " + glyph);
  const gradient =
    colors.length === 3
      ? 'x1="0" y1="0.9" x2="1" y2="0.1"'
      : 'x1="0" y1="0" x2="0" y2="1"';
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="512" height="512" viewBox="0 0 1024 1024">
    <defs><linearGradient id="bg" ${gradient}>
      ${colors.map((color, i) => `<stop offset="${i / (colors.length - 1)}" stop-color="${color}"/>`).join("")}
    </linearGradient></defs>
    <rect width="1024" height="1024" fill="url(#bg)"/>
    <path fill="white" transform="translate(512 512) scale(${size} -${size}) translate(-512 -512)" d="${path}"/>
  </svg>`;
  const png = execFileSync("rsvg-convert", [], { input: svg });
  writeFileSync(new URL(`src/bot_${name}.png`, root), png);
}
