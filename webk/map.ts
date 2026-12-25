export type ArchiveTileConfig = {
  provider: string;
  template: string;
  subdomains?: string[];
  maxZoom: number;
  attribution: string;
  attributionUrl: string;
};

const DEFAULT_TILES: ArchiveTileConfig = {
  provider: "tileservers",
  template: "https://tileservers.com/hot/{z}/{x}/{y}.png",
  maxZoom: 18,
  attribution: "TileServers · © OpenStreetMap contributors",
  attributionUrl: "https://tileservers.com/",
};

function activeTiles(): ArchiveTileConfig {
  const cfg = (globalThis as any).__ARCHIVE_TILES__ as
    | ArchiveTileConfig
    | undefined;
  if (
    cfg &&
    typeof cfg.template === "string" &&
    cfg.template.includes("{z}") &&
    cfg.template.includes("{x}") &&
    cfg.template.includes("{y}")
  ) {
    return cfg;
  }
  return DEFAULT_TILES;
}

function buildTileUrl(
  cfg: ArchiveTileConfig,
  z: number,
  x: number,
  y: number,
): string {
  const subs =
    cfg.subdomains && cfg.subdomains.length > 0 ? cfg.subdomains : ["a"];
  const sub = subs[(((x + y) % subs.length) + subs.length) % subs.length];
  return cfg.template
    .replace(/\{z\}/g, String(z))
    .replace(/\{x\}/g, String(x))
    .replace(/\{y\}/g, String(y))
    .replace(/\{s\}/g, sub)
    .replace(/\{r\}/g, "");
}

export function drawMap(el: HTMLElement, lat: number, lon: number, z: number) {
  const layer = document.createElement("div");
  layer.className = "archive-map";
  layer.style.cssText =
    "position:absolute;inset:0;overflow:hidden;pointer-events:none;background:#dce9da";
  el.prepend(layer);
  const attribution = document.createElement("span");
  attribution.style.cssText =
    "position:absolute;bottom:0;right:0;color:#222;background:#fffd;font:10px system-ui;padding:2px;z-index:1";
  layer.append(attribution);

  let rendered = false;
  const renderTiles = () => {
    if (Math.abs(lat) > 85.05112878) return;
    rendered = true;
    layer.querySelectorAll("img").forEach((node) => node.remove());
    const cfg = activeTiles();
    attribution.textContent =
      lat.toFixed(5) +
      ", " +
      lon.toFixed(5) +
      " · " +
      (cfg.attribution || DEFAULT_TILES.attribution);

    const zoom = Math.max(1, Math.min(z, cfg.maxZoom || 18));
    const n = 2 ** zoom,
      x = ((lon + 180) / 360) * n,
      y =
        ((1 - Math.asinh(Math.tan((lat * Math.PI) / 180)) / Math.PI) / 2) * n;
    const w = el.clientWidth / 512,
      h = el.clientHeight / 512;
    const isCustom = cfg.provider === "custom";
    for (let i = Math.floor(x - w); i <= Math.floor(x + w); i++)
      for (
        let j = Math.max(0, Math.floor(y - h));
        j <= Math.min(n - 1, Math.floor(y + h));
        j++
      ) {
        const tileX = ((i % n) + n) % n;
        const directUrl = buildTileUrl(cfg, zoom, tileX, j);
        const proxyUrl = `/api/tiles?z=${zoom}&x=${tileX}&y=${j}`;
        const forceProxy =
          isCustom &&
          location.protocol === "https:" &&
          directUrl.startsWith("http://");
        const img = new Image();
        img.alt = "";
        img.style.cssText = `position:absolute;max-width:none;width:256px;height:256px;left:calc(50% + ${Math.round((i - x) * 256)}px);top:calc(50% + ${Math.round((j - y) * 256)}px)`;
        let triedProxy = forceProxy;
        img.onerror = () => {
          if (isCustom && !triedProxy) {
            triedProxy = true;
            img.src = proxyUrl;
            return;
          }
          img.remove();
        };
        img.src = forceProxy ? proxyUrl : directUrl;
        layer.prepend(img);
      }
  };

  attribution.textContent =
    lat.toFixed(5) +
    ", " +
    lon.toFixed(5) +
    " · " +
    (activeTiles().attribution || DEFAULT_TILES.attribution);

  const observer = new IntersectionObserver(([entry]) => {
    if (!entry.isIntersecting || Math.abs(lat) > 85.05112878) return;
    observer.disconnect();
    renderTiles();
  });
  observer.observe(el);

  const onTilesChanged = () => {
    if (rendered) {
      renderTiles();
    } else {
      attribution.textContent =
        lat.toFixed(5) +
        ", " +
        lon.toFixed(5) +
        " · " +
        (activeTiles().attribution || DEFAULT_TILES.attribution);
    }
  };
  window.addEventListener("archive-tiles-changed", onTilesChanged);

  return () => {
    observer.disconnect();
    window.removeEventListener("archive-tiles-changed", onTilesChanged);
  };
}
