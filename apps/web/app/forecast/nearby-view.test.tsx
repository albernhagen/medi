import { act, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  toApiSnowDepth,
  toMapZones,
  toNearbyPlaces,
  toNearbyStations,
} from "../../lib/medi-api-client";
import type { SaveAreaState } from "../areas/areas";
import { project, unitsPerPixel, type PlaceLookupResult } from "../areas/areas-map";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import type { SnowDepthResult } from "./measured-depth";
import { nearbyMap, placeRows, stationRows } from "./nearby";
import { depthBody, placesBody, stationsBody, zonesBody } from "./nearby-sample";
import { NearbyMap, PlaceList, StationTable } from "./nearby-view";

// Presses in "Nearby stations and places" (MEDI-306), on the stand-in for the DOM. The base map is
// replaced by a recorder; its own test is base-map-drawing.test.ts.

const base = vi.hoisted(() => ({
  attached: 0,
  onPin: (() => {}) as (id: string) => void,
}));
vi.mock("../areas/base-map", () => ({
  keepBaseMap: () => ({
    attach: (_container: unknown, on: { onPin: (id: string) => void }) => {
      base.attached++;
      base.onPin = on.onPin;
    },
    setAreas: () => {},
    setPicked: () => {},
    setAvalanches: () => {},
    centre: () => {},
    zoom: () => false,
    detach: () => {},
  }),
}));

// The add-place sheet's look-ups; add-place-sheet.test.tsx covers the sheet itself.
const shared = vi.hoisted(() => vi.fn(async () => ({ ok: true, places: [] })));
vi.mock("../areas/actions", () => ({
  sharedPlacesAction: shared,
  lookupPlaceAction: async () => ({ ok: false, failure: "unavailable" }),
  addPlaceAction: vi.fn(),
  placesAroundAction: vi.fn(),
  addNearbyAction: vi.fn(),
}));

const { stations } = toNearbyStations(stationsBody())!;
const places = toNearbyPlaces(placesBody())!;
const rows = stationRows(stations, "America/Denver");
const depth = (id?: string, name?: string): SnowDepthResult => ({
  ok: true,
  depth: toApiSnowDepth(depthBody(id, name))!,
});

let page: FakePage;
beforeEach(async () => {
  base.attached = 0;
  page = await mountOnFakeDom();
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

const show = (node: ReactNode) => act(async () => page.root.render(node));
const all = (test: (node: FakeNode) => boolean) => page.container.all(test);
const byId = (id: string) => all((n) => n.attributes.get("id") === id)[0];
const button = (label: string) =>
  all((n) => n.nodeName === "button" && n.textContent.startsWith(label))[0]!;

describe("the station table's rows", () => {
  const load = vi.fn<(latitude: number, longitude: number) => Promise<SnowDepthResult>>();
  beforeEach(async () => {
    load.mockReset();
    load.mockResolvedValue(depth());
    await show(<StationTable rows={rows} pointElevationFeet={10_500} loadDepth={load} />);
  });

  it("GivenARowIsPressed_ThenItsOwn30DayChartOpensUnderIt_AndASecondPressClosesIt", async () => {
    expect(byId("station-1234-depth")).toBeUndefined();
    await page.press(byId("station-1234")!.all((n) => n.nodeName === "td")[0]!);
    expect(load.mock.calls).toEqual([[rows[0]!.latitude, rows[0]!.longitude]]);
    const chart = byId("station-1234-depth")!;
    expect(chart.textContent).toContain("44″ on Mon, Dec 28");
    expect(chart.textContent).toContain("Up 3″ in 7 days");
    expect(chart.textContent).toContain("2.4 miles away at 10,000 ft, 500 ft below this point");
    // A bar per day with a reading: 28 of 30. A missing day is a gap, and reads "No reading".
    expect(chart.all((n) => n.nodeName === "rect")).toHaveLength(28);
    expect(chart.textContent).toContain("Sat, Dec 12No reading");
    expect(button("Invented Mesa").attributes.get("aria-expanded")).toBe("true");

    await page.press(button("Invented Mesa"));
    expect(byId("station-1234-depth")).toBeUndefined();
    await page.press(button("Invented Mesa"));
    // The days it has are kept: opening it again asks for nothing.
    expect(load).toHaveBeenCalledTimes(1);
  });

  it("GivenAnotherRowIsPressed_ThenOnlyThatOneIsOpen", async () => {
    await page.press(button("Invented Mesa"));
    load.mockResolvedValue(depth("5678", "Made Up Creek"));
    await page.press(button("Made Up Creek"));
    expect(byId("station-1234-depth")).toBeUndefined();
    expect(byId("station-5678-depth")!.textContent).toContain("Made Up Creek SNOTEL");
  });

  it("GivenTheDepthsAreLoading_ThenSaysSo", async () => {
    load.mockReturnValue(new Promise(() => {}));
    await page.press(button("Invented Mesa"));
    expect(byId("station-1234-depth")!.textContent).toBe(
      "Loading 30 days of snow depth from SNOTEL.",
    );
  });

  it("GivenTheDepthsFail_ThenSaysSoAndOpeningItAgainAsksAgain", async () => {
    load.mockRejectedValueOnce(new Error("offline"));
    await page.press(button("Invented Mesa"));
    expect(byId("station-1234-depth")!.textContent).toContain("didn't load from SNOTEL");
    await page.press(button("Invented Mesa"));
    await page.press(button("Invented Mesa"));
    expect(load).toHaveBeenCalledTimes(2);
    expect(byId("station-1234-depth")!.textContent).toContain("44″ on Mon, Dec 28");
  });

  describe("when the page's data is loaded again (MEDI-647)", () => {
    // New rows, as a reload gives them.
    const reload = (next = [...rows]) =>
      show(<StationTable rows={next} pointElevationFeet={10_500} loadDepth={load} />);
    const later = (): SnowDepthResult => {
      const body = JSON.stringify(depthBody()).replaceAll("Invented Mesa", "Invented Mesa again");
      return { ok: true, depth: toApiSnowDepth(JSON.parse(body))! };
    };

    it("GivenAnOpenRow_ThenItsDepthsAreAskedForOnceAndTheOldChartStaysUntilThen", async () => {
      await page.press(button("Invented Mesa"));
      let answer: (result: SnowDepthResult) => void = () => {};
      load.mockReturnValue(new Promise((resolve) => (answer = resolve)));
      await reload();
      expect(load).toHaveBeenCalledTimes(2);
      expect(byId("station-1234-depth")!.textContent).toContain("44″ on Mon, Dec 28");
      await act(async () => answer(later()));
      expect(load).toHaveBeenCalledTimes(2);
      expect(byId("station-1234-depth")!.textContent).toContain("Invented Mesa again");
    });

    it("GivenAClosedRowOpenedBefore_ThenItAsksAgainWhenOpened", async () => {
      await page.press(button("Invented Mesa"));
      await page.press(button("Invented Mesa"));
      await reload();
      expect(load).toHaveBeenCalledTimes(1);
      load.mockResolvedValue(later());
      await page.press(button("Invented Mesa"));
      expect(load).toHaveBeenCalledTimes(2);
      expect(byId("station-1234-depth")!.textContent).toContain("Invented Mesa again");
    });

    it("GivenAnAnswerFromBeforeTheReload_ThenItDoesntReplaceTheNewOne", async () => {
      let answer: (result: SnowDepthResult) => void = () => {};
      load.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
      await page.press(button("Invented Mesa"));
      load.mockResolvedValue(later());
      await reload();
      await act(async () => answer(depth()));
      expect(byId("station-1234-depth")!.textContent).toContain("Invented Mesa again");
    });

    it("GivenTheOpenStationIsGone_ThenItsRowIsClosedAndNothingIsAsked", async () => {
      await page.press(button("Invented Mesa"));
      await reload(rows.slice(1));
      await reload();
      expect(load).toHaveBeenCalledTimes(1);
      expect(byId("station-1234-depth")).toBeUndefined();
    });
  });

  it("GivenTheRateLimit_ThenSaysHowLongToWait", async () => {
    load.mockResolvedValue({ ok: false, failure: "rate_limited", retryAfterSeconds: 40 });
    await page.press(button("Invented Mesa"));
    expect(byId("station-1234-depth")!.textContent).toContain("Try again in 40 seconds");
  });
});

describe("the place list's Save", () => {
  const form = () => all((n) => n.nodeName === "form")[0]!;

  // Without JavaScript the form posts itself; page.test.tsx covers that save.
  it("GivenSaveIsPressed_ThenTheAddPlaceSheetOpensForThatPlaceAndNothingIsSavedYet", async () => {
    const save = vi.fn(async (state: SaveAreaState) => state);
    await show(<PlaceList rows={placeRows(places.slice(0, 1), [])} save={save} />);
    expect(form().textContent).toBe("Save");
    expect(all((n) => n.nodeName === "dialog")).toEqual([]);
    await page.submit(form());
    expect(save).not.toHaveBeenCalled();
    expect(shared).toHaveBeenCalledExactlyOnceWith(39.13, -107.64);
    const [sheet] = all((n) => n.nodeName === "dialog");
    expect(sheet!.open).toBe(true);
    expect(sheet!.textContent).toContain("Save this area");
  });
});

describe("the small map's pins", () => {
  const lookup = vi.fn<() => Promise<PlaceLookupResult>>();
  const HERE = { latitude: 39.11539, longitude: -107.6584 };
  const map = (
    <>
      <NearbyMap
        point={HERE}
        name="Grand Mesa"
        stations={stations}
        places={places}
        areas={[]}
        zones={{ ok: true, ...toMapZones(zonesBody())! }}
        lookup={lookup}
        save={async (state) => state}
      />
      <StationTable rows={rows} pointElevationFeet={10_500} loadDepth={async () => depth()} />
    </>
  );
  const pin = (label: string) =>
    all((n) => (n.attributes.get("aria-label") ?? "").startsWith(label) && n.nodeName === "g")[0]!;
  const card = () => all((n) => n.attributes.get("class") === "map-card")[0];

  it.each([
    ["the plain map", () => page.press(pin("Made Up Creek"))],
    ["the base map", () => act(async () => base.onPin("station:5678"))],
  ])("GivenAStationIsPressedOn %s_ThenThePageScrollsToItsRow", async (_name, go) => {
    await show(map);
    await go();
    expect(page.scrolls).toEqual([
      { on: "station-5678", options: { block: "center", behavior: "smooth" } },
    ]);
    expect(card()).toBeUndefined();
  });

  it("GivenAPlaceIsPressed_ThenItsCardShowsZoneDangerOpenAndSaveWithNoRequest", async () => {
    await show(map);
    await page.press(pin("Invented Peak"));
    const text = card()!.textContent;
    expect(text).toContain("Invented Peak");
    expect(text).toContain("11,234 ft");
    expect(text).toContain("Zone: Grand Mesa, Colorado Avalanche Information Center");
    expect(text).toContain("Danger today: 3 Considerable");
    expect(text).toContain("Open forecast");
    expect(text).toContain("Save");
    expect(lookup).not.toHaveBeenCalled();
    expect(page.scrolls).toEqual([]);
  });

  it("GivenThePointItselfIsPressedOnTheBaseMap_ThenNothingHappens", async () => {
    await show(map);
    await act(async () => base.onPin("point"));
    expect(card()).toBeUndefined();
    expect(page.scrolls).toEqual([]);
  });

  describe("a finger or a mouse near a pin on the plain map (MEDI-650)", () => {
    const FRAME = { left: 0, top: 0, width: 420, height: 420 };
    const { pins, first } = nearbyMap(HERE, "Grand Mesa", stations, places, []);
    /** Where the pin with this name is drawn, in the browser's window. */
    const middle = (name: string) => {
      const at = project(pins.find((p) => p.about.startsWith(name))!);
      const units = unitsPerPixel(first, FRAME);
      return { x: (at.x - first.x) / units + 210, y: (at.y - first.y) / units + 210 };
    };
    const svg = () =>
      Object.assign(
        all((n) => n.nodeName === "svg" && n.attributes.get("role") === "application")[0]!,
        { getBoundingClientRect: () => FRAME },
      );
    /** A press that starts `away` px left of a pin's middle and ends `slide` px lower. */
    async function press(pointerType: string, name: string, away: number, slide = 0) {
      const { x, y } = middle(name);
      const fields = { pointerType, pointerId: 1, button: 0, clientX: x - away };
      const target = svg();
      await page.send("pointerdown", target, { ...fields, clientY: y });
      if (slide) await page.send("pointermove", target, { ...fields, clientY: y + slide });
      await page.send("pointerup", target, { ...fields, clientY: y + slide });
      await page.send("click", target, { ...fields, clientY: y + slide });
    }
    beforeEach(async () => {
      lookup.mockReset();
      lookup.mockResolvedValue({ ok: false, failure: "unavailable" });
      await show(map);
    });

    it("GivenATouch21PxFromAStation_ThenThePageScrollsToItsRowOnce", async () => {
      await press("touch", "Made Up Creek", 21);
      expect(page.scrolls.map((s) => s.on)).toEqual(["station-5678"]);
      expect(card()).toBeUndefined();
    });

    it("GivenATouch21PxFromAPlace_ThenItsCardOpensWithNoRequest", async () => {
      await press("touch", "Invented Peak", 21);
      expect(card()!.textContent).toContain("Invented Peak");
      expect(lookup).not.toHaveBeenCalled();
    });

    it.each([
      ["a mouse as near", "mouse", 21],
      ["a finger farther away", "touch", 23],
    ])("Given %s_ThenThePointItselfIsLookedUp", async (_name, pointerType, away) => {
      await press(pointerType, "Made Up Creek", away);
      expect(lookup).toHaveBeenCalledTimes(1);
      expect(page.scrolls).toEqual([]);
    });

    it("GivenAFingerPansTheMapFromBesideAPin_ThenThatPinIsNotPressed", async () => {
      await press("touch", "Made Up Creek", 15, 10);
      expect(page.scrolls).toEqual([]);
      expect(lookup).not.toHaveBeenCalled();
    });

    it("GivenATouchOnOnePinsLabelButNearerAnotherPin_ThenTheNearerPinIsPressed", async () => {
      const { x, y } = middle("Made Up Creek");
      const at = { pointerType: "touch", pointerId: 1, button: 0, clientX: x, clientY: y };
      const target = pin("Invented Peak");
      svg();
      await page.send("pointerdown", target, at);
      await page.send("pointerup", target, at);
      await page.send("click", target, at);
      expect(page.scrolls.map((s) => s.on)).toEqual(["station-5678"]);
      expect(card()).toBeUndefined();
    });
  });

  it("GivenTheMapIsFarFromTheScreen_ThenItsScriptWaitsUntilItIsNear", async () => {
    let near: (entries: { isIntersecting: boolean }[]) => void = () => {};
    const disconnect = vi.fn();
    vi.stubGlobal(
      "IntersectionObserver",
      class {
        constructor(on: typeof near) {
          near = on;
        }
        observe() {}
        disconnect = disconnect;
      },
    );
    await show(map);
    near([{ isIntersecting: false }]);
    expect(base.attached).toBe(0);
    near([{ isIntersecting: true }]);
    expect(base.attached).toBe(1);
    expect(disconnect).toHaveBeenCalled();
  });
});
