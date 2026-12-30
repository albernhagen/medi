import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { startBaseMap, type BasePin } from "./base-map";
import { LAYER, PINS_SOURCE, ZONES_SOURCE } from "./map-style";

type Listener = (event: Record<string, unknown>) => void;

/** A stand-in for MapLibre's map: it records listeners and source data and draws nothing. */
class FakeMap {
  static last: FakeMap;
  listeners = new Map<string, Listener[]>();
  data = new Map<string, unknown>();
  removed = false;
  hit: unknown[] = [];
  touchZoomRotate = { disableRotation: () => {} };
  keyboard = { disableRotation: () => {} };
  constructor() {
    FakeMap.last = this;
  }
  on(type: string, a: unknown, b?: unknown) {
    const listener = (typeof a === "function" ? a : b) as Listener;
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), listener]);
  }
  once(type: string, listener: Listener) {
    this.on(type, listener);
  }
  fire(type: string, event: Record<string, unknown> = {}) {
    for (const listener of this.listeners.get(type) ?? []) listener(event);
  }
  getSource(id: string) {
    return { setData: (data: unknown) => this.data.set(id, data) };
  }
  queryRenderedFeatures(_point: unknown, options: { layers: string[] }) {
    expect(options.layers).toEqual([LAYER.pins]);
    return this.hit;
  }
  getCanvas() {
    return { style: {} };
  }
  zoomIn() {}
  zoomOut() {}
  remove() {
    this.removed = true;
  }
}

vi.mock("maplibre-gl", () => ({
  Map: FakeMap,
  setWorkerUrl: () => {},
  getVersion: () => "0.0.0",
}));

const pin = (id: string): BasePin => ({
  id,
  name: id,
  latitude: 37.9,
  longitude: -107.7,
  href: `/forecast?area=${id}`,
});
const style = { version: 8, sources: {}, layers: [{ id: "land", type: "background" }] };

async function start(pins: BasePin[], opened: string[] = [], picked: unknown[] = []) {
  const starting = startBaseMap({
    container: {} as HTMLElement,
    zones: [],
    pins,
    onPick: (point) => picked.push(point),
    open: (href) => opened.push(href),
  });
  // The map is made once the library and the style have both arrived.
  await vi.waitFor(() => expect(FakeMap.last).toBeDefined());
  return { starting, map: FakeMap.last };
}

beforeEach(() => {
  vi.stubGlobal("document", { createElement: () => ({ getContext: () => ({}) }) });
  vi.stubGlobal("getComputedStyle", () => ({ getPropertyValue: () => "#000000" }));
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => ({ ok: true, json: async () => style })),
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
  FakeMap.last = undefined as unknown as FakeMap;
});

describe("startBaseMap", () => {
  it("GivenAWholeSourceFailsBeforeTheFirstDrawing_ThenItRejectsAndRemovesTheMap", async () => {
    const { starting, map } = await start([pin("a")]);
    map.fire("error", { sourceId: "openmaptiles", error: new Error("no source") });
    await expect(starting).rejects.toThrow("no source");
    expect(map.removed).toBe(true);
  });

  it("GivenOneTileFailsBeforeTheFirstDrawing_ThenTheMapStillStarts", async () => {
    const { starting, map } = await start([pin("a")]);
    map.fire("error", { sourceId: "openmaptiles", tile: {}, error: new Error("one tile") });
    map.fire("error", { error: new Error("one icon") });
    map.fire("load");
    await expect(starting).resolves.toBeDefined();
    expect(map.removed).toBe(false);
  });

  it("GivenAPressOnAPin_ThenThatAreaOpens_ElseThePointIsPicked", async () => {
    const opened: string[] = [];
    const picked: unknown[] = [];
    const { starting, map } = await start([pin("a")], opened, picked);
    map.fire("load");
    await starting;
    const press = { point: {}, lngLat: { lat: 40, wrap: () => ({ lng: -105 }) } };

    map.hit = [{ properties: { id: "a" } }];
    map.fire("click", press);
    map.hit = [];
    map.fire("click", press);

    expect(opened).toEqual(["/forecast?area=a"]);
    expect(picked).toEqual([{ latitude: 40, longitude: -105 }]);
  });

  it("GivenNewAreasAfterASave_ThenTheSameMapSwapsItsZonesAndPinsAndOpensTheNewPin", async () => {
    const opened: string[] = [];
    const { starting, map } = await start([pin("a")], opened);
    map.fire("load");
    const handle = await starting;

    handle.setAreas([], [pin("a"), pin("b")]);

    expect(FakeMap.last).toBe(map);
    expect(map.removed).toBe(false);
    expect(map.data.get(ZONES_SOURCE)).toMatchObject({ features: [] });
    const pins = map.data.get(PINS_SOURCE) as { features: { properties: { id: string } }[] };
    expect(pins.features.map((f) => f.properties.id)).toEqual(["a", "b"]);
    map.hit = [{ properties: { id: "b" } }];
    map.fire("click", { point: {}, lngLat: { lat: 0, wrap: () => ({ lng: 0 }) } });
    expect(opened).toEqual(["/forecast?area=b"]);
  });
});
