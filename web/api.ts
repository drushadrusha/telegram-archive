export type Chat = {
  alias?: string;
  id: string;
  title: string;
  kind: string;
  count?: number;
  date?: number;
  last?: string;
  folder?: number;
  archived?: number;
  avatar?: string;
  photo?: string;
  thumb?: string;
  snippet?: string;
  rank?: number;
  backup?: string;
};
export type Asset = {
  Skipped?: boolean;
  Key: string;
  Name: string;
  Mime: string;
  Kind: string;
  Size: number;
  Wave?: string;
  Width?: number;
  Height?: number;
  Speech?: { state: string; text?: string };
};
export type Entity = {
  start: number;
  end: number;
  type: string;
  url?: string;
  emoji?: string;
  mime?: string;
};
export type Geo = {
  Lat: number;
  Long: number;
  Live?: boolean;
  Title?: string;
  Address?: string;
};
export type Msg = {
  parts?: Msg[];
  Location?: Geo;
  Thumbnail?: string;
  ID: number;
  Chat: string;
  Date: number;
  Out: boolean;
  Text: string;
  Reply: number;
  Topic: number;
  Info: string;
  Service: string;
  Album: string;
  Reactions: string[];
  Assets: Asset[];
  Entities: Entity[];
  Sender: string;
  Author: string;
  Forward: string;
  Edited: number;
  Unavailable: boolean;
  Spoiler: boolean;
};
export type Row = {
  layout?: Record<string, Pick<Asset, "Width" | "Height" | "Speech">>;
  transcript?: string;
  body: string;
  cursor: number;
};
export type Group = {
  savedCount?: number;
  originalCount?: number;
  kind: string;
  size: number;
  count: number;
  saved: number;
  unknown: number;
};
export type Stats = {
  excluded?: number;
  excludedBytes?: number;
  id?: string;
  unsupported: number;
  groups: Group[];
  count: number;
  first: number;
  last: number;
  total: number;
  metadata: number;
  saved: number;
  required: number;
  free: number;
  title: string;
  chats: Stats[];
  linked: Chat[];
};
export type Job = {
  approval: number;
  id: number;
  state: string;
  phase: string;
  progress: number;
  issue: string;
  estimate: string;
  selected: string;
  created: number;
};
export type Status = {
  pace: number;
  revision: number;
  state: string;
  qr: string;
  error: string;
  wait: number;
  job: Job[];
};
const selected = sessionStorage.getItem("profile") || "";
export const profile = /^[a-f0-9]{24}$/.test(selected) ? selected : "main";
export const base =
  profile === "main" ? "/api/" : "/api/profile/" + profile + "/";
export function warn(e: unknown) {
  window.dispatchEvent(
    new CustomEvent("notice", {
      detail: String(e instanceof Error ? e.message : e),
    }),
  );
}
const MAUTH_KEY = "archive_mauth";
const initialParams = new URLSearchParams(location.search);
const urlMauth = initialParams.get("mauth");
if (urlMauth) {
  sessionStorage.setItem(MAUTH_KEY, urlMauth);
  initialParams.delete("mauth");
  const cleanSearch = initialParams.toString();
  history.replaceState(
    null,
    "",
    location.pathname + (cleanSearch ? "?" + cleanSearch : "") + location.hash,
  );
}
export function setMiniAppAuthToken(tok: string) {
  if (tok) sessionStorage.setItem(MAUTH_KEY, tok);
  else sessionStorage.removeItem(MAUTH_KEY);
}
export function miniAppAuthHeaders(): Record<string, string> {
  const tok = sessionStorage.getItem(MAUTH_KEY);
  return tok ? { "X-Archive-MAuth": tok } : {};
}
export async function apiResponse(
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<Response> {
  const authHeaders = miniAppAuthHeaders();
  const r = await fetch(
    (path.startsWith("auth/") ||
    path === "accounts" ||
    path === "settings/app" ||
    path === "settings/tiles" ||
    path === "tiles" ||
    path.startsWith("tiles?") ||
    path.startsWith("mtproto/")
      ? "/api/"
      : base) + path,
    body === undefined
      ? { signal, credentials: "same-origin", headers: authHeaders }
      : {
          method: "POST",
          credentials: "same-origin",
          headers: {
            "Content-Type": "application/json",
            "X-Archive": "1",
            ...authHeaders,
          },
          body: JSON.stringify(body),
        },
  );
  if (!r.ok) {
    if (r.status === 401) window.dispatchEvent(new Event("locked"));
    throw Error((await r.text()).trim());
  }
  return r;
}

export async function api<T = unknown>(
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const r = await apiResponse(path, body, signal);
  return r.json();
}
export const bytes = (n: number) => {
  const i = Math.max(0, Math.min(4, Math.floor(Math.log2(n || 1) / 10)));
  return (
    (n / 1024 ** i).toLocaleString("en", { maximumFractionDigits: i ? 2 : 0 }) +
    " " +
    ["B", "KiB", "MiB", "GiB", "TiB"][i]
  );
};
const dayFormatter = new Intl.DateTimeFormat("en", {
  month: "short",
  day: "numeric",
  year: "numeric",
});
const timeFormatter = new Intl.DateTimeFormat("en-GB", {
  hour: "2-digit",
  minute: "2-digit",
});
export const day = (n: number) => dayFormatter.format(n * 1000);
export const time = (n: number) => timeFormatter.format(n * 1000);
export const preview = (m: Msg) =>
  m.Service
    ? [m.Author, m.Service].filter(Boolean).join(" ")
    : m.Text || m.Info || m.Assets?.[0]?.Kind || "Message";
export const color = (s: string) =>
  ["#e87259", "#9d72df", "#50b277", "#ef9950", "#439bd8", "#d9679f"][
    Array.from(s).reduce((n, c) => n + c.charCodeAt(0), 0) % 6
  ];
