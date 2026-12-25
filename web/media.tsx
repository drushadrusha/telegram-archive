import { emojiText } from "./emoji";
import { base } from "./api";
import { createPortal } from "react-dom";
import React, { useState, useEffect, useRef } from "react";
import {
  Download,
  FileText,
  X,
  Play,
  Pause,
  Captions,
  Volume2,
} from "lucide-react";
import { gunzipSync, strFromU8 } from "fflate";
import { type Msg, type Asset, bytes, api, warn } from "./api";
export function Animated({ src, once = false }: { src: string; once?: boolean }) {
  const ref = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    let dead = false,
      stop: () => void = () => {};
    Promise.all([
      import("lottie-web/build/player/lottie_light"),
      fetch(src).then((r) => r.arrayBuffer()),
    ])
      .then(([{ default: lottie }, data]) => {
        if (dead || !ref.current) return;
        const anim = lottie.loadAnimation({
          container: ref.current,
          renderer: "svg",
          loop: !once,
          autoplay: !once || !matchMedia("(prefers-reduced-motion: reduce)").matches,
          animationData: JSON.parse(
            strFromU8(gunzipSync(new Uint8Array(data))),
          ),
        });
        stop = () => anim.destroy();
      })
      .catch(() => {
        if (!once && ref.current) ref.current.textContent = "Sticker unavailable";
      });
    return () => {
      dead = true;
      stop();
    };
  }, [src, once]);
  return <span ref={ref} className="lottie" />;
}
function Sticker({ src, mime }: { src: string; mime: string }) {
  return mime.includes("tgsticker") || mime.includes("gzip") ? (
    <Animated src={src} />
  ) : mime.includes("video") ? (
    <video src={src} muted loop autoPlay playsInline />
  ) : (
    <img src={src} loading="lazy" alt="Sticker" />
  );
}
export function Rich({ m }: { m: Msg }) {
  const es = m.Entities || [],
    parts = [
      ...new Set([0, m.Text.length, ...es.flatMap((e) => [e.start, e.end])]),
    ].sort((a, b) => a - b);
  return (
    <>
      {parts.slice(1).map((end, i) => {
        const start = parts[i],
          text = m.Text.slice(start, end);
        let el: React.ReactNode = emojiText(text);
        for (const e of es.filter((e) => e.start <= start && e.end >= end)) {
          const t = e.type.toLowerCase();
          if (e.emoji)
            el = (
              <span className="emoji" title={text}>
                <Sticker src={base + "media/" + e.emoji} mime={e.mime || ""} />
              </span>
            );
          else if (t.includes("bold")) el = <b>{el}</b>;
          else if (t.includes("italic")) el = <i>{el}</i>;
          else if (t.includes("underline")) el = <u>{el}</u>;
          else if (t.includes("strike")) el = <s>{el}</s>;
          else if (t.includes("spoiler"))
            el = (
              <span
                className="hidden"
                onClick={(ev) => ev.currentTarget.classList.remove("hidden")}
              >
                {el}
              </span>
            );
          else if (t.includes("code") || t.endsWith("pre"))
            el = <code>{el}</code>;
          else if (t.endsWith("url")) {
            const link = e.url || m.Text.slice(e.start, e.end);
            if (/^https?:\/\//i.test(link))
              el = (
                <a href={link} target="_blank" rel="noopener noreferrer">
                  {el}
                </a>
              );
          }
        }
        return <React.Fragment key={start}>{el}</React.Fragment>;
      })}
    </>
  );
}
type SpeechState = { state: string; text?: string };
function Transcript({
  asset,
  initial,
}: {
  asset: string;
  initial?: SpeechState;
}) {
  const [data, set] = useState<SpeechState>(initial ?? { state: "loading" });
  const [expanded, toggle] = useState(true);
  const [attempt, start] = useState(0);
  useEffect(() => {
    let stale = false,
      timer: number | undefined;
    async function load(queue: boolean) {
      try {
        const next = await api<SpeechState>(
          queue ? "speech" : "speech?key=" + encodeURIComponent(asset),
          queue ? { value: asset } : undefined,
        );
        if (stale) return;
        set(next);
        if (next.state === "queued")
          timer = window.setTimeout(() => load(false), 1600);
      } catch (e) {
        if (!stale) {
          warn(e);
          set({ state: "failed" });
        }
      }
    }
    if (attempt > 0 || initial?.state !== "done") void load(attempt > 0);
    return () => {
      stale = true;
      clearTimeout(timer);
    };
  }, [asset, attempt, initial]);
  if (data.state === "missing") return null;
  if (data.state === "loading")
    return <div className="speechPending" aria-hidden="true" />;
  const done = data.state === "done",
    busy = data.state === "queued";
  return (
    <div className="speech">
      <button
        disabled={busy}
        title="Transcribe locally with Whisper"
        onClick={() => (done ? toggle(!expanded) : start(attempt + 1))}
      >
        <Captions />{" "}
        {done
          ? expanded
            ? "Hide transcript"
            : "Show transcript"
          : busy
            ? "Transcribing…"
            : data.state === "failed"
              ? "No transcript · Retry"
              : "Transcribe"}
      </button>
      {expanded && done && (
        <div className="transcript" dir="auto">
          {data.text}
        </div>
      )}
    </div>
  );
}
function clock(seconds: number) {
  const n = Math.max(0, Math.ceil(seconds) || 0);
  return Math.floor(n / 60) + ":" + String(n % 60).padStart(2, "0");
}
function RoundVideo({ src, onError }: { src: string; onError: () => void }) {
  const ref = useRef<HTMLVideoElement>(null);
  const [playing, play] = useState(false),
    [duration, length] = useState(0),
    [elapsed, time] = useState(0);
  useEffect(() => {
    if (!playing) return;
    let frame = 0;
    function tick() {
      time(ref.current?.currentTime || 0);
      frame = requestAnimationFrame(tick);
    }
    tick();
    return () => cancelAnimationFrame(frame);
  }, [playing]);
  return (
    <button
      className={"videoNote" + (playing ? " playing" : "")}
      onTransitionEnd={(e) => {
        if (playing) e.currentTarget.scrollIntoView({ block: "nearest" });
      }}
      aria-label={playing ? "Pause video message" : "Play video message"}
      onClick={() => {
        const v = ref.current!;
        if (v.paused) void v.play().catch(() => warn("Unable to play video"));
        else v.pause();
      }}
      onKeyDown={(e) => {
        const v = ref.current!;
        if (e.key === "ArrowRight" || e.key === "ArrowLeft") {
          e.preventDefault();
          v.currentTime = Math.max(
            0,
            v.currentTime + (e.key === "ArrowRight" ? 5 : -5),
          );
          time(v.currentTime);
        }
      }}
    >
      <video
        src={src}
        playsInline
        ref={ref}
        preload="metadata"
        onLoadedMetadata={(e) => length(e.currentTarget.duration)}
        onPlay={() => play(true)}
        onPause={() => play(false)}
        onEnded={() => time(0)}
        onError={onError}
      />
      <svg className="ring" viewBox="0 0 100 100" aria-hidden="true">
        <circle
          cx="50"
          cy="50"
          r="48.5"
          fill="none"
          stroke="white"
          strokeOpacity=".4"
        />
        <circle
          cx="50"
          cy="50"
          r="48.5"
          fill="none"
          stroke="white"
          strokeWidth="1.6"
          strokeLinecap="round"
          pathLength="1"
          strokeDasharray="1"
          strokeDashoffset={1 - (duration ? elapsed / duration : 0)}
        />
      </svg>
      <span>
        {playing ? <Volume2 /> : <Play fill="currentColor" />}
        {clock(duration - elapsed)}
      </span>
    </button>
  );
}

function Voice({ a, src }: { a: Asset; src: string }) {
  const ref = useRef<HTMLAudioElement>(null),
    [playing, set] = useState(false),
    [pct, seek] = useState(0);
  const [duration, length] = useState(0);
  const data = atob(a.Wave || "");
  return (
    <div className="line voice">
      <audio
        ref={ref}
        src={src}
        preload="metadata"
        onLoadedMetadata={(e) => length(e.currentTarget.duration)}
        onPlay={() => set(true)}
        onPause={() => set(false)}
        onTimeUpdate={(e) =>
          seek(e.currentTarget.currentTime / e.currentTarget.duration)
        }
      />
      <button
        className="round"
        aria-label="Play or pause voice message"
        onClick={() => {
          const v = ref.current!;
          if (v.paused)
            void v.play().catch(() => warn("Unable to play voice message"));
          else v.pause();
        }}
      >
        {playing ? <Pause /> : <Play />}
      </button>
      <div className="waveArea">
        <div
          className="wave"
          onClick={(e) => {
            const p = ref.current!;
            if (isFinite(p.duration))
              p.currentTime =
                (p.duration * e.nativeEvent.offsetX) /
                e.currentTarget.clientWidth;
          }}
        >
          {Array.from({ length: 48 }, (_, i) => {
            const pos = Math.floor((i * data.length * 8) / 5 / 48) * 5,
              n = pos >> 3,
              v =
                ((data.charCodeAt(n) | (data.charCodeAt(n + 1) << 8)) >>
                  (pos % 8)) &
                31;
            return (
              <i
                key={i}
                style={{ height: 4 + v, opacity: i / 48 < pct ? 1 : 0.4 }}
              />
            );
          })}
        </div>
        <small>{clock(Math.round(duration * (1 - pct)))}</small>
      </div>
    </div>
  );
}
export function Media({ a }: { a: Asset }) {
  const [open, set] = useState(false),
    [convert, convertTo] = useState(false),
    [failed, fail] = useState(false);
  const src = base + "media/" + a.Key,
    link = src + "?download=" + encodeURIComponent(a.Name),
    video = a.Mime.startsWith("video/"),
    image = a.Mime.startsWith("image/") && !a.Mime.includes("svg");
  const aspectRatio =
    a.Width && a.Height && a.Width > 0 && a.Height > 0
      ? a.Width + " / " + a.Height
      : "4 / 3";
  const player = (big: boolean) => (
    <video
      src={src + (convert ? "?preview=video" : "")}
      style={big ? undefined : { aspectRatio }}
      controls={big}
      muted={!big}
      playsInline
      autoPlay={big || a.Kind === "GIFs"}
      loop={a.Kind === "GIFs"}
      preload="metadata"
      onError={() => (convert ? fail(true) : convertTo(true))}
    />
  );
  useEffect(() => {
    if (!open) return;
    const close = (e: KeyboardEvent) => {
      if (e.key === "Escape") set(false);
    };
    window.addEventListener("keydown", close);
    return () => window.removeEventListener("keydown", close);
  }, [open]);
  if (a.Skipped)
    return (
      <small className="excludedFile">
        {emojiText(a.Name || a.Kind)} · Not included in backup
      </small>
    );
  return (
    <div
      className={"attachment " + (a.Kind === "Video messages" ? "circle" : "")}
    >
      {failed ? (
        <small>Preview unavailable</small>
      ) : ["Stickers", "Emoji"].includes(a.Kind) ? (
        <div className="sticker">
          <Sticker src={src} mime={a.Mime} />
        </div>
      ) : a.Kind === "Voice" ? (
        <Voice a={a} src={src} />
      ) : a.Kind === "Video messages" ? (
        <RoundVideo
          src={src + (convert ? "?preview=video" : "")}
          onError={() => (convert ? fail(true) : convertTo(true))}
        />
      ) : video || image ? (
        <button className="visual" onClick={() => set(true)}>
          {video ? (
            player(false)
          ) : (
            <img
              style={{ aspectRatio }}
              decoding="async"
              loading="lazy"
              alt={a.Name}
              src={
                a.Size > 1e6 && a.Kind !== "GIFs" ? src + "?preview=image" : src
              }
              onError={(e) => {
                if (e.currentTarget.src.includes("?"))
                  e.currentTarget.src = src;
                else fail(true);
              }}
            />
          )}
          {video && <Play className="play" />}
        </button>
      ) : a.Mime.startsWith("audio/") ? (
        <audio controls src={src} preload="none" />
      ) : (
        <a className="line" href={link}>
          <FileText />
          <span>
            {a.Name}
            <small>{bytes(a.Size)}</small>
          </span>
        </a>
      )}
      {["Voice", "Music", "Video messages", "Videos"].includes(a.Kind) && (
        <Transcript key={a.Key} asset={a.Key} initial={a.Speech} />
      )}
      <a aria-label="Download original" className="save" href={link}>
        <Download size={16} />
      </a>
      {open &&
        createPortal(
          <div className="overlay" onClick={() => set(false)}>
            <button className="close" aria-label="Close">
              <X />
            </button>
            <div onClick={(e) => e.stopPropagation()}>
              {video ? player(true) : <img alt={a.Name} src={src} />}
              <a className="line" href={link}>
                <Download />
                {a.Name} · {bytes(a.Size)}
              </a>
            </div>
          </div>,
          document.body,
        )}
    </div>
  );
}
