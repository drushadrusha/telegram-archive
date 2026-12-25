import { api } from "./api";

export type TilePreset = {
  id: string;
  name: string;
  subtitle: string;
  template: string;
  subdomains?: string[];
  maxZoom: number;
  attribution: string;
  attributionUrl: string;
};

export type TileConfig = {
  provider: string;
  template: string;
  subdomains?: string[];
  maxZoom: number;
  attribution: string;
  attributionUrl: string;
};

export const DEFAULT_TILE_PRESETS: TilePreset[] = [
  {
    id: "tileservers",
    name: "TileServers.com",
    subtitle: "tileservers.com · Default",
    template: "https://tileservers.com/hot/{z}/{x}/{y}.png",
    maxZoom: 18,
    attribution: "TileServers · © OpenStreetMap contributors",
    attributionUrl: "https://tileservers.com/",
  },
  {
    id: "osm",
    name: "OpenStreetMap",
    subtitle: "tile.openstreetmap.org · Standard",
    template: "https://tile.openstreetmap.org/{z}/{x}/{y}.png",
    maxZoom: 18,
    attribution: "© OpenStreetMap contributors",
    attributionUrl: "https://www.openstreetmap.org/copyright",
  },
  {
    id: "carto-voyager",
    name: "CARTO Voyager",
    subtitle: "basemaps.cartocdn.com · Color",
    template:
      "https://{s}.basemaps.cartocdn.com/rastertiles/voyager/{z}/{x}/{y}.png",
    subdomains: ["a", "b", "c", "d"],
    maxZoom: 18,
    attribution: "© OpenStreetMap contributors · © CARTO",
    attributionUrl: "https://carto.com/attributions",
  },
  {
    id: "carto-positron",
    name: "CARTO Positron",
    subtitle: "basemaps.cartocdn.com · Light",
    template: "https://{s}.basemaps.cartocdn.com/light_all/{z}/{x}/{y}.png",
    subdomains: ["a", "b", "c", "d"],
    maxZoom: 18,
    attribution: "© OpenStreetMap contributors · © CARTO",
    attributionUrl: "https://carto.com/attributions",
  },
  {
    id: "carto-dark",
    name: "CARTO Dark Matter",
    subtitle: "basemaps.cartocdn.com · Dark",
    template: "https://{s}.basemaps.cartocdn.com/dark_all/{z}/{x}/{y}.png",
    subdomains: ["a", "b", "c", "d"],
    maxZoom: 18,
    attribution: "© OpenStreetMap contributors · © CARTO",
    attributionUrl: "https://carto.com/attributions",
  },
  {
    id: "opentopomap",
    name: "OpenTopoMap",
    subtitle: "tile.opentopomap.org · Topographic",
    template: "https://{s}.tile.opentopomap.org/{z}/{x}/{y}.png",
    subdomains: ["a", "b", "c"],
    maxZoom: 17,
    attribution: "© OpenStreetMap contributors · © OpenTopoMap",
    attributionUrl: "https://opentopomap.org/about",
  },
  {
    id: "osm-hot",
    name: "Humanitarian OSM",
    subtitle: "tile.openstreetmap.fr/hot",
    template: "https://{s}.tile.openstreetmap.fr/hot/{z}/{x}/{y}.png",
    subdomains: ["a", "b", "c"],
    maxZoom: 18,
    attribution: "© OpenStreetMap contributors · HOT",
    attributionUrl: "https://www.openstreetmap.org/copyright",
  },
  {
    id: "esri-world-imagery",
    name: "Esri World Imagery",
    subtitle: "server.arcgisonline.com · Satellite",
    template:
      "https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}",
    maxZoom: 18,
    attribution: "© Esri, Maxar, Earthstar Geographics",
    attributionUrl: "https://www.esri.com",
  },
];

export const DEFAULT_TILE_CONFIG: TileConfig = {
  provider: "tileservers",
  template: "https://tileservers.com/hot/{z}/{x}/{y}.png",
  maxZoom: 18,
  attribution: "TileServers · © OpenStreetMap contributors",
  attributionUrl: "https://tileservers.com/",
};

let cachedConfig: TileConfig | null = null;
let inflightConfig: Promise<TileConfig> | null = null;

function isValidTileConfig(val: unknown): val is TileConfig {
  if (!val || typeof val !== "object") return false;
  const c = val as Partial<TileConfig>;
  return (
    typeof c.template === "string" &&
    c.template.includes("{z}") &&
    c.template.includes("{x}") &&
    c.template.includes("{y}")
  );
}

export function getCachedTileConfig(): TileConfig | null {
  return cachedConfig;
}

export function updateCachedTileConfig(cfg: TileConfig) {
  if (!isValidTileConfig(cfg)) return;
  cachedConfig = cfg;
  inflightConfig = Promise.resolve(cfg);
  window.dispatchEvent(
    new CustomEvent("archive-tiles-changed", { detail: cfg }),
  );
}

export function loadTileConfig(): Promise<TileConfig> {
  if (cachedConfig) return Promise.resolve(cachedConfig);
  if (inflightConfig) return inflightConfig;
  inflightConfig = api<TileConfig>("settings/tiles")
    .then((res) => {
      const cfg = isValidTileConfig(res) ? res : DEFAULT_TILE_CONFIG;
      cachedConfig = cfg;
      return cfg;
    })
    .catch(() => {
      cachedConfig = DEFAULT_TILE_CONFIG;
      return DEFAULT_TILE_CONFIG;
    });
  return inflightConfig;
}

export function resolveTileUrl(
  cfg: TileConfig,
  z: number,
  x: number,
  y: number,
): string {
  const subs = cfg.subdomains && cfg.subdomains.length > 0 ? cfg.subdomains : ["a"];
  const sub = subs[((x + y) % subs.length + subs.length) % subs.length];
  return cfg.template
    .replaceAll("{z}", String(z))
    .replaceAll("{x}", String(x))
    .replaceAll("{y}", String(y))
    .replaceAll("{s}", sub)
    .replaceAll("{r}", "");
}

export function tileProxyUrl(z: number, x: number, y: number): string {
  return `/api/tiles?z=${z}&x=${x}&y=${y}`;
}
