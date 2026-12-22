#!/bin/sh
set -eu
cd "$(dirname "$0")"
rev=9d427e76a688569596e495ab43873bf05513c45e
if [ ! -d upstream ]; then
  git init upstream
  git -C upstream fetch --depth 1 https://github.com/TelegramOrg/Telegram-web-k.git "$rev"
  git -C upstream checkout --detach FETCH_HEAD
fi
cd upstream
test "$(git rev-parse HEAD)" = "$rev"
git checkout -- .
rm -f src/archive.ts src/archiveMap.ts src/archiveRSA.ts src/localStart.ts
pnpm install --frozen-lockfile --ignore-scripts
cp ../map.ts src/archiveMap.ts
cp ../rsa.ts src/archiveRSA.ts
cp ../start.ts src/localStart.ts
python3 - <<'PY'
from pathlib import Path
import re

html = Path("index.html")
html.write_text(re.sub(r"<script>.*?</script>", "", html.read_text(), flags=re.S))

def change(file, marker, replacement):
    path = Path(file)
    source = path.read_text()
    if replacement in source:
        return
    assert source.count(marker) == 1, f"{file}: marker not unique/found: {marker!r}"
    path.write_text(source.replace(marker, replacement))

# Draw Unicode emoji using Web K's bundled images on every platform.
change(
    "src/environment/emojiSupport.ts",
    "const IS_EMOJI_SUPPORTED = navigator.userAgent.search(/OS X|iPhone|iPad|iOS/i) !== -1/*  && false *//*  || true */;",
    "const IS_EMOJI_SUPPORTED = false;",
)

# A group icon may refer to a custom emoji outside the local archive.
change(
    "src/components/emoticonsDropdown/search.tsx",
    "if(props.type !== 'stickers' && group._ === 'emojiGroupPremium') {",
    "if(!document || (props.type !== 'stickers' && group._ === 'emojiGroupPremium')) {",
)

# Use local WebSocket MTProto endpoint directly (no HTTP bridge).
change(
    "src/lib/mtproto/dcConfigurator.ts",
    "export function constructTelegramWebSocketUrl(_dcId: DcId, connectionType: ConnectionType, premium?: boolean) {",
    "export function constructTelegramWebSocketUrl(_dcId: DcId, connectionType: ConnectionType, premium?: boolean) {\n  if((globalThis as any).__ARCHIVE_MTPROTO__?.wsUrl) return (globalThis as any).__ARCHIVE_MTPROTO__.wsUrl;",
)

# Trust the local MTProto server's RSA public key from the one-time invite ticket.
change(
    "src/lib/mtproto/rsaKeysManager.ts",
    "    if(Modes.test) {\n      this.publisKeysHex = this.testPublicKeysHex;\n    }",
    "    if((globalThis as any).__ARCHIVE_RSA__) {\n      this.publisKeysHex = [(globalThis as any).__ARCHIVE_RSA__];\n    } else if(Modes.test) {\n      this.publisKeysHex = this.testPublicKeysHex;\n    }",
)

# Run MTProto in the main thread so it shares the in-memory invite ticket without persisting it.
change(
    "src/config/modes.ts",
    "noSharedWorker: isFlagOn('noSharedWorker')",
    "noSharedWorker: true",
)
change(
    "src/config/modes.ts",
    "noWorker: isFlagOn('noWorker') || !!import.meta.env.VITE_NO_WORKER,",
    "noWorker: true,",
)
change(
    "src/config/modes.ts",
    "pfs: !isFlagOn('noPfs'),",
    "pfs: false,",
)
change(
    "src/config/modes.ts",
    "multipleTransports: !!(import.meta.env.VITE_MTPROTO_AUTO && import.meta.env.VITE_MTPROTO_HAS_HTTP && import.meta.env.VITE_MTPROTO_HAS_WS) && !isFlagOn('noMultipleTransports'),",
    "multipleTransports: false,",
)

# Skip probing official Telegram HTTP/WS endpoints.
change(
    "src/lib/mtproto/transports/controller.ts",
    "public async pingTransports() {",
    "public async pingTransports() { return {https: false, websocket: true};",
)
change(
    "src/lib/mtproto/transports/controller.ts",
    "public async waitForWebSocket() {",
    "public async waitForWebSocket() { return;",
)
change(
    "src/components/connectionStatus.ts",
    "const NO_STATUS = false;",
    "const NO_STATUS = true;",
)

# Update CSP for local OpenStreetMap tiles and switch entrypoint to localStart.ts.
change(
    "index.html",
    "img-src 'self' data: blob:;",
    "img-src 'self' data: blob: https://tile.openstreetmap.org;",
)
change("index.html", "src/index.ts", "src/localStart.ts")

# Authenticate the real MTProto WebSocket connection via auth.importLoginToken
# as soon as the primary DC networker finishes RSA/DH key exchange.
change(
    "src/lib/appManagers/apiManager.ts",
    "      this.changeNetworkerTransport(networker, transport);\n      networkers.unshift(networker);\n      this.setOnDrainIfNeeded(networker);\n      return networker;",
    """      this.changeNetworkerTransport(networker, transport);
      networkers.unshift(networker);
      this.setOnDrainIfNeeded(networker);
      const g = globalThis as any;
      if(connectionType === 'client' && g.__ARCHIVE_TOKEN__ && dcId === g.__ARCHIVE_MTPROTO__?.dc && !g.__ARCHIVE_AUTH_DONE__) {
        g.__ARCHIVE_AUTH_DONE__ = true;
        await networker.wrapApiCall('auth.importLoginToken', {token: g.__ARCHIVE_TOKEN__}, {ignoreErrors: true});
      }
      return networker;""",
)
change(
    "src/lib/appManagers/apiManager.ts",
    "    let transport = this.chooseServer(dcId, connectionType, transportType);",
    "    if(this.getAccountNumber() !== 1) return Promise.reject(makeError('ARCHIVE_SINGLE_ACCOUNT'));\n    let transport = this.chooseServer(dcId, connectionType, transportType);",
)

acct_marker = "static async get(accountNumber: ActiveAccountNumber, updating?: boolean, fresh?: boolean) {"
change(
    "src/lib/accounts/accountController.ts",
    acct_marker,
    acct_marker + """
    if(accountNumber !== 1) return {} as AccountSessionData;
    return ((globalThis as any).__ARCHIVE_SESSION__ ?? {}) as AccountSessionData;
""",
)

update_marker = "  static update(accountNumber: ActiveAccountNumber, changes: AccountDataChanges, overrideAll = false) {"
change(
    "src/lib/accounts/accountController.ts",
    update_marker,
    update_marker + """
    if(accountNumber === 1 && (globalThis as any).__ARCHIVE_SESSION__) {
      const g = globalThis as any;
      const next = typeof changes === 'function' ? changes(g.__ARCHIVE_SESSION__) : changes;
      if(next) {
        g.__ARCHIVE_SESSION__ = overrideAll ? next : {...g.__ARCHIVE_SESSION__, ...next};
        try { globalThis.sessionStorage.setItem('archive_mtproto_session', JSON.stringify(g.__ARCHIVE_SESSION__)); } catch {}
      }
    }
    if(accountNumber !== 1) return Promise.resolve();
""",
)

# Use local OpenStreetMap tile map component for geo messages.
geo = Path("src/components/wrappers/geo.ts")
source = geo.read_text()
if "archiveMap" not in source:
    start = source.index("    wrapPhoto({")
    end = source.index("  };\n\n  function getMetersPerPixel", start)
    source = "import {drawMap} from '../../archiveMap';\n" + source[:start] + """
    container.append(imageContainer);
    container.classList.remove('shimmer');
    svgPlaceholder.remove();
    oldImageContainer?.remove();
    middleware.onClean(drawMap(imageContainer,geo.lat,geo.long,zoom));
""" + source[end:]
    geo.write_text(source.replace("makeGoogleMapsUrl(geo)", "`https://www.openstreetmap.org/?mlat=${geo.lat}&mlon=${geo.long}`"))
PY
pnpm exec vite build
cp -R public/assets dist/
