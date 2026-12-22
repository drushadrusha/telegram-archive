async function start() {
  const launch = new URLSearchParams(location.search).has("launch");
  history.replaceState(null, "", "/");
  if (launch) {
    document.title = "Connecting to local archive…";
    const opener = window.opener;
    if (!opener) throw Error("Open Telegram Web from Archive Settings.");
    const ticket = await new Promise<unknown>((resolve, reject) => {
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
    const response = await fetch("/local/connect", {
      method: "POST",
      headers: { "X-Archive": "1", "Content-Type": "application/json" },
      body: JSON.stringify(ticket),
    });
    if (!response.ok)
      throw Error(
        "Could not connect. Reopen Telegram Web from Archive Settings.",
      );
  } else if (!(await fetch("/local/self")).ok) {
    document.body.innerText =
      "Open in Telegram Web (experimental) is available in Archive Settings.";
    return;
  }
  localStorage.clear();
  for (const db of await indexedDB.databases())
    if (db.name)
      await new Promise<void>((resolve, reject) => {
        const req = indexedDB.deleteDatabase(db.name!);
        req.onsuccess = () => resolve();
        req.onblocked = req.onerror = () =>
          reject(Error("Close other Web K tabs and reload."));
      });
  await Promise.all((await caches.keys()).map((name) => caches.delete(name)));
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
    button.onclick = async () => {
      await fetch("/local/close", {
        method: "POST",
        headers: { "X-Archive": "1" },
      });
      location.replace("/");
    };
    field.after(button);
    clearInterval(timer);
  }, 500);
  setInterval(async () => {
    const status = await fetch("/local/self").catch(() => null);
    if (status && !status.ok) location.replace("/");
  }, 30000);
  document.head.append(style);
}
start().catch((err) => {
  document.body.innerText = String(err);
});
