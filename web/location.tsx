import React, { useState, useRef, useEffect, lazy, Suspense } from "react";
import { MapPin, Plus, Minus, ExternalLink } from "lucide-react";
import type { Geo, Msg } from "./api";
const Overview = lazy(() => import("./overview"));

function Tiles({ point, fail }: { point: Geo; fail: () => void }) {
  const [zoom, set] = useState(15);
  const holder = useRef<HTMLDivElement>(null);
  const [width, resize] = useState(0);
  useEffect(() => {
    const observer = new ResizeObserver(([entry]) =>
      resize(entry.contentRect.width),
    );
    observer.observe(holder.current!);
    return () => observer.disconnect();
  }, []);
  const count = 2 ** zoom;
  const x = ((point.Long + 180) / 360) * count;
  const y =
    ((1 - Math.asinh(Math.tan((point.Lat * Math.PI) / 180)) / Math.PI) / 2) *
    count;
  const tiles = [];
  // Only request tiles intersecting this visible map, with horizontal world wrapping.
  for (
    let i = Math.floor(x - width / 512);
    width && i < Math.ceil(x + width / 512);
    i++
  ) {
    for (
      let j = Math.max(0, Math.floor(y - 90 / 256));
      j < Math.min(count, Math.ceil(y + 90 / 256));
      j++
    ) {
      const url =
        "https://tile.openstreetmap.org/" +
        zoom +
        "/" +
        ((i + count) % count) +
        "/" +
        j +
        ".png";
      tiles.push(
        <img
          key={url}
          src={url}
          alt=""
          width={256}
          height={256}
          onError={fail}
          style={{
            left: Math.round(width / 2 + (i - x) * 256),
            top: Math.round(90 + (j - y) * 256),
          }}
        />,
      );
    }
  }
  return (
    <div className="streetTiles" ref={holder}>
      {tiles}
      <div className="mapZoom">
        <button
          aria-label="Zoom in"
          disabled={zoom === 18}
          onClick={() => set(zoom + 1)}
        >
          <Plus />
        </button>
        <button
          aria-label="Zoom out"
          disabled={zoom === 3}
          onClick={() => set(zoom - 1)}
        >
          <Minus />
        </button>
      </div>
      <a
        className="osmCredit"
        href="https://www.openstreetmap.org/copyright"
        target="_blank"
        rel="noopener noreferrer"
      >
        © OpenStreetMap contributors
      </a>
    </div>
  );
}

function MapCard({ point }: { point: Geo }) {
  const frame = useRef<HTMLDivElement>(null);
  const [failed, fail] = useState(false);
  const [visible, show] = useState(false);
  useEffect(() => {
    const observer = new IntersectionObserver(([entry]) => {
      if (entry.isIntersecting) {
        show(true);
        observer.disconnect();
      }
    });
    observer.observe(frame.current!);
    return () => observer.disconnect();
  }, []);
  const lat = point.Lat,
    lon = point.Long;
  const polar = Math.abs(lat) > 85.05112878;
  const online = !failed && !polar;
  const url =
    "https://www.openstreetmap.org/?mlat=" +
    lat +
    "&mlon=" +
    lon +
    "#map=16/" +
    lat +
    "/" +
    lon;
  return (
    <div className="location">
      <div className="mapFrame" ref={frame}>
        {visible &&
          (online ? (
            <Tiles point={point} fail={() => fail(true)} />
          ) : (
            <Suspense fallback={null}>
              <Overview point={point} />
            </Suspense>
          ))}
        <MapPin
          className="mapPin"
          fill="#ed4549"
          color="white"
          aria-hidden="true"
        />
        {!online && !polar && (
          <button
            className="loadMap"
            title="Request street tiles for this area from OpenStreetMap"
            onClick={() => {
              fail(false);
            }}
          >
            Map unavailable · Retry
          </button>
        )}
      </div>
      <a
        className="locationLink"
        href={url}
        target="_blank"
        rel="noopener noreferrer"
      >
        <span>
          {point.Title ||
            (point.Live ? "Live location · Snapshot" : "Location")}
          {point.Address && <small>{point.Address}</small>}
          <small>
            {lat.toFixed(6)}, {lon.toFixed(6)}
          </small>
        </span>
        <ExternalLink />
      </a>
    </div>
  );
}
export function LocationInfo({ m }: { m: Msg }) {
  const match = /^Location · (-?[\d.]+), (-?[\d.]+)$/.exec(m.Info);
  const point =
    m.Location ||
    (match ? { Lat: Number(match[1]), Long: Number(match[2]) } : undefined);
  if (point && Math.abs(point.Lat) <= 90 && Math.abs(point.Long) <= 180)
    return <MapCard point={point} />;
  return m.Info ? <div className="quote">{m.Info}</div> : null;
}
