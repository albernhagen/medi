// How the Avalanches layer is drawn on the base map (MEDI-695), as plain data for MapLibre: one dot
// for each avalanche, sized by destructive size and coloured by trigger, and numbered circles for a
// grouped answer. No React, no map library and no network. base-map.ts adds the layers when they are
// first needed, under the saved areas' pins.
import { countText, type GroupCircle, type MapAvalanche } from "./avalanche-layer";
import type { ReportMarks } from "./field-reports-style";
import type { MapColours, StyleLayer } from "./map-style";

export const AVALANCHES_SOURCE = "medi-avalanches";
export const GROUPS_SOURCE = "medi-avalanche-groups";
export const AVALANCHE_LAYER = {
  points: "medi-avalanches",
  groups: "medi-avalanche-groups",
  counts: "medi-avalanche-counts",
  /** Only on a map with other colours under the dots (AvalancheMarks.ringed). */
  rings: "medi-avalanche-rings",
} as const;

/** A ringed dot's ring, outside the dot's own outline: a light band, then a dark edge, in pixels. */
export const RING = { light: 3, dark: 1.5 } as const;

/** What the layer draws: avalanches one by one, or circles. */
export interface AvalancheMarks {
  avalanches: readonly MapAvalanche[];
  circles: readonly GroupCircle[];
  /** The avalanche or field report whose card is open. */
  chosen: string | null;
  /** The field reports, missing while they aren't shown (MEDI-813). */
  fieldReports?: ReportMarks | undefined;
  /** Each dot gets a ring, so it shows on any colour under it, such as the snow's (MEDI-812). */
  ringed?: boolean;
}

/** The key's four marks (design.md, Avalanches on the Areas map), and the triggers each stands for. */
export const TRIGGER_KEY = [
  { mark: "natural", words: "Natural" },
  { mark: "person", words: "Person" },
  { mark: "explosive", words: "Explosives" },
  { mark: "unknown", words: "Other or not reported" },
] as const;
type TriggerMark = (typeof TRIGGER_KEY)[number]["mark"];

const triggerMark = (trigger: string): TriggerMark =>
  TRIGGER_KEY.find(({ mark }) => mark === trigger)?.mark ?? "unknown";

/** A dot's radius in pixels: 6 for size 1 to 14 for size 5, and 5 when the size isn't known. */
export const dotRadius = (size: number | null): number => (size === null ? 5 : 4 + 2 * size);

/** A circle's radius in pixels, wide enough for its number. */
export const circleRadius = (count: number): number => 12 + 2 * countText(count).length;

const point = ({ latitude, longitude }: { latitude: number; longitude: number }) => ({
  type: "Point" as const,
  coordinates: [longitude, latitude],
});

export function avalanchesGeoJson({ avalanches, chosen }: AvalancheMarks) {
  return {
    type: "FeatureCollection" as const,
    features: avalanches.map((a) => ({
      type: "Feature" as const,
      properties: {
        id: a.id,
        trigger: triggerMark(a.trigger),
        radius: dotRadius(a.size),
        chosen: a.id === chosen,
      },
      geometry: point(a),
    })),
  };
}

export function groupsGeoJson({ circles }: AvalancheMarks) {
  return {
    type: "FeatureCollection" as const,
    features: circles.map((circle) => ({
      type: "Feature" as const,
      properties: {
        id: circle.id,
        count: countText(circle.count),
        radius: circleRadius(circle.count),
      },
      geometry: point(circle),
    })),
  };
}

const byTrigger = (colours: Record<TriggerMark, string>) => [
  "match",
  ["get", "trigger"],
  ...(["natural", "person", "explosive"] as const).flatMap((mark) => [mark, colours[mark]]),
  colours.unknown,
];

/**
 * The layers, bottom to top; the first two go under the pins, the counts over them. Each trigger differs in fill and outline, not only in hue, and none looks
 * like a saved area's pin (ink with a light ring) or the clicked place's (link colour with a light
 * ring). Smaller avalanches are drawn over larger ones. With `ringed`, a ring goes under the dots: light
 * and dark, so one of the two stands out on any colour.
 */
export function avalancheLayers(colours: MapColours, font: unknown, ringed = false): StyleLayer[] {
  const { pin: ink, halo: ground, outline: quiet, picked: link } = colours;
  /** The dot's outline, wider for the one whose card is open. */
  const outline = ["case", ["get", "chosen"], 5, 2];
  const ring: StyleLayer = {
    id: AVALANCHE_LAYER.rings,
    type: "circle",
    source: AVALANCHES_SOURCE,
    paint: {
      "circle-radius": ["+", ["get", "radius"], outline, RING.light],
      "circle-color": ground,
      "circle-stroke-color": ink,
      "circle-stroke-width": RING.dark,
    },
  };
  return [
    ...(ringed ? [ring] : []),
    {
      id: AVALANCHE_LAYER.points,
      type: "circle",
      source: AVALANCHES_SOURCE,
      layout: { "circle-sort-key": ["-", ["get", "radius"]] },
      paint: {
        "circle-radius": ["get", "radius"],
        "circle-color": byTrigger({
          natural: ground,
          person: link,
          explosive: ground,
          unknown: quiet,
        }),
        "circle-stroke-color": byTrigger({
          natural: ink,
          person: ink,
          explosive: link,
          unknown: ground,
        }),
        "circle-stroke-width": outline,
      },
    },
    {
      id: AVALANCHE_LAYER.groups,
      type: "circle",
      source: GROUPS_SOURCE,
      paint: {
        "circle-radius": ["get", "radius"],
        "circle-color": ink,
        "circle-stroke-color": ground,
        "circle-stroke-width": 2,
      },
    },
    {
      id: AVALANCHE_LAYER.counts,
      type: "symbol",
      source: GROUPS_SOURCE,
      layout: {
        "text-field": ["get", "count"],
        "text-font": font,
        "text-size": 14,
        "text-allow-overlap": true,
        "text-ignore-placement": true,
      },
      paint: { "text-color": ground, "text-halo-color": ink, "text-halo-width": 2 },
    },
  ];
}
