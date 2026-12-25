import { parseRSAPublicKeyPEM, decodeBase64 } from "./archiveRSA";
import type { ArchiveTileConfig } from "./archiveMap";

export type ArchiveTicket = {
  publicKey?: string;
  token?: string;
  dc: number;
  layer: number;
  wsUrl: string;
  userId?: number;
  bootId?: string;
  tiles?: ArchiveTileConfig;
};

declare global {
  var __ARCHIVE_MTPROTO__: ArchiveTicket | undefined;
  var __ARCHIVE_RSA__: { modulus: string; exponent: string } | undefined;
  var __ARCHIVE_TOKEN__: Uint8Array | undefined;
  var __ARCHIVE_SESSION__: Record<string, any> | undefined;
  var __ARCHIVE_AUTH_DONE__: boolean | undefined;
  var __ARCHIVE_TILES__: ArchiveTileConfig | undefined;
}

const RECONNECT_KEY = "archive_mtproto_reconnect";
const SESSION_KEY = "archive_mtproto_session";
const ACTIVE_PROFILE_KEY = "archive_active_profile";

type ArchiveAccount = {
  id: string;
  label?: string;
  display?: string;
  owner?: string;
};

async function fetchAccounts(): Promise<ArchiveAccount[]> {
  try {
    const res = await fetch("/api/accounts", { credentials: "same-origin" });
    if (!res.ok) return [];
    const data = await res.json();
    return Array.isArray(data) ? data : [];
  } catch {
    return [];
  }
}

async function requestTicket(account = "main"): Promise<ArchiveTicket | null> {
  const res = await fetch("/api/mtproto/ticket", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json", "X-Archive": "1" },
    body: JSON.stringify({ account }),
  });
  if (res.status === 401) return null;
  if (!res.ok) throw Error((await res.text()).trim() || "Could not connect to archive.");
  return res.json();
}

function promptUnlock(): Promise<ArchiveTicket> {
  return new Promise((resolve, reject) => {
    const dark = window.matchMedia?.("(prefers-color-scheme: dark)").matches;
    document.title = "Unlock Local Archive";
    document.body.innerHTML = "";
    const wrap = document.createElement("div");
    wrap.style.cssText = `
      min-height:100vh;display:grid;place-items:center;padding:24px;box-sizing:border-box;
      font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;
      background:${dark ? "#181818" : "#f4f4f5"};color:${dark ? "#f5f5f5" : "#111"};
    `;
    const form = document.createElement("form");
    form.style.cssText = `
      width:100%;max-width:340px;padding:28px 24px;border-radius:16px;
      background:${dark ? "#212121" : "#fff"};
      box-shadow:0 8px 32px rgba(0,0,0,${dark ? "0.4" : "0.08"});
      display:flex;flex-direction:column;gap:14px;box-sizing:border-box;
    `;
    form.innerHTML = `
      <div style="text-align:center">
        <div style="font-size:20px;font-weight:600;margin-bottom:6px">Local Archive</div>
        <div style="font-size:13px;opacity:.65">Enter your archive password to open Telegram Web</div>
      </div>
      <input name="password" type="password" placeholder="Archive password" autofocus required
        style="padding:11px 13px;border-radius:10px;font-size:15px;outline:none;
        border:1px solid ${dark ? "#3a3a3a" : "#d9d9de"};
        background:${dark ? "#181818" : "#fafafa"};color:inherit;" />
      <div data-err style="color:#e53935;font-size:13px;min-height:16px;display:none"></div>
      <button type="submit"
        style="padding:11px 14px;border:0;border-radius:10px;font-size:15px;font-weight:600;
        background:#2196ed;color:#fff;cursor:pointer;">Unlock &amp; Open</button>
    `;
    const errEl = form.querySelector<HTMLDivElement>("[data-err]")!;
    const btn = form.querySelector<HTMLButtonElement>("button")!;
    const input = form.querySelector<HTMLInputElement>("input")!;
    form.onsubmit = async (e) => {
      e.preventDefault();
      btn.disabled = true;
      errEl.style.display = "none";
      try {
        const login = await fetch("/api/auth/login", {
          method: "POST",
          credentials: "same-origin",
          headers: { "Content-Type": "application/json", "X-Archive": "1" },
          body: JSON.stringify({ password: input.value, value: "" }),
        });
        if (!login.ok) {
          throw Error((await login.text()).trim() || "Wrong password.");
        }
        const ticket = await requestTicket();
        if (!ticket) throw Error("Could not create MTProto session.");
        document.body.innerHTML = "";
        resolve(ticket);
      } catch (err) {
        errEl.textContent = err instanceof Error ? err.message : String(err);
        errEl.style.display = "block";
        btn.disabled = false;
      }
    };
    wrap.append(form);
    document.body.append(wrap);
    input.focus();
  });
}

async function start() {
  const launch = new URLSearchParams(location.search).has("launch");
  history.replaceState(null, "", "/");

  let activeProfile = sessionStorage.getItem(ACTIVE_PROFILE_KEY) || "main";
  let ticket: ArchiveTicket | undefined;
  let freshAuth = false;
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
    freshAuth = true;
  } else {
    // Allow seamless F5 reload within the same tab using the active MTProto authKey,
    // unless the archive server restarted (in-memory auth keys are ephemeral).
    const savedMeta = sessionStorage.getItem(RECONNECT_KEY);
    const savedSession = sessionStorage.getItem(SESSION_KEY);
    let canReuse = false;
    if (savedMeta && savedSession) {
      const parsed = JSON.parse(savedMeta) as ArchiveTicket;
      try {
        const res = await fetch("/api/mtproto/epoch", {
          credentials: "same-origin",
        });
        if (res.ok) {
          const { bootId, tiles } = (await res.json()) as {
            bootId?: string;
            tiles?: ArchiveTileConfig;
          };
          if (tiles) globalThis.__ARCHIVE_TILES__ = tiles;
          canReuse = Boolean(bootId && parsed.bootId === bootId);
        }
      } catch {
        canReuse = false;
      }
      if (canReuse) {
        ticket = parsed;
        globalThis.__ARCHIVE_SESSION__ = JSON.parse(savedSession);
        globalThis.__ARCHIVE_AUTH_DONE__ = true;
      }
    }
    if (!canReuse) {
      // Direct visit to http://127.0.0.1:8080/: auto-connect if already unlocked,
      // otherwise show an inline archive password prompt.
      const direct = await requestTicket(activeProfile);
      ticket = direct ?? (await promptUnlock());
      freshAuth = true;
    }
  }

  if (freshAuth) {
    if (!ticket?.publicKey || !ticket?.token || !ticket?.wsUrl) {
      throw Error("Invalid archive MTProto ticket.");
    }
    sessionStorage.clear();
    sessionStorage.setItem(ACTIVE_PROFILE_KEY, activeProfile);
    sessionStorage.setItem(
      RECONNECT_KEY,
      JSON.stringify({
        dc: ticket.dc,
        layer: ticket.layer,
        wsUrl: ticket.wsUrl,
        userId: ticket.userId,
        bootId: ticket.bootId,
      }),
    );
    globalThis.__ARCHIVE_RSA__ = parseRSAPublicKeyPEM(ticket.publicKey);
    globalThis.__ARCHIVE_TOKEN__ = decodeBase64(ticket.token);
    globalThis.__ARCHIVE_SESSION__ = {
      dcId: ticket.dc,
      userId: Number(ticket.userId || 999999999999),
    };
  }

  localStorage.clear();
  if (freshAuth) {
    // Keep tweb-common across archive restarts so language, folders layout
    // (tabsInSidebar), color theme and wallpaper preferences persist.
    const clearDBs = (async () => {
      const dbs = (await indexedDB.databases?.().catch(() => [])) || [];
      await Promise.allSettled(
        dbs
          .filter((db) => db.name && db.name !== "tweb-common")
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

  if (ticket?.tiles) {
    globalThis.__ARCHIVE_TILES__ = ticket.tiles;
  } else if (!globalThis.__ARCHIVE_TILES__) {
    try {
      const res = await fetch("/api/settings/tiles", {
        credentials: "same-origin",
      });
      if (res.ok) {
        globalThis.__ARCHIVE_TILES__ = (await res.json()) as ArchiveTileConfig;
      }
    } catch {}
  }

  window.addEventListener("message", (event) => {
    if (event.data?.type !== "archive-tiles-updated") return;
    void fetch("/api/settings/tiles", { credentials: "same-origin" })
      .then((r) => (r.ok ? r.json() : null))
      .then((tiles: ArchiveTileConfig | null) => {
        if (tiles && typeof tiles.template === "string") {
          globalThis.__ARCHIVE_TILES__ = tiles;
          window.dispatchEvent(new CustomEvent("archive-tiles-changed"));
        }
      })
      .catch(() => {});
  });

  globalThis.__ARCHIVE_MTPROTO__ = ticket;

  await import("./index");
  document.dispatchEvent(new Event("DOMContentLoaded"));

  const selfId = Number(ticket.userId || 999999999999);
  const style = document.createElement("style");
  style.textContent = `
    body:not(.is-saved-chat) .chat-input,
    body:not(.is-saved-chat) .btn-send,
    .btn-new-message,#new-menu,.btn-update,.archive-session ~ .sr-only{display:none!important}
    .archive-session{flex:none;width:36px;height:36px;display:grid;place-items:center;color:var(--secondary-text-color,#777);background:none;border-radius:50%;cursor:pointer}
    .archive-session:hover{background:var(--light-secondary-text-color,#eee)}
    #column-left .input-search{min-width:0}
    .archive-acc-avatar{width:24px;height:24px;border-radius:50%;display:grid;place-items:center;font-size:12px;font-weight:600;color:#fff;margin-inline-end:14px;flex:none}
    .archive-acc-item{display:flex;align-items:center}
    .archive-acc-check{margin-inline-start:auto;color:var(--primary-color,#3390ec);font-weight:700}
    .archive-acc-sep{height:1px;background:var(--border-color,rgba(0,0,0,.08));margin:4px 0}
  `;
  const accountColors = ["#3390ec", "#2ecc71", "#e67e22", "#9b59b6", "#e74c3c", "#1abc9c"];
  const accountLabel = (a: ArchiveAccount) =>
    a.label || a.display || (a.id === "main" ? "Main account" : a.id);
  const setupAccountSwitcher = async () => {
    const accounts = await fetchAccounts();
    if (accounts.length < 2) return;
    const injectIntoMenu = (menu: Element) => {
      if (menu.querySelector(".archive-acc-item")) return;
      const firstItem = menu.firstElementChild;
      if (!firstItem) return;
      const frag = document.createDocumentFragment();
      accounts.forEach((acc, idx) => {
        const name = accountLabel(acc);
        const btn = document.createElement("div");
        btn.className = "btn-menu-item rp-overflow archive-acc-item";
        btn.setAttribute("role", "menuitem");
        const av = document.createElement("span");
        av.className = "archive-acc-avatar";
        av.style.background = accountColors[idx % accountColors.length];
        av.textContent = name.slice(0, 1).toUpperCase();
        const label = document.createElement("span");
        label.className = "btn-menu-item-text";
        label.textContent = name;
        btn.append(av, label);
        if (acc.id === activeProfile) {
          const check = document.createElement("span");
          check.className = "archive-acc-check";
          check.textContent = "✓";
          btn.append(check);
        }
        btn.onclick = (e) => {
          e.stopPropagation();
          if (acc.id === activeProfile) return;
          sessionStorage.setItem(ACTIVE_PROFILE_KEY, acc.id);
          sessionStorage.removeItem(RECONNECT_KEY);
          sessionStorage.removeItem(SESSION_KEY);
          location.replace("/");
        };
        frag.append(btn);
      });
      const sep = document.createElement("div");
      sep.className = "archive-acc-sep";
      frag.append(sep);
      menu.insertBefore(frag, firstItem);
    };
    const observer = new MutationObserver(() => {
      document.querySelectorAll("#column-left .btn-menu.active, .btn-menu-toggle .btn-menu").forEach((menu) => {
        if (menu.textContent?.includes("Settings") || menu.textContent?.includes("Настройки")) {
          injectIntoMenu(menu);
        }
      });
    });
    observer.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ["class"] });
  };
  void setupAccountSwitcher();
  const syncSavedChat = () => {
    const peerEl = document.querySelector(".chat.active .topbar [data-peer-id]");
    const peerId = peerEl?.getAttribute("data-peer-id");
    document.body.classList.toggle(
      "is-saved-chat",
      peerId === String(selfId) || peerId === "777000104",
    );
  };
  window.addEventListener("hashchange", syncSavedChat);
  const centerObserver = new MutationObserver(syncSavedChat);
  centerObserver.observe(document.body, {
    childList: true,
    subtree: true,
    attributes: true,
    attributeFilter: ["data-peer-id", "class"],
  });
  syncSavedChat();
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
