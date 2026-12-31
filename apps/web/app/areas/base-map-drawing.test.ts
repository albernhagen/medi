import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { MapZone } from "./areas-map";
import { keepBaseMap, startBaseMap, type BaseMapHandle } from "./base-map";
import {
  LAYER,
  PINS_SOURCE,
  STATION_IMAGE,
  ZONES_SOURCE,
  initialBounds,
  type StylePin,
} from "./map-style";

type Listener = (event: Record<string, unknown>) => void;

/** A stand-in for MapLibre's map: it records listeners and source data and draws nothing. */
class FakeMap {
  static last: FakeMap;
  listeners = new Map<string, Listener[]>();
  data = new Map<string, unknown>();
  removed = false;
  hit: unknown[] = [];
  eased: unknown[] = [];
  touchZoomRotate = { disableRotation: () => {} };
  keyboard = { disableRotation: () => {} };
  constructor(readonly options: Record<string, unknown>) {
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
  images = new Map<string, { width: number }>();
  addImage(id: string, image: { width: number }) {
    this.images.set(id, image);
  }
  getSource(id: string) {
    return { setData: (data: unknown) => this.data.set(id, data) };
  }
  queryRenderedFeatures(_point: unknown, options: { layers: string[] }) {
    expect(options.layers).toEqual([LAYER.pins, LAYER.stations, LAYER.pinLabels]);
    return this.hit;
  }
  getCanvas() {
    return { style: {} };
  }
  /** A finger or a mouse goes down on the map, as MapLibre's own element hears it. */
  press: (event: { pointerType: string }) => void = () => {};
  getCanvasContainer() {
    return {
      addEventListener: (type: string, listener: typeof this.press) => {
        expect(type).toBe("pointerdown");
        this.press = listener;
      },
    };
  }
  /** 100 px a degree, from 108° west and 38° north. */
  project([longitude, latitude]: [number, number]) {
    return { x: (longitude + 108) * 100, y: (38 - latitude) * 100 };
  }
  easeTo(to: unknown) {
    this.eased.push(to);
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

const pin = (id: string): StylePin => ({
  id,
  name: id,
  latitude: 37.9,
  longitude: -107.7,
});
const style = { version: 8, sources: {}, layers: [{ id: "land", type: "background" }] };

async function start(pins: StylePin[], chosen: string[] = [], picked: unknown[] = []) {
  const starting = startBaseMap({
    container: {} as HTMLElement,
    zones: [],
    pins,
    onPick: (point) => picked.push(point),
    onPin: (id) => chosen.push(id),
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

  it("GivenAPressOnAPinOrItsLabel_ThenThatAreaIsChosen_ElseThePointIsPicked", async () => {
    const chosen: string[] = [];
    const picked: unknown[] = [];
    const { starting, map } = await start([pin("a")], chosen, picked);
    map.fire("load");
    await starting;
    const press = { point: {}, lngLat: { lat: 40, wrap: () => ({ lng: -105 }) } };

    map.hit = [{ properties: { id: "a" } }];
    map.fire("click", press);
    map.hit = [];
    map.fire("click", press);

    expect(chosen).toEqual(["a"]);
    expect(picked).toEqual([{ latitude: 40, longitude: -105 }]);
  });

  it("GivenATouchNearAPin_ThenTheNearestThatCanBePressedIsChosen_AndAMouseThereStillPicksThePoint", async () => {
    const chosen: string[] = [];
    const picked: unknown[] = [];
    // At 30, 10 px; the next one is at 60, 10 px, and one that can't be pressed is at 45, 10 px.
    const near = { ...pin("near"), does: "mark its row" };
    const { starting, map } = await start([near], chosen, picked);
    map.fire("load");
    const handle = await starting;
    handle.setAreas(
      [],
      [near, { ...near, id: "next", longitude: -107.4 }, { ...pin("here"), longitude: -107.55 }],
    );
    const click = (x: number, y: number) =>
      map.fire("click", { point: { x, y }, lngLat: { lat: 40, wrap: () => ({ lng: -105 }) } });

    map.press({ pointerType: "touch" });
    click(44, 10);
    click(46, 10);
    expect(chosen).toEqual(["near", "next"]);
    // Drawn over the point, but the finger's nearest pin wins over another one's label.
    map.hit = [{ properties: { id: "next" } }];
    click(30, 20);
    expect(chosen).toEqual(["near", "next", "near"]);
    map.hit = [];
    click(30, 33);
    expect(picked).toHaveLength(1);

    map.press({ pointerType: "mouse" });
    click(31, 20);
    expect(chosen).toHaveLength(3);
    expect(picked).toHaveLength(2);
  });

  it("GivenNewAreasAfterASave_ThenTheSameMapSwapsItsZonesAndPinsAndTheNewPinCanBeChosen", async () => {
    const chosen: string[] = [];
    const { starting, map } = await start([pin("a")], chosen);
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
    expect(chosen).toEqual(["b"]);
  });
});

describe("startBaseMap round one point (MEDI-306)", () => {
  it("GivenAFirstView_ThenTheMapOpensOnExactlyThatBoxAndHasTheStationsPicture", async () => {
    const bounds = [
      [-108, 37],
      [-107, 38],
    ] as const;
    const starting = startBaseMap({
      container: {} as HTMLElement,
      zones: [],
      pins: [pin("a")],
      bounds,
      onPick: () => {},
      onPin: () => {},
    });
    await vi.waitFor(() => expect(FakeMap.last).toBeDefined());
    const map = FakeMap.last;
    expect(map.options.bounds).toEqual(bounds);
    expect(map.options.fitBoundsOptions).toEqual({ padding: 0 });
    map.fire("load");
    await starting;
    expect(map.images.has(STATION_IMAGE)).toBe(true);
  });
});

describe("startBaseMap with the table (MEDI-322)", () => {
  it("GivenSavedAreas_ThenTheMapOpensFittedToThemWithTheCreditShown", async () => {
    const pins = [pin("a"), { ...pin("b"), latitude: 51.3, longitude: -117.5 }];
    const { map } = await start(pins);
    expect(map.options.bounds).toEqual(initialBounds(pins));
    expect(map.options.attributionControl).toEqual({ compact: true });
    // The arrow keys pan: MapLibre's keyboard handler is on unless it is turned off.
    expect(map.options).not.toHaveProperty("keyboard");
    expect(map.options).not.toHaveProperty("interactive");
  });

  it("GivenAChosenRow_ThenTheMapCentresOnItAndOnlyThePinsAreDrawnAgain", async () => {
    const { starting, map } = await start([pin("a")]);
    map.fire("load");
    const handle = await starting;
    const zones: MapZone[] = [];
    handle.setAreas(zones, [pin("a")]);
    map.data.clear();

    handle.setAreas(zones, [{ ...pin("a"), snow: "6.0–14.0″", chosen: true }]);
    handle.centre(pin("a"));

    expect(map.data.get(PINS_SOURCE)).toMatchObject({
      features: [{ properties: { label: "a\n6.0–14.0″", chosen: true } }],
    });
    expect(map.data.has(ZONES_SOURCE)).toBe(false);
    expect(map.eased).toEqual([{ center: [-107.7, 37.9] }]);
  });

  it("GivenThePageIsOpen_WhenTheMapMovesOrARowIsChosen_ThenNoRequestIsMade", async () => {
    const { starting, map } = await start([pin("a")]);
    map.fire("load");
    const handle = await starting;
    // Only the base style. MapLibre's own tile requests go to the two tile hosts.
    expect(fetch).toHaveBeenCalledTimes(1);
    for (const type of ["movestart", "move", "moveend", "zoomstart", "zoom", "zoomend", "drag"]) {
      map.fire(type);
    }
    handle.zoomIn();
    handle.zoomOut();
    handle.centre(pin("a"));
    expect(fetch).toHaveBeenCalledTimes(1);
  });
});

describe("keepBaseMap", () => {
  function fakeStart() {
    const calls: string[] = [];
    let finish: (ok: boolean) => void = () => {};
    const handle: BaseMapHandle = {
      zoomIn: () => calls.push("in"),
      zoomOut: () => calls.push("out"),
      setPicked: (point) => calls.push(`picked ${point ? point.latitude : "none"}`),
      setAreas: (_zones, pins) => calls.push(`areas ${pins.map((p) => p.id).join(",")}`),
      centre: (point) => calls.push(`centre ${point.latitude}`),
      remove: () => calls.push("remove"),
    };
    const start = vi.fn(
      () =>
        new Promise<BaseMapHandle>((resolve, reject) => {
          finish = (ok) => (ok ? resolve(handle) : reject(new Error("no map")));
        }),
    );
    return { calls, start, finish: (ok: boolean) => finish(ok) };
  }
  const settle = () => new Promise((resolve) => setTimeout(resolve, 0));

  it("GivenNewAreasAfterTheMapIsUp_ThenTheMapIsStartedOnceAndGetsThem", async () => {
    const { calls, start, finish } = fakeStart();
    const states: string[] = [];
    const keeper = keepBaseMap({ onState: (state) => states.push(state), start: start as never });
    keeper.setAreas([], [pin("a")]);
    keeper.attach({} as HTMLElement, { onPick: () => {}, onPin: () => {} });
    finish(true);
    await settle();

    keeper.setAreas([], [pin("a"), pin("b")]);
    keeper.setPicked({ latitude: 40, longitude: -105 });

    expect(start).toHaveBeenCalledTimes(1);
    expect(states).toEqual(["ready"]);
    expect(calls).toEqual(["areas a", "picked none", "areas a,b", "picked 40"]);
    expect(keeper.zoom("in")).toBe(true);
    keeper.detach();
    expect(calls.slice(-2)).toEqual(["in", "remove"]);
    expect(keeper.zoom("out")).toBe(false);
  });

  it("GivenASaveAndAPickWhileTheMapIsStarting_ThenTheyReachTheMapOnceItIsUp", async () => {
    const { calls, start, finish } = fakeStart();
    const keeper = keepBaseMap({ onState: () => {}, start: start as never });
    keeper.attach({} as HTMLElement, { onPick: () => {}, onPin: () => {} });
    expect(keeper.zoom("in")).toBe(false);
    keeper.setAreas([], [pin("b")]);
    keeper.setPicked({ latitude: 51, longitude: -117 });
    keeper.centre({ latitude: 37.9, longitude: -107.7 });
    finish(true);
    await settle();
    expect(calls).toEqual(["areas b", "picked 51", "centre 37.9"]);
    keeper.centre({ latitude: 40, longitude: -105 });
    expect(calls.at(-1)).toBe("centre 40");
  });

  it("GivenTheMapCantStart_ThenThePageIsToldAndThePlainMapZooms", async () => {
    const { start, finish } = fakeStart();
    const states: string[] = [];
    const keeper = keepBaseMap({ onState: (state) => states.push(state), start: start as never });
    keeper.attach({} as HTMLElement, { onPick: () => {}, onPin: () => {} });
    finish(false);
    await settle();
    expect(states).toEqual(["failed"]);
    expect(keeper.zoom("in")).toBe(false);
  });

  it("GivenThePageLeavesWhileTheMapIsStarting_ThenTheLateMapIsRemovedAndNothingIsReported", async () => {
    const { calls, start, finish } = fakeStart();
    const states: string[] = [];
    const keeper = keepBaseMap({ onState: (state) => states.push(state), start: start as never });
    keeper.attach({} as HTMLElement, { onPick: () => {}, onPin: () => {} });
    keeper.detach();
    finish(true);
    await settle();
    expect(calls).toEqual(["remove"]);
    expect(states).toEqual([]);
  });

  it("GivenAttachDetachAttachWithBothStartsPending_ThenOnlyTheSecondMapStays", async () => {
    const removed: string[] = [];
    const finish: (() => void)[] = [];
    const start = vi.fn(() => {
      const name = `map ${finish.length + 1}`;
      return new Promise<BaseMapHandle>((resolve) => {
        finish.push(() =>
          resolve({
            zoomIn: () => {},
            zoomOut: () => {},
            setPicked: () => {},
            setAreas: () => {},
            centre: () => {},
            remove: () => removed.push(name),
          }),
        );
      });
    });
    const states: string[] = [];
    const keeper = keepBaseMap({ onState: (state) => states.push(state), start: start as never });
    keeper.attach({} as HTMLElement, { onPick: () => {}, onPin: () => {} });
    keeper.detach();
    keeper.attach({} as HTMLElement, { onPick: () => {}, onPin: () => {} });
    finish[0]?.();
    finish[1]?.();
    await settle();

    expect(removed).toEqual(["map 1"]);
    expect(states).toEqual(["ready"]);
    keeper.detach();
    expect(removed).toEqual(["map 1", "map 2"]);
  });
});
