// Draws the base map of zone-map.tsx (the Areas page and the area page's Maps view) with
// MapLibre GL (MEDI-516): OpenFreeMap's towns, roads, water and borders, shaded terrain, the
// avalanche zones and the pins, as map-style.ts lays them out. Browser only, and loaded on demand,
// so no page carries the map library until it draws a map. Every failure (no WebGL, the style can't
// be fetched or isn't one, the map errors before it has drawn) rejects, and the caller keeps the
// plain map. Panning and zooming ask the two tile hosts for tiles and never Medi's API; a click
// hands its point to the caller, which makes the one lookup. For the Avalanches layer (MEDI-695, and in the
// Maps view MEDI-812) the caller also hears where the map stops, and its dots draw between the zones and
// the pins, with the field reports' diamonds (MEDI-813) right under them. The Maps view draws NOAA's snow
// under the zones and the place names (MEDI-811); its pictures come from Medi's own route.
import type { Coordinates } from "../../lib/coordinates";
import { touchedPin, type LonLat, type MapPoint, type MapZone, type PinMark } from "./areas-map";
import { areaInView, type AreaInView } from "./avalanche-layer";
import {
  AVALANCHE_LAYER,
  AVALANCHES_SOURCE,
  GROUPS_SOURCE,
  avalancheLayers,
  avalanchesGeoJson,
  groupsGeoJson,
  type AvalancheMarks,
} from "./avalanche-layer-style";
import {
  REPORT_GROUPS_SOURCE,
  REPORTS_SOURCE,
  reportGroupsGeoJson,
  reportImages,
  reportLayers,
  reportsGeoJson,
} from "./field-reports-style";
import {
  BASE_STYLE_URL,
  LAYER,
  PICKED_SOURCE,
  PINS_SOURCE,
  SNOW_SOURCE,
  STATION_IMAGE,
  ZONES_SOURCE,
  baseFont,
  buildMapStyle,
  canDrawWebGl,
  initialBounds,
  isOfficial,
  isMapStyle,
  pinsGeoJson,
  zonesGeoJson,
  readMapColours,
  snowLayer,
  snowSource,
  stationSquare,
  type MapStyle,
  type SnowPictures,
  type StylePin,
} from "./map-style";

/** How long the base style and the map's first drawing may each take before the plain map stays. */
export const BASE_MAP_TIMEOUT_MS = 10_000;

/** Where the map library's worker script is served from: Medi's own origin (scripts/copy-map-worker.mjs). */
export const WORKER_PATH = "/maplibre-gl-worker.mjs";

/** Room round the first view: the zoom buttons at the right, the labels and credits at the bottom. */
const FIT_PADDING = { top: 32, right: 64, bottom: 64, left: 56 };

/** The layers a press on a pin can land on. */
const PIN_LAYERS: string[] = [LAYER.pins, LAYER.stations, LAYER.pinLabels];
/** The same without their labels, which give way to an avalanche drawn under one. */
const PIN_DOTS: string[] = [LAYER.pins, LAYER.stations];

/** How much closer a press on a circle of avalanches brings the map, in zoom levels. */
const CIRCLE_ZOOM = 2;

/** What the page can ask of a drawn base map. */
export interface BaseMapHandle {
  zoomIn(): void;
  zoomOut(): void;
  /** Moves the temporary pin, or removes it with null. */
  setPicked(point: Coordinates | null): void;
  /** Swaps the zones and pins without moving the map. */
  setAreas(zones: readonly MapZone[], pins: readonly StylePin[]): void;
  /** Draws these avalanches and field reports, or none with null. */
  setAvalanches(marks: AvalancheMarks | null): void;
  /** Draws these snow pictures in the place of any other, or none with null. */
  setSnow(pictures: SnowPictures | null): void;
  /** Moves the map to put a point in the middle, at the same zoom. */
  centre(point: Coordinates): void;
  remove(): void;
}

type Fetch = (url: string, init: { signal: AbortSignal }) => Promise<Response>;

/**
 * The base style, fetched once with no cookies or referrer details. Rejects when the host doesn't
 * answer in time, answers with an error, or sends something that isn't a style.
 */
export async function loadBaseStyle(
  fetcher: Fetch,
  timeoutMs = BASE_MAP_TIMEOUT_MS,
): Promise<MapStyle> {
  const stop = new AbortController();
  const timer = setTimeout(() => stop.abort(), timeoutMs);
  try {
    const answer = await fetcher(BASE_STYLE_URL, { signal: stop.signal });
    if (!answer.ok) throw new Error(`the base style answered ${answer.status}`);
    const style: unknown = await answer.json();
    if (!isMapStyle(style)) throw new Error("the base style isn't a map style");
    return style;
  } finally {
    clearTimeout(timer);
  }
}

/**
 * Whether a map error before the first drawing means there is no usable map. A whole source that
 * can't load does. One tile, icon or font range that fails does not: it only leaves a gap.
 */
export function isFatalMapError(event: object): boolean {
  const { sourceId, tile } = event as { sourceId?: unknown; tile?: unknown };
  return typeof sourceId === "string" && tile === undefined;
}

/**
 * Draws the base map in `container` and resolves once it has drawn. `onPick` gets the point of a
 * click or tap away from a pin; `onPin` gets the pin's id when a pin or its label is pressed, or
 * when a finger lands near one. `onAvalanche` is the same for an avalanche or a field report; a press on a
 * group of them zooms in on it. `onArea` gets null when the map starts to move and what is in view when it
 * stops, and once when it has drawn. `onSnowFailed` hears of each snow picture that didn't load.
 */
export async function startBaseMap({
  container,
  zones,
  pins,
  bounds,
  onPick,
  onPin,
  onAvalanche,
  onArea,
  onSnowFailed,
  pageScrolls = false,
  minZoom,
}: {
  container: HTMLElement;
  zones: readonly MapZone[];
  pins: readonly StylePin[];
  /** The first view, exactly; without it, every pin but the official places, with room round them. */
  bounds?: readonly [LonLat, LonLat] | undefined;
  onPick: (point: Coordinates) => void;
  onPin: (id: string) => void;
  onAvalanche?: ((id: string) => void) | undefined;
  onArea?: ((area: AreaInView | null) => void) | undefined;
  onSnowFailed?: (() => void) | undefined;
  /** One finger or the wheel scrolls the page, and two fingers move the map. */
  pageScrolls?: boolean;
  minZoom?: number | undefined;
}): Promise<BaseMapHandle> {
  if (!canDrawWebGl(document.createElement("canvas"))) throw new Error("no WebGL");
  const [maplibre, base] = await Promise.all([
    import("maplibre-gl"),
    loadBaseStyle((url, init) =>
      fetch(url, { ...init, credentials: "omit", referrerPolicy: "no-referrer" }),
    ),
  ]);
  maplibre.setWorkerUrl(`${WORKER_PATH}?v=${maplibre.getVersion()}`);
  const tokens = getComputedStyle(container);
  const colours = readMapColours((name) => tokens.getPropertyValue(name));
  const style = buildMapStyle(base, { zones, pins, colours });
  const map = new maplibre.Map({
    container,
    // Medi's own types name only the fields it writes; the shape is MapLibre's style, version 8.
    style: style as unknown as NonNullable<import("maplibre-gl").MapOptions["style"]>,
    bounds: bounds
      ? [[...bounds[0]], [...bounds[1]]]
      : initialBounds(pins.filter((pin) => !isOfficial(pin))),
    fitBoundsOptions: { padding: bounds ? 0 : FIT_PADDING },
    attributionControl: { compact: true },
    // North stays up and the map stays flat: nothing to get lost in.
    dragRotate: false,
    pitchWithRotate: false,
    touchPitch: false,
    rollEnabled: false,
    maxPitch: 0,
    cooperativeGestures: pageScrolls,
    ...(minZoom === undefined ? {} : { minZoom }),
  });
  map.touchZoomRotate.disableRotation();
  map.keyboard.disableRotation();

  try {
    await new Promise<void>((resolve, reject) => {
      const timer = setTimeout(
        () => reject(new Error("the map didn't draw in time")),
        BASE_MAP_TIMEOUT_MS,
      );
      map.once("load", () => {
        clearTimeout(timer);
        resolve();
      });
      // A source that can't load at all before the first drawing means no usable map. One
      // missing tile, icon or font range only leaves a gap, so the map stays.
      map.on("error", (event) => {
        if (!isFatalMapError(event)) return;
        clearTimeout(timer);
        reject(event.error ?? new Error("the map failed"));
      });
    });
  } catch (error) {
    map.remove();
    throw error;
  }

  // The layer that draws it redraws once the picture is there.
  const square = stationSquare(colours);
  map.addImage(STATION_IMAGE, square.image, { pixelRatio: square.pixelRatio });

  let shownZones = zones;
  let shownPins = pins;
  let marks: AvalancheMarks | null = null;
  /** The layers a press on an avalanche or a circle of them can land on; none until they are added. */
  let markLayers: string[] = [];
  /** The same for the field reports. */
  let reportMarkLayers: string[] = [];
  let snowAdded = false;
  map.on("error", (event) => {
    if ((event as { sourceId?: unknown }).sourceId === SNOW_SOURCE) onSnowFailed?.();
  });
  // Whether the last press was a finger's: not every browser says so on the click itself.
  let byTouch = false;
  map.getCanvasContainer().addEventListener("pointerdown", (event) => {
    byTouch = event.pointerType === "touch";
  });
  /** The pin, avalanche or circle near a finger that landed at `at`, on it or not. */
  const nearTouch = (at: MapPoint) => {
    const onScreen =
      (press: (id: string) => void) =>
      ({ id, longitude, latitude }: Coordinates & { id: string }) => {
        const { x, y } = map.project([longitude, latitude]);
        return { press: () => press(id), x, y };
      };
    const pressPin = onScreen(onPin);
    return touchedPin(
      [
        ...shownPins
          .filter((pin) => pin.does)
          .map((pin) => ({ ...pressPin(pin), mark: pin.mark ?? "area" })),
        ...(marks
          ? [
              ...marks.avalanches,
              ...marks.circles,
              ...(marks.fieldReports?.reports ?? []),
              ...(marks.fieldReports?.circles ?? []),
            ].map(onScreen(pressMark))
          : []),
      ],
      at,
    );
  };
  /** One avalanche or report opens its card; a group brings the map closer, and its area is asked for again. */
  const pressMark = (id: string) => {
    const circle = [...(marks?.circles ?? []), ...(marks?.fieldReports?.circles ?? [])].find(
      (c) => c.id === id,
    );
    if (!circle) return onAvalanche?.(id);
    map.easeTo({
      center: [circle.longitude, circle.latitude],
      zoom: map.getZoom() + CIRCLE_ZOOM,
    });
  };
  const setSource = (id: string, data: unknown) => {
    const source = map.getSource(id) as { setData?: (data: unknown) => unknown } | undefined;
    void source?.setData?.(data);
  };
  map.on("click", (event) => {
    const near = byTouch ? nearTouch(event.point) : undefined;
    if (near) return near.press();
    const under = (layers: string[], except?: PinMark) => {
      const hit = map
        .queryRenderedFeatures(event.point, { layers })
        .find((feature) => except === undefined || feature.properties?.mark !== except);
      return hit && String(hit.properties?.id);
    };
    if (marks) {
      // An official place's dot gives way to an avalanche or report under it: there are hundreds of them.
      const mark =
        under(PIN_DOTS, "official") === undefined
          ? under([...markLayers, ...reportMarkLayers])
          : undefined;
      if (mark !== undefined) return pressMark(mark);
    }
    const pin = under(PIN_LAYERS);
    if (pin !== undefined) onPin(pin);
    else onPick({ latitude: event.lngLat.lat, longitude: event.lngLat.wrap().lng });
  });
  const pointAtLayers = (layers: readonly string[]) => {
    for (const layer of layers) {
      map.on("mouseenter", layer, () => (map.getCanvas().style.cursor = "pointer"));
      map.on("mouseleave", layer, () => (map.getCanvas().style.cursor = ""));
    }
  };
  pointAtLayers(PIN_LAYERS);
  /** The map may never have marks, so they join it the first time there is something to draw. */
  const addMarks = (ringed: boolean) => {
    for (const id of [AVALANCHES_SOURCE, GROUPS_SOURCE]) {
      map.addSource(id, { type: "geojson", data: { type: "FeatureCollection", features: [] } });
    }
    const layers = avalancheLayers(colours, baseFont(base), ringed);
    markLayers = layers.map((layer) => layer.id);
    for (const layer of layers) {
      // As for the style: Medi's own type names only the fields it writes.
      // The counts go over the pins' dots, so a pin in a circle leaves its number readable.
      map.addLayer(
        layer as unknown as Parameters<typeof map.addLayer>[0],
        layer.id === AVALANCHE_LAYER.counts ? LAYER.pinLabels : LAYER.stations,
      );
    }
    pointAtLayers(markLayers);
  };
  /** The same for the field reports, which go under the avalanches: those matter more where both are. */
  const addReports = () => {
    for (const { id, image, pixelRatio } of reportImages(colours)) {
      map.addImage(id, image, { pixelRatio });
    }
    for (const id of [REPORTS_SOURCE, REPORT_GROUPS_SOURCE]) {
      map.addSource(id, { type: "geojson", data: { type: "FeatureCollection", features: [] } });
    }
    const layers = reportLayers(colours, baseFont(base));
    reportMarkLayers = layers.map((layer) => layer.id);
    for (const layer of layers) {
      map.addLayer(layer as unknown as Parameters<typeof map.addLayer>[0], markLayers[0]);
    }
    pointAtLayers(reportMarkLayers);
  };
  if (onArea) {
    const report = () => {
      const box = map.getBounds();
      onArea(
        areaInView(
          {
            west: box.getWest(),
            south: box.getSouth(),
            east: box.getEast(),
            north: box.getNorth(),
          },
          container.clientWidth,
        ),
      );
    };
    map.on("movestart", () => onArea(null));
    map.on("moveend", report);
    report();
  }

  return {
    zoomIn: () => void map.zoomIn(),
    zoomOut: () => void map.zoomOut(),
    setPicked(point) {
      setSource(PICKED_SOURCE, pinsGeoJson(point ? [{ id: "picked", name: "", ...point }] : []));
    },
    setAreas(nextZones, nextPins) {
      // Pins change as each area's snow arrives; the zones, thousands of points, only on a reload.
      if (nextZones !== shownZones) setSource(ZONES_SOURCE, zonesGeoJson(nextZones));
      shownZones = nextZones;
      shownPins = nextPins;
      setSource(PINS_SOURCE, pinsGeoJson(nextPins));
    },
    setAvalanches(next) {
      marks = next;
      if (next && markLayers.length === 0) addMarks(next.ringed === true);
      if (markLayers.length === 0) return;
      const drawn = next ?? { avalanches: [], circles: [], chosen: null };
      setSource(AVALANCHES_SOURCE, avalanchesGeoJson(drawn));
      setSource(GROUPS_SOURCE, groupsGeoJson(drawn));
      if (next?.fieldReports && reportMarkLayers.length === 0) addReports();
      if (reportMarkLayers.length === 0) return;
      const reports = next?.fieldReports ?? { reports: [], circles: [] };
      setSource(REPORTS_SOURCE, reportsGeoJson(reports, drawn.chosen));
      setSource(REPORT_GROUPS_SOURCE, reportGroupsGeoJson(reports));
    },
    setSnow(pictures) {
      if (snowAdded) {
        map.removeLayer(LAYER.snow);
        map.removeSource(SNOW_SOURCE);
      }
      snowAdded = pictures !== null;
      if (!pictures) return;
      map.addSource(SNOW_SOURCE, snowSource(pictures));
      // Over the shaded terrain, or the shading would change the key's colours; under the place names.
      map.addLayer(snowLayer(), LAYER.zoneFill);
    },
    centre: ({ latitude, longitude }) => void map.easeTo({ center: [longitude, latitude] }),
    remove: () => map.remove(),
  };
}

type Areas = { zones: readonly MapZone[]; pins: readonly StylePin[] };

/**
 * Keeps one base map for the life of the Areas map. The map is started once; later zones, pins,
 * the picked point and the place to centre on go to that same map, also when they arrive while it
 * is still starting.
 */
export function keepBaseMap({
  onState,
  start = startBaseMap,
}: {
  onState: (state: "ready" | "failed") => void;
  start?: typeof startBaseMap;
}) {
  let handle: BaseMapHandle | null = null;
  // Each attach gets its own number, so a map that finishes starting after a detach (or after a
  // second attach, as React's strict mode does in development) is removed, never kept.
  let run = 0;
  let areas: Areas = { zones: [], pins: [] };
  let picked: Coordinates | null = null;
  let avalanches: AvalancheMarks | null = null;
  let snow: SnowPictures | null = null;
  let toCentre: Coordinates | null = null;
  return {
    /** Starts the map. Call once, when the container is in the page. */
    attach(
      container: HTMLElement,
      on: Omit<Parameters<typeof startBaseMap>[0], "container" | "zones" | "pins">,
    ) {
      const mine = ++run;
      handle?.remove();
      handle = null;
      start({ container, ...areas, ...on }).then(
        (started) => {
          if (run !== mine) return started.remove();
          handle = started;
          // What arrived while the map was starting.
          handle.setAreas(areas.zones, areas.pins);
          handle.setPicked(picked);
          if (avalanches) handle.setAvalanches(avalanches);
          if (snow) handle.setSnow(snow);
          if (toCentre) handle.centre(toCentre);
          toCentre = null;
          onState("ready");
        },
        () => {
          if (run === mine) onState("failed");
        },
      );
    },
    setAreas(zones: readonly MapZone[], pins: readonly StylePin[]) {
      areas = { zones, pins };
      handle?.setAreas(zones, pins);
    },
    setPicked(point: Coordinates | null) {
      picked = point;
      handle?.setPicked(point);
    },
    setAvalanches(marks: AvalancheMarks | null) {
      avalanches = marks;
      handle?.setAvalanches(marks);
    },
    setSnow(pictures: SnowPictures | null) {
      snow = pictures;
      handle?.setSnow(pictures);
    },
    centre(point: Coordinates) {
      if (handle) handle.centre(point);
      else toCentre = point;
    },
    /** Zooms the base map; false when there is none, so the plain map zooms instead. */
    zoom(direction: "in" | "out"): boolean {
      if (!handle) return false;
      if (direction === "in") handle.zoomIn();
      else handle.zoomOut();
      return true;
    },
    detach() {
      run++;
      handle?.remove();
      handle = null;
    },
  };
}
