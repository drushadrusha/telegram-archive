# telegram-archive

Self-hosted local Telegram archive backed by a native MTProto server and served through Telegram Web K on a single port.

## Features

- **Native MTProto over WebSocket** — Telegram Web K connects directly to your local Go server (`gotd/td` + SQLite WAL/FTS5 + content-addressed media store).
- **Telegram Web K interface** — browse archived chats, media, contacts, stories, folders, themes, wallpapers, pins, and archived dialogs as in real Telegram.
- **Built-in Mini Apps & Bots** (all inside Telegram Web, default `System` folder with sidebar folders enabled):
  - **Chat Archive** (`@archive_bot`) — connect Telegram accounts, preview and archive chats.
  - **Story Archive** (`@story_archive_bot`) — browse and save profile stories in full quality.
  - **Settings** (`@archive_settings_bot`) — configure Whisper API URL, auto-transcription, LLM endpoint, map tile servers (built-in presets or custom XYZ server), translator, and HTTP Basic Auth.
  - **Archive AI** (`@archive_ai_bot`) — FTS5 + Whisper transcript search bot with optional OpenAI-compatible LLM (Ollama, LM Studio, OpenAI, etc.) and clickable message links.
- **Saved Messages** — local writable notes, forwarding, and deletion.
- **Voice & video transcription** — optional `whisper.cpp` sidecar with manual and automatic background transcription; transcripts are indexed for full-text search.
- **Debug Showcase** — the System folder includes a test channel with polls, quizzes, reactions, media, transcripts, and a linked discussion.
- **Translation** — `messages.translateText` via MyMemory (configurable in Settings).
- **Multi-account & flexible hosting** — switch between multiple archived accounts in the sidebar; works on any port, domain, or subdomain with dynamic CSP origins.

## Quick start (Docker Compose)

Without Whisper:

```yaml
services:
  archive:
    build: .
    restart: unless-stopped
    ports:
      - "127.0.0.1:8080:8080"
    environment:
      ARCHIVE_MT_LISTEN: "127.0.0.1:17300"
      TG_API_ID: ${TG_API_ID:-}
      TG_API_HASH: ${TG_API_HASH:-}
      # Optional: override when running behind a reverse proxy or on a separate subdomain
      # ARCHIVE_PUBLIC_URL: "https://apps.example.com/miniapp/"
      # ARCHIVE_PARENT_ORIGIN: "https://tg.example.com"
      # Optional: Whisper endpoint (or leave empty to run without Whisper)
      # WHISPER_URL: "http://whisper:8080/inference"
    volumes:
      - ./secrets:/run/secrets
      - ./data:/app/data
      - ./media:/app/media
    security_opt: [no-new-privileges:true]
    cap_drop: [ALL]

  # Optional: start with `docker compose --profile whisper up -d`
  whisper:
    image: ghcr.io/ggml-org/whisper.cpp:main
    profiles: ["whisper"]
    restart: unless-stopped
    command:
      - whisper-server -m /models/${WHISPER_MODEL:-ggml-small-q5_1.bin} --host 0.0.0.0 --port 8080 -l auto
    volumes:
      - ./data/whisper:/models:ro
    security_opt: [no-new-privileges:true]
    cap_drop: [ALL]
```

Open `http://127.0.0.1:8080/` and launch **Chat Archive** to connect your Telegram account and start importing.

To deploy a published image, replace `build: .` with `image: <registry>/<image>:<tag>` and run `docker compose up -d --pull always archive`. The image includes Web K and the Mini App. Remove any `./webk/upstream/dist` mount from older Compose files so the container serves the files bundled in the image.

To run with Whisper:

```bash
docker compose --profile whisper up -d
```

Set `WHISPER_URL=http://whisper:8080/inference` in env or directly in the **Settings** Mini App.

## License

[WTFPL](LICENSE) — except third-party/upstream components (such as Telegram Web K, which remains under GPLv3).
