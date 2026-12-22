export function drawMap(el: HTMLElement, lat: number, lon: number, z: number) {
  const layer = document.createElement("div");
  layer.className = "archive-map";
  layer.style.cssText =
    "position:absolute;inset:0;overflow:hidden;pointer-events:none;background:#dce9da";
  el.prepend(layer);
  const attribution = document.createElement("span");
  attribution.style.cssText =
    "position:absolute;bottom:0;right:0;color:#222;background:#fffd;font:10px system-ui;padding:2px";
  attribution.textContent =
    lat.toFixed(5) + ", " + lon.toFixed(5) + " · © OpenStreetMap contributors";
  layer.append(attribution);
  const observer = new IntersectionObserver(([entry]) => {
    if (!entry.isIntersecting || Math.abs(lat) > 85.05112878) return;
    observer.disconnect();
    const n = 2 ** z,
      x = ((lon + 180) / 360) * n,
      y = ((1 - Math.asinh(Math.tan((lat * Math.PI) / 180)) / Math.PI) / 2) * n;
    const w = el.clientWidth / 512,
      h = el.clientHeight / 512;
    for (let i = Math.floor(x - w); i <= Math.floor(x + w); i++)
      for (
        let j = Math.max(0, Math.floor(y - h));
        j <= Math.min(n - 1, Math.floor(y + h));
        j++
      ) {
        const img = new Image();
        img.alt = "";
        img.style.cssText = `position:absolute;max-width:none;width:256px;height:256px;left:calc(50% + ${Math.round((i - x) * 256)}px);top:calc(50% + ${Math.round((j - y) * 256)}px)`;
        img.onerror = () => img.remove();
        img.src = `https://tile.openstreetmap.org/${z}/${(i + n) % n}/${j}.png`;
        layer.prepend(img);
      }
  });
  observer.observe(el);
  return () => observer.disconnect();
}
