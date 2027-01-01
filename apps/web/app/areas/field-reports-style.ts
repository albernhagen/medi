// How the field reports are drawn on the base map (MEDI-813), as plain data for MapLibre: a diamond for each,
// open, or dark when it noted cracking or collapsing, and larger numbered diamonds for a grouped answer. No
// React, no map library and no network. base-map.ts adds the layers when they are first needed, under the
// avalanches.
import { countText, type GroupCircle } from "./avalanche-layer";
import { isUnstable, type MapFieldReport } from "./field-reports";
import { rgba, type MapColours, type StyleLayer } from "./map-style";

export const REPORTS_SOURCE = "medi-field-reports";
export const REPORT_GROUPS_SOURCE = "medi-field-report-groups";
export const REPORT_LAYER = {
  points: "medi-field-reports",
  groups: "medi-field-report-groups",
} as const;
export const REPORT_IMAGE = {
  open: "medi-field-report",
  dark: "medi-field-report-unstable",
  openGroup: "medi-field-report-group",
  darkGroup: "medi-field-report-group-unstable",
} as const;

/** What is drawn: reports one by one, or groups of them. */
export interface ReportMarks {
  reports: readonly MapFieldReport[];
  circles: readonly GroupCircle[];
}

/** From a diamond's middle to its corners, in pixels. A group's fits five characters, such as "1,204". */
const HALF = { open: 14, dark: 16, group: 34 } as const;
/** The bands from the outside in, in pixels: a dark edge and a light band, as an avalanche's ring, then the outline. */
const BANDS = { edge: 1.5, light: 3, outline: 2 } as const;
/** Drawn at twice the size for sharp screens. */
const SCALE = 2;
/** How much larger the one whose card is open is drawn. */
const CHOSEN_SCALE = 1.35;

/** A diamond as raw pixels, with soft edges. The light and dark bands show it on any colour of snow. */
function diamond({ pin: ink, halo: ground }: MapColours, half: number, core: string) {
  const size = 2 * half * SCALE;
  const data = new Uint8Array(size * size * 4);
  // How far each colour reaches from the middle along an axis: a band is thicker there by the square root of 2.
  let reach = half;
  const layers = [ink, ground, ink, core].map((colour, i) => {
    const layer = { colour: rgba(colour), reach };
    reach -= ([BANDS.edge, BANDS.light, BANDS.outline][i] ?? 0) * Math.SQRT2;
    return layer;
  });
  for (let i = 0; i < size * size; i++) {
    const from = (n: number) => Math.abs((n + 0.5) / SCALE - half);
    const away = from(i % size) + from(Math.floor(i / size));
    const covers = (to: number) =>
      Math.max(0, Math.min(1, ((to - away) / Math.SQRT2) * SCALE + 0.5));
    const [edge, ...inner] = layers;
    let colour = edge!.colour;
    for (const { colour: next, reach: to } of inner) {
      const share = covers(to);
      colour = colour.map((n, c) => n + (next[c]! - n) * share);
    }
    data.set([...colour.slice(0, 3), 255 * covers(edge!.reach)].map(Math.round), i * 4);
  }
  return { image: { width: size, height: size, data }, pixelRatio: SCALE };
}

/** The four pictures, by the id the layers ask for them with. */
export const reportImages = (colours: MapColours) =>
  [
    { id: REPORT_IMAGE.open, ...diamond(colours, HALF.open, colours.halo) },
    { id: REPORT_IMAGE.dark, ...diamond(colours, HALF.dark, colours.pin) },
    { id: REPORT_IMAGE.openGroup, ...diamond(colours, HALF.group, colours.halo) },
    { id: REPORT_IMAGE.darkGroup, ...diamond(colours, HALF.group, colours.pin) },
  ] as const;

/** A group's size as a share of its picture, wide enough for its number. */
export const groupScale = (count: number): number =>
  Math.min(1, (14 + 4 * countText(count).length) / HALF.group);

const point = ({ latitude, longitude }: { latitude: number; longitude: number }) => ({
  type: "Point" as const,
  coordinates: [longitude, latitude],
});

export function reportsGeoJson({ reports }: ReportMarks, chosen: string | null) {
  return {
    type: "FeatureCollection" as const,
    features: reports.map((report) => ({
      type: "Feature" as const,
      properties: { id: report.id, unstable: isUnstable(report), chosen: report.id === chosen },
      geometry: point(report),
    })),
  };
}

export function reportGroupsGeoJson({ circles }: ReportMarks) {
  return {
    type: "FeatureCollection" as const,
    features: circles.map((group) => ({
      type: "Feature" as const,
      properties: {
        id: group.id,
        count: countText(group.count),
        scale: groupScale(group.count),
        unstable: (group.unstable ?? 0) > 0,
      },
      geometry: point(group),
    })),
  };
}

const byUnstable = (dark: unknown, open: unknown) => ["case", ["get", "unstable"], dark, open];

/** The layers, bottom to top. None gives way to another mark, and a dark diamond is over an open one. */
export function reportLayers(colours: MapColours, font: unknown): StyleLayer[] {
  const always = { "icon-allow-overlap": true, "icon-ignore-placement": true };
  return [
    {
      id: REPORT_LAYER.points,
      type: "symbol",
      source: REPORTS_SOURCE,
      layout: {
        ...always,
        "icon-image": byUnstable(REPORT_IMAGE.dark, REPORT_IMAGE.open),
        "icon-size": ["case", ["get", "chosen"], CHOSEN_SCALE, 1],
        "symbol-sort-key": ["case", ["get", "chosen"], 2, ["get", "unstable"], 1, 0],
      },
    },
    {
      id: REPORT_LAYER.groups,
      type: "symbol",
      source: REPORT_GROUPS_SOURCE,
      layout: {
        ...always,
        "icon-image": byUnstable(REPORT_IMAGE.darkGroup, REPORT_IMAGE.openGroup),
        "icon-size": ["get", "scale"],
        "text-field": ["get", "count"],
        "text-font": font,
        "text-size": 14,
        "text-allow-overlap": true,
        "text-ignore-placement": true,
      },
      paint: { "text-color": byUnstable(colours.halo, colours.pin) },
    },
  ];
}
