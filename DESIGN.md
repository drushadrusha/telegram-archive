---
name: Telegram Archive Docs
description: A content-first Telegram manual using the exact content palette of telegram.org/faq.
colors:
  page: "#ffffff"
  ink: "#333333"
  link: "#0088cc"
  accent: "#179cde"
  wash: "rgba(28, 147, 227, 0.08)"
  line: "#eeeeee"
  line-soft: "rgba(0, 0, 0, 0.06)"
  code-inline: "#c61717"
  code-block: "#546172"
typography:
  title:
    fontFamily: '-apple-system, "system-ui", "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif'
    fontSize: "clamp(1.5rem, 3.4vw, 1.75rem)"
    fontWeight: 600
    lineHeight: 1.25
  section:
    fontFamily: '-apple-system, "system-ui", "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif'
    fontSize: "20px"
    fontWeight: 600
    lineHeight: 1.3
  subsection:
    fontFamily: '-apple-system, "system-ui", "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif'
    fontSize: "16px"
    fontWeight: 600
    lineHeight: 1.4
  lead:
    fontFamily: '-apple-system, "system-ui", "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif'
    fontSize: "16px"
    fontWeight: 400
    lineHeight: 1.6
  body:
    fontFamily: '-apple-system, "system-ui", "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif'
    fontSize: "15px"
    fontWeight: 400
    lineHeight: 1.6
  code:
    fontFamily: 'ui-monospace, SFMono-Regular, "SF Mono", Consolas, "Liberation Mono", Menlo, monospace'
    fontSize: "13.5px"
    fontWeight: 400
    lineHeight: 1.65
  label:
    fontFamily: '-apple-system, "system-ui", "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif'
    fontSize: "11.5px"
    fontWeight: 600
    lineHeight: 1.4
    letterSpacing: "0.055em"
rounded:
  action: "5px"
  callout: "5px 8px 8px 5px"
  code: "8px"
  avatar: "50%"
  scrollbar: "999px"
components:
  text-link:
    textColor: "{colors.link}"
  note:
    backgroundColor: "{colors.wash}"
    textColor: "{colors.ink}"
    rounded: "{rounded.callout}"
    padding: "4px 10px"
  code-block:
    backgroundColor: "{colors.wash}"
    textColor: "{colors.code-block}"
    rounded: "{rounded.code}"
    padding: "11px 14px 12px"
  toc-link:
    textColor: "{colors.ink}"
  toc-link-active:
    textColor: "{colors.link}"
  faq-summary:
    textColor: "{colors.ink}"
    padding: "11px 0"
  skip-link:
    backgroundColor: "{colors.link}"
    textColor: "{colors.page}"
    rounded: "{rounded.action}"
    padding: "10px 14px"
---

# Design System: Telegram Archive Docs

## Overview

**Creative North Star: "The Content-Only Telegram Manual"**

This is the reference stripped to its useful center. No site header, no logo-and-slogan hero, no footer. The page opens directly on a plain document: a short title and orientation, then the setup instructions and reference material. The visible world is Telegram's FAQ page rather than a dashboard, a landing page, or a sidebar-heavy developer portal.

The visual system is almost entirely inherited from the content styling of `telegram.org/faq`: white paper, `#333333` text, `#0088cc` links, a pale blue note wash with a `2px` `#179cde` bar, and `#c61717` inline code. The one addition is a quiet "On this page" rail, which helps a long reference without becoming site chrome. Section rules and space do the structural work; there are no cards, shadows, gradients, or calls to action.

**Key Characteristics:**
- No site header, hero, footer, logo lockup, or filled CTA.
- One 760px reading column beside a 210px sticky contents rail on desktop.
- Telegram FAQ palette copied as literal values, not approximated.
- Compact 15px/1.6 system-sans body, 20px section headings, 16px subheadings.
- 1px rules and a single pale blue wash supply all structure.
- Native details disclosure for FAQ and the mobile contents list.
- One-column handoff below 980px, with no horizontal page overflow.

## Colors

The palette is sampled from `https://telegram.org/faq` (25 Dec 2026): the page background, text, links, inline code, block code, note strip, accent bar, and rules. It is intentionally not a new brand palette.

### Primary

- **Telegram Link Blue** (`link`, `#0088cc`): every link, the active contents entry, the "Copy" action, step numbers, bullet markers, FAQ chevrons, source-code label hover, focus outline, caret, and skip-link fill. It is the single interactive color.
- **Note Accent** (`accent`, `#179cde`): the 2px left bar of a note strip only.
- **Note Wash** (`wash`, `rgba(28, 147, 227, 0.08)`): the background of every callout and code block. It composites over the white page as the pale blue used by the FAQ.

### Neutral

- **Paper White** (`page`, `#ffffff`): page ground and the resting text color on the skip link.
- **Body Ink** (`ink`, `#333333`): body copy, headings, table content, FAQ text, and list text.
- **Rule** (`line`, `#eeeeee`): the top rule between document sections and the default horizontal separator.
- **Faint Rule** (`line-soft`, `rgba(0, 0, 0, 0.06)`): table row borders, matching the FAQ table CSS.
- **Inline Code Red** (`code-inline`, `#c61717`): inline code only, with no chip or background.
- **Block Code Slate** (`code-block`, `#546172`): text inside the pale-blue code block.
- **Scrollbar blue**: RGBA states derived from `link`/`wash`; selection is the same hue at 0.2 alpha.

**The FAQ-Exact Rule.** The content palette is copied, not tuned: `#ffffff`, `#333333`, `#0088cc`, `#179cde`, `#c61717`, `#546172`, `#eeeeee`, `rgba(0, 0, 0, 0.06)`, and `rgba(28, 147, 227, 0.08)`. Do not substitute a darker "accessible" blue or a gray chip behind inline code.

**The No New Hue Rule.** No green success color, purple accent, amber warning, dark surface, or gradient enters the page. State is carried by text, position, and the existing blue or code red.

## Typography

**Display Font:** Platform system sans — `-apple-system, "system-ui", "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif`

**Body Font:** The same platform system sans.

**Label/Mono Font:** Platform monospace — `ui-monospace, SFMono-Regular, "SF Mono", Consolas, "Liberation Mono", Menlo, monospace`

**Character:** Plain, compact, and editorial in the FAQ sense. There is no display face, no webfont request, and no negative tracking. Hierarchy comes from 600 weight, modest size steps, and vertical space.

### Hierarchy

- **Title** (600, `clamp(1.5rem, 3.4vw, 1.75rem)`, 1.25, 0): the single h1, "Telegram Archive"; the clamp resolves to 24px on narrow screens.
- **Section** (600, 20px, 1.3, 0): every h2 at every viewport.
- **Subsection** (600, 16px, 1.4, 0): h3 headings, FAQ questions, and Mini App names.
- **Lead** (400, 16px, 1.6, 0): the one paragraph directly below the title.
- **Body** (400, 15px, 1.6, 0): paragraphs, list items, table cells, callout copy, FAQ answers.
- **Label** (600, 11.5px, 1.4, 0.055em, uppercase): table headers; the contents label is 12px at 0.075em.
- **Code** (400, 13.5px, 1.65, 0, mono): inline code and code blocks at every viewport.

**The No-Webfont Rule.** No typeface is downloaded. The exact system stacks are the typographic identity, as on the FAQ page.

**The No Tracking Rule.** Letter spacing is zero for headings and body; only the small uppercase labels add positive tracking.

## Layout

A single 1120px frame holds a two-column document shell: 210px contents rail and a 760px reading column, with a `clamp(36px, 5vw, 64px)` gap. The shell starts 42px from the top of the page with no header above it, and ends with 72px of white space below the article. There is no global site navigation.

- **Reading column:** all content is left aligned inside 760px. No centered hero or card container. The lead, note strip, section rule, and content share the same left edge.
- **Contents rail:** sticky at 28px from the viewport top, with a 1px left rule and a 2px active border. It scrolls inside `calc(100vh - 56px)`.
- **Section rhythm:** every `.doc-section` adds 28px above and 28px of top padding, with a 1px top rule. Headings use 20px/1.3, h3 uses 32px top margin, body paragraphs 16px bottom margin.
- **Breakpoints:** at 980px the contents rail leaves the page and the article takes a single 760px track; an in-flow `<details class="toc-mobile">` appears below the introduction. At 620px spacing compacts and tables stack with `data-label` captions.
- **Anchors:** section anchors use 24px scroll margin and smooth scrolling. There is no sticky header to offset.
- **Motion:** only a 140–180ms ease-out underline/border/chevron state change and smooth in-page scrolling. `prefers-reduced-motion` removes both.

**The No Chrome Rule.** No site header, logo hero, top navigation, call-to-action button, or footer returns. A contents rail and a mobile disclosure are the only navigation.

**The One-Column Handoff Rule.** 980px drops the sticky rail and inserts the closed in-flow contents disclosure; 620px compacts spacing and stacks tables. Each step removes structure, never adds a new panel.

## Elevation & Depth

The page is flat. There are no shadows, text shadows, gradients, floating panels, or overlapping layers. Depth is conveyed only by the order of 1px rules, white space, and the pale blue wash behind notes and code blocks.

There is no shadow vocabulary. The callout bar, an absolutely positioned 2px pseudo-element, is the only overlay-like element and is decorative.

**The Flat Paper Rule.** Nothing floats. Rules and the single blue wash are the full depth system.

## Shapes

The shapes come from the FAQ content styles: a note strip uses a `5px 8px 8px 5px` radius with a square-edged `2px` left bar; a code block uses an 8px radius; table cells and rules stay square except for their collapse. Mini App avatars are 50% circles. The skip link uses a 5px radius because it is a temporary focus control.

**The Two-Radius Rule.** Use 8px for code blocks, the FAQ's `5px 8px 8px 5px` for notes, and 50% only for the Mini App avatars. No pills, huge corners, clipped blobs, or tilted shapes.

**The Left-Bar Exception Rule.** The 2px `#179cde` rule on a note strip is the only accent border in the system; it is copied from the FAQ blockquote (`::before`). No other element gets a colored side bar.

## Components

### Inline text link

- Blue `#0088cc`, no resting underline, underline on hover; 15px body type. In prose it sits within the 760px measure.
- Focus gets a 2px `#0088cc` outline at 3px offset.

### On-this-page contents

- **Desktop:** 210px sticky rail; 1px `#eeeeee` left rule; 14px links with 6px 14px padding; `#333333` resting color; hover turns `#0088cc` with underline; active is `#0088cc`, 600 weight, and a 2px blue left border. Label is 12px uppercase 600 at 0.075em.
- **Mobile:** the rail disappears below 980px. A `<details class="toc-mobile">` below the intro has a blue "On this page" summary, a right-chevron built from 1.7px borders, and the same five anchors. It closes when a link is chosen.

### Note strip / callout

- Absolute `2px` `#179cde` left bar with 5px left corners; `rgba(28, 147, 227, 0.08)` fill; `5px 8px 8px 5px` radius; `4px 10px` padding; 15px/1.6 text. Paragraph margins are zero; stacked paragraphs use 8px.
- Two instances: the short orientation note under the title and the Whisper note inside Settings. No icon, border box, heading, or button is added.

### Code block and copy action

- 8px radius; `rgba(28, 147, 227, 0.08)` fill; `11px 14px 12px` padding. The label row is a 12px mono caption at `#333333`; the Copy control is 13px `#0088cc` text, not a filled button.
- Preformatted text is 13.5px/1.65 mono in `#546172`, horizontally scrollable when needed, and marked as a labelled group.
- JS inserts the Copy button. It changes to "Copied" (also "Copy failed" on failure) for 2.3s, uses the polite live region, and adds no new color.
- Inline code is `#c61717` on white with no padding or chip, matching the FAQ's `:not(pre) > code`.

### Data tables

- No outer card border. 1px top and bottom rules; header rule and body row rules in `rgba(0, 0, 0, 0.06)`; `9px 12px` cells with the first column flush to the reading edge; 14.5px content; 600-weight headers; 11.5px uppercase `#333333` column labels.
- Tables sit inside a focusable `.table-scroll` region with a visually hidden caption. Below 620px the table becomes stacked blocks; columns that need labels print them via `data-label`.

### FAQ details

- Native `<details>` rows with 1px `#eeeeee` top rules. Summary is 16px/600 `#333333` with an 8px CSS-border chevron in `#0088cc`; it rotates from 45° to 225° on open. Answers are 15px/1.6 `#333333`, padded 15px at the bottom. The first question is open.
- No shadow, card background, or JavaScript accordion.

### Quick-start steps

- A native `<ol class="steps">` with 23px inline padding and 26px spacing between items. The marker is 600-weight `#0088cc`; step headings are 16px h3s; code blocks reuse the shared blue wash. Nothing is numbered with a filled disc.

### Mini App rows

- A list with a 1px top rule and `#eeeeee` row separators; 48px circular avatar at left, 15px gap, 16px title line and 15px description. Handles are 12px `#333333` text (not code-red). Rows collapse to 42px avatars below 620px.

## Do's and Don'ts

### Do:

- **Do** keep the page content-first: start with the h1, one orientation paragraph, one note strip, then the first section. No site header, hero, footer, or CTA.
- **Do** use the FAQ's literal palette: page `#ffffff`, ink `#333333`, links `#0088cc`, accent `#179cde`, wash `rgba(28, 147, 227, 0.08)`, inline code `#c61717`, block code `#546172`, rules `#eeeeee` / `rgba(0, 0, 0, 0.06)`.
- **Do** keep 15px/1.6 body text and the system-sans / system-mono stacks with zero letter spacing.
- **Do** use 1px rules and the single pale-blue wash for structure; no gradients, shadows, cards, or extra hue.
- **Do** keep the 210px "On this page" rail on desktop, replace it with the `<details>` disclosure below 980px, and keep section-anchor scroll margins at 24px.
- **Do** preserve the two note strips with their 2px `#179cde` pseudo-element bar and `5px 8px 8px 5px` radius.
- **Do** keep code blocks 8px rounded on the blue wash, with inline code red and no chip.
- **Do** use native `<details>` for FAQ and mobile contents, one h1, section h2s, `aria-current="location"`, focus outlines, a skip link, and reduced-motion rules.
- **Do** keep tables borderless outside the hairline rows, with stacked labelled blocks below 620px; keep all anchors and Copy controls working.

### Don't:

- **Don't** reintroduce a site header, logo hero, footer, mobile menu/hamburger, or filled button; the only visible controls are text links, disclosure summaries, and the copy action.
- **Don't** substitute a darker blue or a gray chip behind code; the literal FAQ colors are the contract.
- **Don't** import a dark sidebar, card grid, shadowed surface, gradient, large-radius panel, or marketing illustration.
- **Don't** load a webfont or add negative tracking, bold display faces, or color-tinted headings.
- **Don't** add a second blue accent or bring in green/amber/purple state colors.
- **Don't** put an outer border around tables or turn inline code into a pill.
- **Don't** use the Telegram paper plane or imply affiliation; the page says it is unofficial and not affiliated with Telegram.
- **Don't** introduce a dark theme; `color-scheme: light` and the `telegram.org/faq` light theme are the committed world.
