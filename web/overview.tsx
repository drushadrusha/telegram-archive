import { geoAzimuthalEquidistant, geoPath } from "d3-geo";
import { feature } from "topojson-client";
import type { Topology, GeometryCollection } from "topojson-specification";
import atlas from "world-atlas/countries-110m.json";
import { memo } from "react";
import type { Geo } from "./api";

const world = atlas as unknown as Topology<{
  countries: GeometryCollection<{ name: string }>;
}>;
const countries = feature(world, world.objects.countries);

export default memo(function Overview({ point }: { point: Geo }) {
  const projection = geoAzimuthalEquidistant()
    .rotate([-point.Long, -point.Lat])
    .translate([170, 90])
    .scale(350)
    .clipExtent([
      [0, 0],
      [340, 180],
    ]);
  const draw = geoPath(projection);
  const labels = countries.features.flatMap((country, i) => {
    if (draw.area(country) < 1500) return [];
    const [x, y] = draw.centroid(country);
    if (
      x < 26 ||
      x > 314 ||
      y < 10 ||
      y > 158 ||
      Math.hypot(x - 170, y - 80) < 40
    )
      return [];
    return [
      <text key={i} x={x} y={y}>
        {country.properties?.name}
      </text>,
    ];
  });
  return (
    <svg
      viewBox="0 0 340 180"
      width="100%"
      height="100%"
      aria-hidden="true"
      preserveAspectRatio="xMidYMid slice"
    >
      <path
        d={draw(countries) ?? ""}
        fill="#e6edd7"
        stroke="#b8c4ac"
        strokeWidth=".8"
      />
      <g textAnchor="middle" fontSize="10" fill="#536b5b">
        {labels}
      </g>
    </svg>
  );
});
