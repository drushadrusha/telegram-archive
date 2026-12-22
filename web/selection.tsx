import { Loading } from "./loading";
import React, { createContext, useContext, useState, useEffect } from "react";
import { bytes, profile, type Group, type Stats } from "./api";
export type Choice = { kind: string; size: number; chats: string[] };
type Selection = { kinds: string[]; exceptions: Record<string, Choice> };
type Update = React.Dispatch<React.SetStateAction<Selection>>;
const empty: Selection = { kinds: [], exceptions: {} };
export const SelectionContext = createContext<{
  selection: Selection;
  update: Update;
} | null>(null);
export type Payload = { excludedKinds: string[]; toggleKeys: string[] };

export function included(selection: Selection, kind: string, key: string) {
  return (
    selection.kinds.includes(kind) === Object.hasOwn(selection.exceptions, key)
  );
}
export function toggleFile(update: Update, key: string, file: Choice) {
  update((prev) => {
    const exceptions = { ...prev.exceptions };
    if (Object.hasOwn(exceptions, key)) delete exceptions[key];
    else exceptions[key] = file;
    return { ...prev, exceptions };
  });
}

export function selectedStats(v: Stats, s: Selection): Stats {
  const deltas = new Map<
    string,
    { count: number; size: number; unknown: number }
  >();
  for (const f of Object.values(s.exceptions)) {
    if (v.id && !f.chats.includes(v.id)) continue;
    const d = deltas.get(f.kind) ?? { count: 0, size: 0, unknown: 0 };
    d.count++;
    d.size += f.size;
    if (!f.size) d.unknown++;
    deltas.set(f.kind, d);
  }
  let excluded = 0,
    excludedBytes = 0;
  const groups = v.groups.map((g) => {
    const d = deltas.get(g.kind) ?? { count: 0, size: 0, unknown: 0 };
    const off = s.kinds.includes(g.kind);
    const count = off ? (g.savedCount || 0) + d.count : g.count - d.count;
    const size = off ? (g.saved || 0) + d.size : g.size - d.size;
    const unknown = off ? d.unknown : (g.unknown || 0) - d.unknown;
    excluded += g.count - count;
    excludedBytes += g.size - size;
    return { ...g, count, size, unknown, originalCount: g.count };
  });
  return {
    ...v,
    groups,
    excluded,
    excludedBytes,
    total: v.total - excludedBytes,
    required: v.required - excludedBytes,
    chats: v.chats?.map((c) => selectedStats(c, s)),
  };
}

export function CategoryChoice({ group: g }: { group: Group }) {
  const ctx = useContext(SelectionContext);
  if (!ctx) return null;
  const { selection, update } = ctx;
  const total = (g.originalCount ?? g.count) - (g.savedCount || 0),
    checked = g.count - (g.savedCount || 0);
  return (
    <input
      type="checkbox"
      className="mediaCheck"
      aria-label={"Include " + g.kind}
      disabled={!total}
      checked={checked === total}
      ref={(el) => {
        if (el) el.indeterminate = checked > 0 && checked < total;
      }}
      onClick={(e) => e.stopPropagation()}
      onChange={(e) => {
        const on = e.target.checked;
        update({
          ...selection,
          kinds: on
            ? selection.kinds.filter((k) => k !== g.kind)
            : [...new Set([...selection.kinds, g.kind])],
          exceptions: Object.fromEntries(
            Object.entries(selection.exceptions).filter(
              ([, file]) => file.kind !== g.kind,
            ),
          ),
        });
      }}
    />
  );
}

export function Review({
  job,
  original,
  children,
  start,
}: {
  job: number;
  original: Stats;
  children: (stats: Stats) => React.ReactNode;
  start: (data: Payload) => Promise<unknown>;
}) {
  const storage = "backup-choice:" + profile;
  const [selection, update] = useState<Selection>(() => {
    try {
      const stored = JSON.parse(sessionStorage.getItem(storage) || "null");
      if (stored?.job === job) return stored.selection;
    } catch {}
    return empty;
  });
  const [busy, wait] = useState(false);
  useEffect(() => {
    try {
      sessionStorage.setItem(storage, JSON.stringify({ job, selection }));
    } catch {}
  }, [storage, selection, job]);
  const stats = selectedStats(original, selection);
  const payload = {
    excludedKinds: selection.kinds,
    toggleKeys: Object.keys(selection.exceptions),
  };
  return (
    <SelectionContext.Provider value={{ selection, update }}>
      <fieldset className="mediaOptions" disabled={busy}>
        <small>
          Choose media for this backup. Shared files are selected across all
          chats. Archived files stay on disk.
        </small>
        {children(stats)}
        <div className="reviewTotal">
          <div aria-live="polite">
            {stats.excluded ? (
              <>
                <small>
                  {stats.excluded.toLocaleString("en")} excluded ·{" "}
                  {bytes(stats.excludedBytes || 0)}
                </small>
                <button onClick={() => update(empty)}>Reset</button>
              </>
            ) : (
              <small>All media included</small>
            )}
          </div>
          <button
            className="primary"
            onClick={async () => {
              wait(true);
              try {
                await start(payload);
              } finally {
                wait(false);
              }
            }}
          >
            {busy ? (
              <Loading>Starting backup…</Loading>
            ) : (
              <>Start Backup · {bytes(stats.required)}</>
            )}
          </button>
        </div>
      </fieldset>
    </SelectionContext.Provider>
  );
}
