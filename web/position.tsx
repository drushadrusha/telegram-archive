import { profile } from "./api";
import { useLayoutEffect, useRef, useState } from "react";
import { ChevronDown } from "lucide-react";

type Bookmark = { id: number; offset: number };

// Store a stable message ID, not the scrollTop of a moving virtual window.
export function usePosition(key: string, restore: boolean) {
  if (profile !== "main") key = profile + ":" + key;
  const container = useRef<HTMLElement | null>(null);
  const [saved] = useState<Bookmark | undefined>(() => {
    if (!restore) return;
    try {
      const b = JSON.parse(sessionStorage.getItem(key) || "null");
      if (Number.isSafeInteger(b?.id) && b.id > 0 && Number.isFinite(b.offset))
        return b;
    } catch {}
  });
  useLayoutEffect(() => {
    let last: Bookmark | null | undefined;
    function measure() {
      const el = container.current;
      if (!el?.clientHeight) return;
      const top = el.getBoundingClientRect().top;
      const rows = el.querySelectorAll<HTMLElement>("[data-message]");
      if (!rows.length) return;
      try {
        if (
          el.scrollHeight - el.clientHeight - el.scrollTop < 3 &&
          el.querySelector(".lastRow")
        ) {
          last = null;
          return;
        }
        for (const row of rows) {
          const rect = row.getBoundingClientRect();
          if (rect.bottom > top && rect.top < top + el.clientHeight) {
            last = { id: Number(row.dataset.message), offset: top - rect.top };
            break;
          }
        }
      } catch {}
    }
    function save() {
      try {
        if (last === null) sessionStorage.removeItem(key);
        else if (last) sessionStorage.setItem(key, JSON.stringify(last));
      } catch {}
    }
    function leaving() {
      measure();
      save();
    }
    // Capture before mobile navigation changes the width of the outgoing thread.
    function outside(event: Event) {
      if (!container.current?.contains(event.target as Node)) measure();
    }
    function settled(e: Event) {
      if (e.target === container.current) measure();
    }
    window.addEventListener("scrollend", settled, true);
    window.addEventListener("pointerdown", outside, true);
    window.addEventListener("keydown", measure, true);
    window.addEventListener("pagehide", leaving);
    return () => {
      if (last === undefined) measure();
      save();
      window.removeEventListener("scrollend", settled, true);
      window.removeEventListener("pagehide", leaving);
      window.removeEventListener("keydown", measure, true);
      window.removeEventListener("pointerdown", outside, true);
    };
  }, [key]);
  return { saved, container };
}
export function ToBottom({ go }: { go: () => void }) {
  return (
    <button
      className="latest"
      onClick={go}
      aria-label="Jump to latest messages"
      title="Jump to latest messages"
    >
      <ChevronDown />
    </button>
  );
}
