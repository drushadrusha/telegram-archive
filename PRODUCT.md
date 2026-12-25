# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Stack

Existing Go server with a React/TypeScript frontend. The documentation site is a separate, self-contained static site in `docs/`: HTML, CSS, local assets, and a small amount of vanilla JavaScript, with no build step. The user confirmed that it must remain outside the Docker image and independent of the application's server routes.

## Users

People who want a private, searchable copy of their own Telegram history and media. They are comfortable running a small self-hosted service, and they need to get it running, archive an account, and understand the handful of settings that affect how it behaves.

## Product Purpose

Telegram Archive keeps a local copy of Telegram chats, media, contacts, folders, stories, and searchable text, and serves it back through Telegram Web K on one port. A practical English documentation site should help a self-hoster go from Compose file to first backup, find the right Mini App or setting, and resolve the common operational questions without reading the source.

## Positioning

It is a self-hosted archive with a native MTProto-over-WebSocket server, SQLite WAL plus FTS5, and a content-addressed media store. Telegram Web K talks to the local server as if it were Telegram, so browsing the archive uses the real Telegram client interface instead of a separate read-only viewer.

## Operating Context

- Deployment is commonly Docker Compose, with `./secrets`, `./data`, and `./media` mounted into the container and the web server exposed on port 8080.
- The documentation's Quick start pulls the published `ghcr.io/drushadrusha/telegram-archive:latest` image and includes an optional `whisper` profile. This exact flow was started and smoke-tested against the published image; the `linux/amd64` image needs the pinned Compose platform on Apple Silicon.
- The first successful flow is: supply Telegram API credentials, sign in (QR or phone/code/two-step password), choose chats in Chat Archive, and run a scan.
- Built-in Mini Apps and bots live in the default `System` folder: Chat Archive (`@archive_bot`), Story Archive (`@story_archive_bot`), Settings (`@archive_settings_bot`), and Archive AI (`@archive_ai_bot`).
- Optional services include whisper.cpp transcription and an OpenAI-compatible LLM endpoint. City-map previews use configurable tile servers.
- The app describes itself in its sign-in copy as unofficial. It is not a Telegram product.

## Capabilities and Constraints

- Native MTProto over WebSocket on a local Go server; Telegram Web K is bundled and served on the same port.
- Local SQLite archive, FTS5 message and transcript search, content-addressed media storage, multi-account support, and manual backups.
- Chat history and media; Stories archive; contacts and group rosters; dialogs, folders, pins, themes, wallpapers, and archived dialogs.
- Built-in Settings for Whisper URL and auto-transcription, Archive AI/LLM, map tiles, translation, and HTTP Basic Auth.
- Archive AI combines full-text search with an optional OpenAI-compatible LLM. Translation uses MyMemory by default.
- The docs must state only behaviour evidenced by the repository, must not invent benchmarks, hosted-service promises, or Telegram affiliation, and should stay at practical-minimum depth in English.
- The documentation folder must be deployable on any static host. It must not require the Go server to serve it or make relative links that only work when mounted inside the app.

## Brand Commitments

- The product is called Telegram Archive, is self-hosted, and is unofficial.
- The user explicitly asked that the documentation site follow the look of Telegram's own public website, then narrowed it to a content-only page using the exact colors of `telegram.org/faq`: remove the site header, hero section, and footer; keep only useful documentation content; use the FAQ's white, `#333333`, `#0088cc`, `#c61717`, `#179cde`, `#eeeeee`, and `rgba(28, 147, 227, 0.08)` content palette. The documentation must make that reference visible without presenting the project as an official Telegram site.

## Evidence on Hand

- `README.md` documents features, Compose setup, optional Whisper, and licence notes.
- `compose.yaml`, `Dockerfile`, `.env.example`, and `src/` are the source for deployment and environment behaviour.
- `web/backup.tsx`, `web/settings.tsx`, and `web/main.tsx` carry the first-run and settings wording.
- `src/bot_chat_archive.png`, `src/bot_story_archive.png`, `src/bot_settings.png`, and `src/bot_ai.png` are existing app assets that can identify the Mini Apps.
- No screenshots, usage statistics, pricing, public testimonials, or hosted demo are available. None may be fabricated.

## Product Principles

1. Your archive stays yours: data, media, and sessions live in local storage under the operator's control.
2. The client is the product: use real Telegram Web K behaviour and familiar Telegram surfaces rather than a bespoke viewer.
3. Prefer the local copy: reading and searching archived content must not depend on Telegram being reachable.
4. Be explicit about limits and irreversibility, including what must be backed up and when the unofficial app talks to Telegram.

## Accessibility & Inclusion

No product-specific standard was documented. The documentation site should meet normal web practice: semantic landmarks, keyboard-operable navigation and controls, visible focus, sufficient contrast, responsive layout, and reduced-motion support.
