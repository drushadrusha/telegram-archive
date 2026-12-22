# Local Archive

A self-hosted local archive for multiple Telegram accounts. The English web app uses [gotd](https://github.com/gotd/td) and the [Telegram Takeout API](https://core.telegram.org/api/takeout). It has no Telegram affiliation. The archive viewer works without an internet connection while the local server is running.

## Quick start

Install Docker with Compose and allow several GB of RAM for the first build. From this directory run

```sh
docker compose up -d --build
```

1. Open [localhost:8080](http://localhost:8080) before exposing a new instance through a proxy. The first visitor can create the archive password. Choose at least 12 characters and confirm it. Existing archives retain their password. To replace it, select **Change password on sign-in** and supply the current and new passwords, or use **Settings → Archive password** after unlocking.
2. In **Telegram**, enter your API ID and API Hash from [API development tools](https://my.telegram.org/apps) and select **Save and connect**. You can also select **Go to archive** to read local messages without signing in to Telegram.
3. The form checks the format. Telegram checks the credentials during sign-in. Use **Edit API credentials** before signing in to correct a typo. If already connected, disconnect first. Changes take effect immediately. The web settings take precedence over legacy TG_API_ID and TG_API_HASH environment values.

No configuration file is required for setup. For optional storage overrides, set ARCHIVE_MEDIA to an absolute writable path on an external disk and keep ARCHIVE_DATA on a local filesystem that supports SQLite locking. Check that removable drives are mounted before starting Docker. Run `docker compose up -d` after changing mount paths.

## Message examples

Open **Archive → Message examples** after unlocking. The 48 synthetic examples use the regular message renderer. The four tabs cover formatting and replies, playable media, simplified content and unavailable content. Select a timestamp on the edited example to see its previous version. Sample assets are bundled with the application, served after authentication and excluded from archived chats, search, storage statistics and export jobs. The sample voice and round video support local transcription and share the same cache as archived media.

## First backup

- Unlock the archive. In **Telegram**, scan the QR code with an authorized device or enter your number in international format and the code delivered by Telegram. If requested, enter the Telegram two-step verification password. The server keeps login challenges in memory only. Code delivery depends on [Telegram's sign-in rules](https://core.telegram.org/api/auth).
- **Telegram** and **Archive** share the left sidebar. In Telegram, use the filter to find **Backed up**, **Not backed up**, **Incomplete**, or chats in the **Telegram archive** folder. These statuses reflect saved backups and do not guarantee all new messages have been imported. Use **Refresh chats** to request current dialogs.
- Open a Telegram chat to preview up to 40 recent messages. This uses read-only history requests without marking messages read or starting an export. Attachments show labels and available embedded previews. Dialog snippets and small avatar previews are cached in memory. **Open archive** switches to the stored history.
- Select circles beside chats, then choose **Scan selected**. For one chat, choose **Scan chat** or **Update Backup** in the preview. Scanning fetches the text, metadata and embedded previews needed for the estimate. The temporary manifest lives in SQLite. When Telegram requests mobile approval, tap **Allow** on your phone. The server checks the pending takeout request every 10 seconds and resumes automatically. Ordinary flood limits remain in effect. Without approval, the export can proceed after the time indicated by Telegram.
- Review the scan without leaving the chat list. Expand a media category to see its largest files first, including their source chats and saved status. The cloud button reopens a pending backup. Find **Storage** and **Backup history** under **Settings**. The estimate includes one copy per Telegram media identifier. It may overestimate cross-ID duplicates or previously scanned metadata. Unknown-size avatars, disk allocation, generated previews and changes to available history affect actual usage. Per-chat totals can overlap. Keep at least 512 MiB free on each volume plus working space for the database and media.
- Use the category checkboxes to include or skip media, including files on pages you haven’t opened. Expand a category to make exceptions. The button shows the updated additional space immediately. Shared files count once and their selection applies across all selected chats. Already archived files stay on disk. Exclusions apply to this backup only. Skipped attachments keep their captions and can be fetched on the next update. The choice survives closing the dialog in the same tab.
- For channels with an accessible linked group, use **Include discussion group** to cancel the estimate and rescan with that whole group.
- Choose **Start Backup** to download originals. Use **Pause** and **Resume** for interruptions. **Cancel** stops the job and removes the scan manifest. Files already written can remain on disk. Cancellation does not roll back a completed database merge.
- **Incomplete** indicates unavailable, unsupported or damaged content. Review the issues and retry failed files. A full rescan may be needed for changed or inaccessible sources.
- In **Archive**, select a chat and choose **Update Backup** to fetch new messages, revisit the last 200 and check for missing originals. **Chat info → Full Rescan** checks older history and file integrity. Selecting a timestamp shows previous versions captured by earlier runs. Deleted ordinary messages stay in the local copy. Changes between scans may never be observed.
- **Settings → Disconnect Telegram** revokes the Telegram session. Finish or cancel pending exports first. The saved archive remains available. The database is bound to the first signed-in user. Use **Switch account → Add account** for another Telegram login.

## Account switching and local changes

Use the top-left account button to add, switch or rename accounts. Switching reloads this tab. Other tabs and ongoing jobs continue independently. The original archive stays in place. Each additional profile runs in the same container with its own database and encrypted Telegram session under `data/accounts/<id>` and originals under `media/accounts/<id>`. A new profile starts with the main profile’s API credentials if configured. The local password and encryption key are shared, so anyone who unlocks the app can access all profiles. Back up both complete volumes and the key together.

- Click the name at the top of an archived private chat to see the profile, Telegram ID, available username and **Groups in common**. Select a group to read it. Shared groups reflect archived membership and message history. Edit **Local name** in the profile or use **Chat info** to access media and files. You can also choose a participant in **People**. **Reset name** restores the source name.
- Right-click an archived message or use its **…** button. Choose a whole message or one attachment, then confirm. Removing an attachment preserves the caption. Within albums, select the individual item. Finish or cancel a pending backup first.
- Local deletions are permanent in the app, including affected versions. A list of excluded identifiers prevents reimport. Files and transcripts remain while another reference needs them. This does not securely erase database pages or external backups.
- Neither renaming nor deleting updates Telegram. Press **Escape** to close a dialog or clear the active chat.

## Reading history

Switching conversations restores the visible message and offset in each browser tab. Archive and Telegram previews have separate positions. Previews can only restore a message still within the 40 recent messages. Use the down arrow to return to the latest messages.

### Locations

Location messages, saved live locations and venues use the coordinates stored in the original Telegram object. Live locations are snapshots. The local overview uses Natural Earth data from [World Atlas](https://github.com/topojson/world-atlas). Street details load automatically when a map becomes visible. The online layer requests visible tiles from [OpenStreetMap](https://operations.osmfoundation.org/policies/tiles/). The tile server sees the approximate area and your IP. Opening the external link shares the exact coordinates. Offline viewing works without the street layer.

## Chat backgrounds

In **Settings → Chat background**, pick a wallpaper for this browser or choose **Match theme** to switch between Day and Night automatically. The wallpaper assets are served locally. Day and Night use Telegram Web A’s original pattern and palettes with static CSS gradients. The remaining backgrounds are original images from Telegram Desktop and Telegram Web K. [Sources and licenses](web/public/wallpapers/SOURCES.txt) are included in the image under `/wallpapers/`.

## Local transcripts

Choose **Transcribe** under a voice message, round video, music track or video. The Docker image bundles [whisper.cpp](https://github.com/ggml-org/whisper.cpp) and the [multilingual small Q5_1 model](https://huggingface.co/ggerganov/whisper.cpp/blob/main/ggml-small-q5_1.bin). The build downloads and checks the model once. Recognition runs locally on two CPU threads with automatic language detection. No personal media is uploaded.

Requests run one at a time and survive restarts. An interrupted recording starts over. The SQLite cache is keyed by the original file’s SHA-256, so identical recordings reuse the result. The transcript is stored in plaintext alongside archived messages. Both archive and chat searches include completed transcripts. Hiding the text leaves it searchable. Transcripts can contain recognition errors.

FFmpeg needs temporary space for 16 kHz mono PCM. Each recording is limited to 256 MiB of decoded audio (about 140 minutes), the available space above the 512 MiB reserve and a two-hour processing timeout. Missing audio streams, insufficient space or decoding failures can prevent transcription. Use **Retry** after correcting the problem.

## Groups and profiles

Open **People** to browse private contacts, known participants and authors from archived chats. Search by name, username or ID. Open a profile and choose an entry under **Archived chats** to read the conversation. An **Archived author** entry shows past activity and does not establish current membership.

Select the group title to open **Members**. Search by name, @username or Telegram ID. Select a sender in the conversation to open their profile. The membership snapshot includes the owner and administrators when Telegram exposes those roles. **Other authors** lists people who appear in the saved history but are absent from the visible roster. Restricted lists can be incomplete.

The server resolves authors from local records when upgrading older archives. When connected, it fetches membership and available profile thumbnails in the background after an import. Use **Refresh** in Members to request a new snapshot without rescanning history. Names, usernames and photos reflect available account information. Deleted accounts remain identifiable by their numeric IDs. Service messages display an English description derived from the saved Telegram action.

## Data and access

| Local path | Contents |
| --- | --- |
| `data/archive.sqlite` | Chats, TL objects and layer, messages, versions, FTS5, transcripts, jobs and scan manifests |
| `data/session` | AES-256-GCM encrypted Telegram session |
| `secrets/session` | Encryption key for the Telegram session and saved API credentials, generated on first use |
| `secrets/password` | Legacy installations only. This file no longer sets or resets the password. |
| `media/objects` | Original media addressed by SHA-256 |
| `media/temporary` | Partial files, resume checksums and temporary transcription audio |
| `media/thumbnails` | Regenerable previews |

The local password controls web access. **Chat data and media are unencrypted.** The database holds an Argon2id password hash and AES-256-GCM encrypted API credentials. Protect the directories, secrets, Docker daemon and host account. Prefer full-disk encryption for sensitive archives. Never publish the mounted directories as static files. To make a consistent second copy, stop the service with `docker compose stop`, back up both data directories including SQLite sidecars, secure the secrets separately and run `docker compose start`. Restore into the same mounts before starting a replacement container. Keep a recoverable copy of the encryption key. The saved API credentials and session cannot be decrypted without it.

Compose publishes HTTP at `127.0.0.1:${PORT:-8080}` and reserves `127.0.0.1:${MTPROTO_PORT:-17300}` for the optional MTProto listener. For other devices put your HTTPS reverse proxy in front of that address or connect it to the Compose network using `archive:8080`. Serve the app at the root of its own origin. Set `SECURE_COOKIE=true` for HTTPS. Forward cookies, Range requests and the X-Archive header. Disable buffering for `/api/events` and allow long-lived responses. Restrict access to your LAN or VPN. The app doesn't configure TLS.

## Limits

The exporter handles ordinary Telegram cloud history visible to the signed-in user. Secret chats, deleted data, inaccessible media, expiring and protected messages are excluded. A completed job covers the eligible data returned by Telegram. Unknown decoded media types retain their raw message when available. Some service events, polls, reactions, albums spanning page boundaries, forum threads and previews have simplified rendering. The browser's codec support can affect playback. Download the original if a preview fails.

Each account runs at most one export at a time. **Settings → Telegram request interval** controls the minimum pause after each Telegram API response (0.6 seconds by default, optionally 1.2 or 2.4). This affects previews, avatar requests and backups. Scrolling in the local archive uses the local server and is independent of that timer. The client backs off on transient errors and respects Telegram flood and export delays. No client can guarantee account safety or unrestricted access. Follow the [Telegram API terms](https://core.telegram.org/api/terms).

## Local MTProto server (experimental)

Select **Settings → Open in Telegram Web (experimental)** on the Docker host to browse the active profile. See the Web K build instructions below. The browser passes a single-use invite directly to the local Web K tab.

Invites expire after five minutes and can be redeemed once. A connection lasts up to one hour and depends on the issuing browser session. Locking the archive revokes its access. Restarting the server also rotates its public key. A disconnected client needs a new invite. Keep the listener on loopback or an isolated trusted network. This uses gotd's test-oriented `tgtest.Server` transport, with a separate session store per connection, and has not had a production security review. Do not expose it to the public internet.

### Client compatibility

This is a read-only subset, tested over TCP with gotd v0.180.0, API layer 237, DC 2, intermediate and abridged transports. A custom client must trust the invite's PEM public key and send its base64-decoded token to `auth.importLoginToken` after the MTProto handshake. This is local pairing, not Telegram's QR login. See `mtclient.go` and `TestTelegramClientAgainstArchive` in `mtserver_test.go`. No Telegram API credentials, exported Telegram session or official Telegram server are used by the reader. Stock Telegram Desktop and mobile apps do not support this invite workflow.

The server implements `help.getConfig`, `auth.importLoginToken`, `users.getUsers`, `updates.getState`, `messages.getDialogs`, `messages.getHistory`, `messages.getCustomEmojiDocuments` and `upload.getFile`. Other application methods are rejected. Use the same connection for files. History is paginated and originals are served in chunks, including HTTP Range support from the bridge. Local names, skipped files and local deletions are respected. Message rendering is a projection of the archive. Only archived files referenced by the selected profile can be downloaded. Peer photos use inputPeerPhotoFileLocation. The adapter preserves TL constructor names, flags and byte fields. Complex events, alternate video streams and attributes missing from the original snapshot can be simplified or absent. The reader uses the browser's native codecs. Use the main archive for search, transcripts, version history and management.

## Development and verification

```sh
go test -tags sqlite_fts5 ./...
MILLION=1 go test -tags sqlite_fts5 -run TestMillion -v .
go vet -tags sqlite_fts5 ./...
cd web
npm ci
npm run build
npx playwright install chromium
cd ..
./test-browser.sh
```

The browser test script generates a temporary password and submits it through the setup form. Use test data only. The Go tests use temporary directories, mock Telegram responses and never log in. To run the native Go server for development after building web/dist, set SECRETS_DIR to the local secrets directory and export the Telegram credentials explicitly if required. The binary listens on all interfaces inside its container. Use Compose for loopback binding.

Build a platform-specific image with `docker buildx build --platform linux/arm64 --load -t local-archive:arm64 .` or substitute linux/amd64 and the corresponding tag.

Run `./test-browser.sh` from the project root after starting Compose and installing the web test dependencies. This uses the running service's image to start a separate disposable container on a random loopback port. It tests empty storage, seeds 1,000 synthetic messages and an MP4, checks search, scroll position with delayed images and older pages, playback and HTTP Range, then restarts the disposable container and tests playback again. It requires Python 3 with SQLite FTS5, curl, OpenSSL and Docker.

### Local Telegram Web K (experimental, read-only)

Run these commands from the repository root with Docker Compose, Git, Python 3, Node 24 and pnpm 11 installed.

```sh
./webk/build.sh
docker compose up -d archive
docker compose up -d --build webk
```

The build script uses a dedicated checkout in `webk/upstream` pinned to [Telegram Web K 9d427e7](https://github.com/TelegramOrg/Telegram-web-k/tree/9d427e76a688569596e495ab43873bf05513c45e) (GPL-3.0-only). Keep that directory for the static file mount. The adapter and startup changes are in `webk/`. Internet access is needed for the build.

1. Unlock the archive at localhost or 127.0.0.1 on the Docker host and select the profile.
2. Choose **Settings → Open in Telegram Web (experimental)**. Allow pop-ups for the archive if prompted. The app opens [local Web K](http://127.0.0.1:8091/) in a new tab. No file transfer or Telegram credentials are needed.
3. Use **Local archive · Disconnect** when done. Use a dedicated private browser window and close it after use. Web K can cache data locally. Use one tab and one profile at a time.

The browser uses Web K's native MTProto 2.0 stack (Obfuscated2 + Abridged over WebSocket, RSA/DH key exchange, AES-256-IGE) directly against `/apiws` on the archive server. The separate `webk` container serves the static Web K bundle and transparently proxies the raw WebSocket upgrade for `/apiws` so the browser connects same-origin with no HTTP JSON/TL bridge and no database or Telegram session mounted. Pressing F5 reloads within the same tab by keeping the ephemeral session key in `sessionStorage` until you disconnect, lock the archive, or restart the server. The archive owner is flagged as `Premium: true` locally, and `messages.transcribeAudio` connects directly to the local `whisper.cpp` worker (with cached hits returned immediately and pending jobs pushed via `updateTranscribedAudio`). Web K receives structured messages, archived peer photos, stickers and emoji, file attributes, contacts, polls, replies, reactions and geographic points. Maps use OpenStreetMap tiles when visible. A live location is an archived point. Empty chats and detailed live services (sending, account management, stickers catalog, stories, calls) are unavailable. The original archive remains the primary viewer.

Stop the separate frontend with `docker compose stop webk`. The optional web/webk.spec.mjs browser test requires WEBK_FIXTURE=1, BASE_URL and TEST_PASSWORD_FILE with both services connected to the same disposable Design Team fixture.

### Profile stories

Open the pinned **Story Archive** bot in the local Telegram Web client and launch its mini app. Select the local account and open **My stories**. Click a tile to preview it, tick the stories to keep, then press **Archive selected**. The account must first be connected in Archive Manager. Keep the app open during the sync. Photos, videos, dates and captions are saved in that account’s local archive. You can reopen the mini app to browse saved stories after disconnecting Telegram. Run the sync again to pick up new stories and edits.

### Emoji

In the local Telegram Web client, open Saved Messages and use the smile button to insert emoji. The picker uses Web K’s bundled artwork and an offline English keyword index. Custom emoji saved with archived messages are available in the Archived emoji set. The archive viewer and Story Archive also use the bundled artwork for Unicode emoji in message text and story captions.
