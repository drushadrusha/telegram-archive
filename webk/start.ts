import { parseRSAPublicKeyPEM, decodeBase64 } from "./archiveRSA";

export type ArchiveTicket = {
  publicKey?: string;
  token?: string;
  dc: number;
  layer: number;
  wsUrl: string;
  userId?: number;
};

declare global {
  var __ARCHIVE_MTPROTO__: ArchiveTicket | undefined;
  var __ARCHIVE_RSA__: { modulus: string; exponent: string } | undefined;
  var __ARCHIVE_TOKEN__: Uint8Array | undefined;
  var __ARCHIVE_SESSION__: Record<string, any> | undefined;
  var __ARCHIVE_AUTH_DONE__: boolean | undefined;
}

const RECONNECT_KEY = "archive_mtproto_reconnect";
const SESSION_KEY = "archive_mtproto_session";

async function start() {
  const launch = new URLSearchParams(location.search).has("launch");
  history.replaceState(null, "", "/");

  let ticket: ArchiveTicket | undefined;
  if (launch) {
    document.title = "Connecting to local MTProto server…";
    const opener = window.opener;
    if (!opener) throw Error("Open Telegram Web from Archive Settings.");
    ticket = await new Promise<ArchiveTicket>((resolve, reject) => {
      const timeout = setTimeout(() => {
        window.removeEventListener("message", receive);
        reject(
          Error(
            "Connection timed out. Reopen Telegram Web from Archive Settings.",
          ),
        );
      }, 30000);
      function receive(event: MessageEvent) {
        if (event.source !== opener || event.data?.type !== "archive-ticket")
          return;
        if (!/^https?:\/\/(localhost|127\.0\.0\.1)(:\d+)?$/.test(event.origin))
          return;
        window.removeEventListener("message", receive);
        clearTimeout(timeout);
        resolve(event.data.ticket);
      }
      window.addEventListener("message", receive);
      opener.postMessage("webk-ready", "*");
    });
    window.opener = null;

    if (!ticket?.publicKey || !ticket?.token || !ticket?.wsUrl) {
      throw Error("Invalid archive MTProto ticket.");
    }
    sessionStorage.clear();
    sessionStorage.setItem(
      RECONNECT_KEY,
      JSON.stringify({
        dc: ticket.dc,
        layer: ticket.layer,
        wsUrl: ticket.wsUrl,
        userId: ticket.userId,
      }),
    );
    globalThis.__ARCHIVE_RSA__ = parseRSAPublicKeyPEM(ticket.publicKey);
    globalThis.__ARCHIVE_TOKEN__ = decodeBase64(ticket.token);
    globalThis.__ARCHIVE_SESSION__ = {
      dcId: ticket.dc,
      userId: Number(ticket.userId || 999999999999),
    };
  } else {
    // Allow seamless F5 reload within the same tab using the active MTProto authKey.
    const savedMeta = sessionStorage.getItem(RECONNECT_KEY);
    const savedSession = sessionStorage.getItem(SESSION_KEY);
    if (!savedMeta || !savedSession) {
      document.body.innerText =
        "Open in Telegram Web (experimental) is available in Archive Settings.";
      return;
    }
    ticket = JSON.parse(savedMeta) as ArchiveTicket;
    globalThis.__ARCHIVE_SESSION__ = JSON.parse(savedSession);
    globalThis.__ARCHIVE_AUTH_DONE__ = true;
  }

  localStorage.clear();
  if (launch) {
    const clearDBs = (async () => {
      const dbs = (await indexedDB.databases?.().catch(() => [])) || [];
      await Promise.allSettled(
        dbs
          .filter((db) => db.name)
          .map(
            (db) =>
              new Promise<void>((resolve) => {
                const timer = setTimeout(resolve, 600);
                try {
                  const req = indexedDB.deleteDatabase(db.name!);
                  req.onsuccess = req.onerror = req.onblocked = () => {
                    clearTimeout(timer);
                    resolve();
                  };
                } catch {
                  clearTimeout(timer);
                  resolve();
                }
              }),
          ),
      );
    })();
    const clearCaches = caches
      .keys()
      .then((keys) =>
        Promise.allSettled(keys.map((name) => caches.delete(name))),
      )
      .catch(() => {});
    await Promise.all([clearDBs, clearCaches]);
  }

  globalThis.__ARCHIVE_MTPROTO__ = ticket;

  await import("./index");
  document.dispatchEvent(new Event("DOMContentLoaded"));

  const style = document.createElement("style");
  style.textContent = `
    .chat-input,.btn-new-message,.btn-send,#new-menu,.btn-update,.archive-session ~ .sr-only{display:none!important}
    .archive-session{flex:none;width:36px;height:36px;display:grid;place-items:center;color:var(--secondary-text-color,#777);background:none;border-radius:50%;cursor:pointer}
    .archive-session:hover{background:var(--light-secondary-text-color,#eee)}
    #column-left .input-search{min-width:0}
  `;
  const timer = setInterval(() => {
    const field = document.querySelector("#column-left .input-search");
    if (
      !field ||
      field.previousElementSibling?.classList.contains("archive-session")
    )
      return;
    const button = document.createElement("button");
    button.className = "archive-session";
    button.title = "Local archive · Disconnect";
    button.setAttribute("aria-label", button.title);
    button.innerHTML =
      '<svg width="21" height="21" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M10 4H5a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h5M10 12h11m-5-5 5 5-5 5"/></svg>';
    button.onclick = () => {
      sessionStorage.clear();
      location.replace("/");
    };
    field.after(button);
    clearInterval(timer);
  }, 500);
  document.head.append(style);
}
start().catch((err) => {
  sessionStorage.clear();
  document.body.innerText = String(err);
});
