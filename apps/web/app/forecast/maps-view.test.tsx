import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { toMapZones, toNearbyPlaces } from "../../lib/medi-api-client";
import { project, unitsPerPixel, type PlaceLookupResult } from "../areas/areas-map";
import type { SnowShown, SnowState } from "../areas/base-map";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import { firstView, type MapStation } from "./maps";
import MapsView from "./maps-view";
import type { NearbyPlacesResult } from "./nearby";
import { placesBody, zonesBody } from "./nearby-sample";

// The Maps view (MEDI-811) on the stand-in for the DOM, with the base map replaced by a recorder. The real
// map, its layout and its requests are in e2e/maps.spec.ts.

const base = vi.hoisted(() => ({
  snow: [] as unknown[],
  onState: (() => {}) as (state: "ready" | "failed") => void,
  on: {} as {
    onPin: (id: string) => void;
    onPick: (point: { latitude: number; longitude: number }) => void;
    onSnow: (state: string) => void;
    pageScrolls: boolean;
  },
}));
vi.mock("../areas/base-map", () => ({
  keepBaseMap: ({ onState }: { onState: (state: "ready" | "failed") => void }) => {
    base.onState = onState;
    return {
      attach: (_container: unknown, on: typeof base.on) => (base.on = on),
      setAreas: () => {},
      setPicked: () => {},
      setAvalanches: () => {},
      setSnow: (snow: SnowShown | null) => base.snow.push(snow),
      centre: () => {},
      zoom: () => false,
      detach: () => {},
    };
  },
}));
vi.mock("../areas/actions", () => ({
  sharedPlacesAction: vi.fn(),
  lookupPlaceAction: vi.fn(),
  addPlaceAction: vi.fn(),
  officialNearAction: vi.fn(),
  addNearbyAction: vi.fn(),
}));

const HERE = { latitude: 39.11539, longitude: -107.6584 };
const station = (id: string, name: string, miles: number, depth: number | null): MapStation => ({
  id,
  network: "SNOTEL",
  name,
  latitude: HERE.latitude + miles / 69,
  longitude: HERE.longitude,
  elevationFeet: 10_000,
  distanceMiles: miles,
  depthInches: depth,
  newSnow24hInches: 3,
  waterInches: null,
  date: "2026-12-29",
  url: `https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=${id}`,
});
const STATIONS = [
  station("1234", "Invented Mesa", 1.4, 44),
  station("5678", "Made Up Creek", 6, 30),
];
const snowBody = (depthInches: number | null, waterInches: number | null) => ({
  ok: true,
  snow: {
    depthInches,
    waterInches,
    depthValidAt: "2026-12-31T12:00:00Z",
    waterValidAt: "2026-12-31T12:00:00Z",
  },
});
const limited = { ok: false, failure: "rate_limited", retryAfterSeconds: 40 };
const places: NearbyPlacesResult = { ok: true, places: toNearbyPlaces(placesBody())! };

let page: FakePage;
let asked: string[];
let answers: { point: object; stations: object };
const lookup = vi.fn<() => Promise<PlaceLookupResult>>();
const loadPlaces = vi.fn<() => Promise<NearbyPlacesResult>>();
const replaceState = vi.fn();

beforeEach(async () => {
  page = await mountOnFakeDom();
  base.snow = [];
  asked = [];
  answers = {
    point: snowBody(34.25, 11.7),
    stations: { ok: true, stations: STATIONS, sourceFailed: false, attributions: ["A licence."] },
  };
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      asked.push(url);
      return Response.json(url.includes("/point?") ? answers.point : answers.stations);
    }),
  );
  vi.stubGlobal("location", {
    pathname: "/forecast",
    search: "?latitude=39.11539&longitude=-107.6584&view=maps",
    hash: "",
  });
  vi.stubGlobal("history", { replaceState });
  replaceState.mockReset();
  lookup.mockReset();
  lookup.mockResolvedValue({ ok: true, place: { name: "Mesa Lakes", elevationFeet: 10318 } });
  loadPlaces.mockReset();
  loadPlaces.mockResolvedValue(places);
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

const show = (query = "", point = HERE, loadedAt = "t1") =>
  act(async () =>
    page.root.render(
      <MapsView
        point={point}
        name="Grand Mesa"
        zone="America/Denver"
        query={query}
        loadedAt={loadedAt}
        zones={{ ok: true, ...toMapZones(zonesBody())! }}
        areas={[]}
        lookup={lookup}
        loadPlaces={loadPlaces}
        save={async (state) => state}
      />,
    ),
  );
const all = (test: (node: FakeNode) => boolean) => page.container.all(test);
const button = (label: string) =>
  all((n) => n.nodeName === "button" && n.textContent.startsWith(label))[0]!;
const text = () => page.container.textContent;
const cards = () => all((n) => n.attributes.get("class") === "map-card");
const pin = (label: string) =>
  all((n) => n.nodeName === "g" && (n.attributes.get("aria-label") ?? "").startsWith(label))[0]!;
const pressed = () =>
  all((n) => n.nodeName === "button" && n.attributes.get("aria-pressed") === "true").map(
    (n) => n.textContent,
  );

describe("the Maps view where NOAA has data", () => {
  it("GivenItOpens_ThenSnowDepthItsDateAndTheAreasOwnCardBesideTheNearStation", async () => {
    await show();
    await act(async () => base.onState("ready"));
    await act(async () => base.on.onSnow("shown" satisfies SnowState));
    expect(base.on.pageScrolls).toBe(true);
    expect(base.snow.at(-1)).toEqual({ layer: "depth", attempt: 0 });
    expect(pressed()).toEqual(["Snow depth"]);
    expect(cards()).toHaveLength(1);
    const card = cards()[0]!.textContent;
    expect(card).toContain("NOAA estimates 34″ of snow on the ground.");
    expect(card).toContain("Water in it: 11.7″.");
    expect(card).toContain("Invented Mesa SNOTEL, 1.4 miles away, measured 44″ on Tue, Dec 29.");
    expect(card).toContain("Danger today: 3 Considerable");
    expect(text()).toContain("on a 1 km grid, for Thu, Dec 31, 5:00 AM MST");
    expect(text()).toContain("Often lower than nearby stations.");
    expect(text()).toContain("A licence.");
    expect(text()).not.toContain("Loading");
    expect(asked).toEqual([
      "/forecast/maps/point?latitude=39.11539&longitude=-107.6584",
      "/forecast/maps/stations?latitude=39.11539&longitude=-107.6584",
    ]);
    expect(loadPlaces).not.toHaveBeenCalled();
  });

  it("GivenAnotherBackground_ThenTheSnowTheKeyAndTheAddressChangeTogether", async () => {
    await show();
    await page.press(button("Snow water"));
    expect(base.snow.at(-1)).toEqual({ layer: "water", attempt: 0 });
    expect(text()).toContain("Less water on the left");
    const address = () => replaceState.mock.lastCall![2] as string;
    expect(address()).toBe(
      "/forecast?latitude=39.11539&longitude=-107.6584&view=maps&map=water&show=stations",
    );
    await page.press(button("Danger"));
    expect(base.snow.at(-1)).toBeNull();
    expect(text()).toContain("3 Considerable");
    expect(text()).not.toContain("Estimated by NOAA");
    expect(address()).toContain("map=danger");
    expect(asked).toHaveLength(2);
  });

  it("GivenThePlacesSwitchInTheAddress_ThenThePlacesAreAskedForOnceAndShown_WithNoStations", async () => {
    await show("show=places");
    expect(loadPlaces).toHaveBeenCalledTimes(1);
    expect(pin("Invented Peak")).toBeDefined();
    expect(pin("Invented Mesa")).toBeUndefined();
    // Its depth still stands beside NOAA's.
    expect(cards()[0]!.textContent).toContain("measured 44″");
  });

  it("GivenAPressOnAPlace_ThenOneLookupAndNoaasNumbersThere_AndCloseBringsTheAreasCardBack", async () => {
    await show();
    await act(async () => base.on.onPick({ latitude: 39.2, longitude: -107.7 }));
    expect(lookup).toHaveBeenCalledTimes(1);
    expect(asked.at(-1)).toBe("/forecast/maps/point?latitude=39.2&longitude=-107.7");
    expect(cards()).toHaveLength(1);
    const card = cards()[0]!.textContent;
    for (const part of ["Mesa Lakes", "10,318 ft", "34″", "11.7″", "Zone: ", "Danger today: "]) {
      expect(card).toContain(part);
    }
    expect(card).toContain("Open forecast");
    expect(card).toContain("Save");
    await page.press(button("Close"));
    expect(cards()[0]!.textContent).toContain("Grand Mesa");
  });

  it.each([
    ["the plain map", () => page.press(pin("Made Up Creek"))],
    ["the base map", () => act(async () => base.on.onPin("station:5678"))],
    ["the list", () => page.press(button("Made Up Creek"))],
  ])("GivenAStationIsPressedOn %s_ThenItsCardTakesAPlacesPlace", async (_name, go) => {
    await show();
    await act(async () => base.on.onPick({ latitude: 39.2, longitude: -107.7 }));
    await go();
    expect(cards()).toHaveLength(1);
    const card = cards()[0]!;
    expect(card.textContent).toContain("Made Up Creek SNOTEL");
    for (const part of ["30″", "3″", "no data", "10,000 ft", "Tue, Dec 29"]) {
      expect(card.textContent).toContain(part);
    }
    expect(card.all((n) => n.nodeName === "a")[0]!.attributes.get("href")).toMatch(/sitenum=5678$/);
  });

  it("GivenThePageIsLoadedAgain_ThenTheMapAsksAgainWithTheOldNumbersUpMeanwhile", async () => {
    await show();
    let answer: (response: Response) => void = () => {};
    vi.stubGlobal("fetch", () => new Promise<Response>((resolve) => (answer = resolve)));
    await show("", HERE, "t2");
    expect(cards()[0]!.textContent).toContain("34″");
    await act(async () => answer(Response.json(answers.stations)));
    expect(cards()[0]!.textContent).toContain("34″");
  });
});

describe("the Maps view when something is missing", () => {
  it("GivenNoDataAtThePoint_ThenItSaysSo_OpensOnDangerAndStillShowsStations", async () => {
    answers.point = snowBody(null, null);
    await show();
    expect(text()).toContain("NOAA's snow map has no data for this place.");
    expect(pressed()).toEqual(["Danger"]);
    for (const name of ["Snow depth", "Snow water"]) {
      expect(button(name).attributes.has("disabled")).toBe(true);
    }
    expect(base.snow.at(-1)).toBeNull();
    expect(cards()[0]!.textContent).toContain("NOAA has no snow data here.");
    expect(pin("Invented Mesa")).toBeDefined();
  });

  it("GivenAnAreaInAlaska_ThenTooFarNorth_WithoutAskingNoaaAnything", async () => {
    await show("map=water", { latitude: 61.2, longitude: -149.9 });
    expect(text()).toContain("NOAA's snow map doesn't reach this far north.");
    expect(pressed()).toEqual(["Danger"]);
    expect(asked.map((url) => url.split("?")[0])).toEqual(["/forecast/maps/stations"]);
    expect(base.snow).toEqual([null]);
  });

  it("GivenTheDetailedMapFails_ThenDangerOnThePlainMapAndWhySnowIsOff", async () => {
    await show();
    expect(all((n) => n.attributes.get("class") === "map-zone danger-3")).toHaveLength(0);
    await act(async () => base.onState("failed"));
    expect(text()).toContain("the plain map is shown");
    expect(text()).toContain("they are drawn on the detailed map");
    expect(pressed()).toEqual(["Danger"]);
    expect(all((n) => n.attributes.get("class") === "map-zone danger-3")).toHaveLength(1);
  });

  it("GivenTilesThatFail_ThenItSaysAGapIsntBareGround_AndTryAgainAsksAgain", async () => {
    await show();
    await act(async () => base.onState("ready"));
    await act(async () => base.on.onSnow("loading"));
    expect(text()).toContain("Loading NOAA's snow map.");
    await act(async () => base.on.onSnow("failed"));
    expect(text()).toContain("Bare map doesn't mean no snow there.");
    await page.press(button("Try again"));
    expect(base.snow.at(-1)).toEqual({ layer: "depth", attempt: 1 });
    await act(async () => base.on.onSnow("rate_limited"));
    expect(text()).toContain("too many requests");
  });

  it("GivenTheLimit_ThenEachPartSaysHowLongToWait_AndTryAgainAsksAgain", async () => {
    answers = { point: limited, stations: limited };
    await show();
    expect(text().match(/Try again in 40 seconds/g)!.length).toBeGreaterThanOrEqual(2);
    answers.point = snowBody(0, 0);
    await page.press(button("Try again"));
    expect(cards()[0]!.textContent).toContain("no snow on the ground");
  });
});

describe("a finger or a mouse near a pin on the plain map (MEDI-650)", () => {
  const FRAME = { left: 0, top: 0, width: 420, height: 420 };
  const first = firstView(HERE);
  const middle = (at: { latitude: number; longitude: number }) => {
    const { x, y } = project(at);
    const units = unitsPerPixel(first, FRAME);
    return { x: (x - first.x) / units + 210, y: (y - first.y) / units + 210 };
  };
  const svg = () =>
    Object.assign(
      all((n) => n.nodeName === "svg" && n.attributes.get("role") === "application")[0]!,
      { getBoundingClientRect: () => FRAME },
    );
  /** A press that starts `away` px left of the far station and ends `slide` px lower. */
  async function press(pointerType: string, away: number, slide = 0) {
    const { x, y } = middle(STATIONS[1]!);
    const fields = { pointerType, pointerId: 1, button: 0, clientX: x - away };
    const target = svg();
    await page.send("pointerdown", target, { ...fields, clientY: y });
    if (slide) await page.send("pointermove", target, { ...fields, clientY: y + slide });
    await page.send("pointerup", target, { ...fields, clientY: y + slide });
    await page.send("click", target, { ...fields, clientY: y + slide });
  }
  beforeEach(() => show());
  const open = () => cards()[0]!.textContent;

  it("GivenATouch21PxFromAStation_ThenItsCardOpensWithNoLookup", async () => {
    await press("touch", 21);
    expect(open()).toContain("Made Up Creek SNOTEL");
    expect(lookup).not.toHaveBeenCalled();
  });

  it.each([
    ["a mouse as near", "mouse", 21],
    ["a finger farther away", "touch", 23],
  ])("Given %s_ThenThePointItselfIsLookedUp", async (_name, pointerType, away) => {
    await press(pointerType, away);
    expect(lookup).toHaveBeenCalledTimes(1);
    expect(open()).toContain("Mesa Lakes");
  });

  it("GivenAFingerPansTheMapFromBesideAPin_ThenThatPinIsNotPressed", async () => {
    await press("touch", 15, 10);
    expect(open()).toContain("Grand Mesa");
    expect(lookup).not.toHaveBeenCalled();
  });

  it("GivenATouchOnOnePinsLabelButNearerAnotherPin_ThenTheNearerPinIsPressed", async () => {
    const { x, y } = middle(STATIONS[1]!);
    const at = { pointerType: "touch", pointerId: 1, button: 0, clientX: x, clientY: y };
    const target = pin("Invented Mesa");
    svg();
    for (const type of ["pointerdown", "pointerup", "click"]) await page.send(type, target, at);
    expect(open()).toContain("Made Up Creek SNOTEL");
  });
});
