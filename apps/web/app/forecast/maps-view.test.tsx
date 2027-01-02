import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AccountUnits } from "../../components/account-units";
import {
  toAvalancheMap,
  toMapStations,
  toMapZones,
  toNearbyPlaces,
  toSnowPoint,
} from "../../lib/medi-api-client";
import type { PlaceLookupResult } from "../areas/areas-map";
import { NONE_REPORTED, type AreaInView } from "../areas/avalanche-layer";
import type { AvalancheMarks } from "../areas/avalanche-layer-style";
import { STILL_MS } from "../areas/avalanche-layer-view";
import { avalanche, fieldReport, fieldReports, mapBody } from "../areas/avalanche-sample";
import { APPROXIMATE, NO_REPORTS } from "../areas/field-reports";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import type { SnowPictures, StylePin } from "../areas/map-style";
import { choicesFrom } from "./maps";
import { mapStationsBody, snowPointBody } from "./maps-sample";
import { MapsView } from "./maps-view";
import type { NearbyPlacesResult } from "./nearby";
import { placesBody, zonesBody } from "./nearby-sample";

// The Maps view's choices, presses and states (MEDI-811), on the stand-in for the DOM. The base map is a
// recorder here; its own test is base-map-drawing.test.ts, and the browser tests draw the real one.

const base = vi.hoisted(() => ({
  on: {} as Record<string, (...given: never[]) => void>,
  options: {} as Record<string, unknown>,
  state: (() => {}) as (state: "ready" | "failed") => void,
  snow: null as { tiles: string } | null,
  zones: 0,
  pins: [] as { id: string; snow?: string }[],
  marks: null as unknown,
}));
vi.mock("../areas/base-map", () => ({
  keepBaseMap: ({ onState }: { onState: typeof base.state }) => ({
    attach: (_container: unknown, options: typeof base.on) => {
      base.on = options;
      base.options = options;
      base.state = onState;
    },
    setAreas: (zones: unknown[], pins: StylePin[]) => {
      base.zones = zones.length;
      base.pins = pins;
    },
    setSnow: (snow: SnowPictures | null) => (base.snow = snow),
    setPicked: () => {},
    setAvalanches: (marks: unknown) => (base.marks = marks),
    centre: () => {},
    zoom: () => false,
    detach: () => {},
  }),
}));
vi.mock("../areas/actions", () => ({
  sharedPlacesAction: vi.fn(),
  lookupPlaceAction: vi.fn(),
  addPlaceAction: vi.fn(),
  officialNearAction: vi.fn(),
  addNearbyAction: vi.fn(),
}));

const HERE = { latitude: 39.11539, longitude: -107.6584 };
const ok = (body: object) => ({ ok: true, ...body });
const point = (change: object = {}) => ok({ point: toSnowPoint(snowPointBody(change)) });
const stations = () => ok(toMapStations(mapStationsBody())!);
const reported = (...of: Parameters<typeof mapBody>) => ok({ map: toAvalancheMap(mapBody(...of)) });
const LIMITED = { ok: false, failure: "rate_limited", retryAfterSeconds: 40 };
const NO_DATA = { depthInches: null, waterInches: null };

let page: FakePage;
let asked: string[] = [];
let answers: { point: (url: URL) => object; stations: () => object; avalanches: () => object };
const replaced = vi.fn<(state: unknown, title: string, address: string) => void>();
const lookup = vi.fn<() => Promise<PlaceLookupResult>>();
const loadPlaces = vi.fn<() => Promise<NearbyPlacesResult>>();

beforeEach(async () => {
  page = await mountOnFakeDom();
  asked = [];
  answers = { point: () => point(), stations, avalanches: () => reported() };
  replaced.mockReset();
  lookup.mockReset();
  lookup.mockResolvedValue({ ok: true, place: { name: "Mesa Lakes", elevationFeet: 10_318 } });
  loadPlaces.mockReset();
  loadPlaces.mockResolvedValue({ ok: true, places: toNearbyPlaces(placesBody())! });
  Object.assign(base, { snow: null, zones: 0, pins: [], marks: null });
  const address = { pathname: "/forecast", search: "?latitude=1&view=maps", hash: "" };
  vi.stubGlobal("location", { ...address, origin: "http://medi", assign: vi.fn() });
  vi.stubGlobal("history", { replaceState: replaced });
  vi.stubGlobal("fetch", async (url: string) => {
    asked.push(url);
    const at = new URL(url, "http://medi");
    const body =
      at.pathname === "/areas/avalanches"
        ? answers.avalanches()
        : at.pathname.endsWith("/stations")
          ? answers.stations()
          : answers.point(at);
    return new Response(JSON.stringify(body));
  });
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

const view = (query = "", change: Partial<Parameters<typeof MapsView>[0]> = {}) => (
  <MapsView
    point={HERE}
    name="Grand Mesa"
    elevationFeet={10_536}
    zone="America/Denver"
    zones={{ ok: true, ...toMapZones(zonesBody())! }}
    areas={[]}
    otherMaps={[{ text: "NOAA's snow map, nohrsc.noaa.gov", url: "https://www.nohrsc.noaa.gov/" }]}
    reports={{ text: "CAIC field reports", url: "https://avalanche.state.co.us/observations" }}
    areasMapHref="/areas?latitude=39.11539&longitude=-107.6584"
    first={choicesFrom(query)}
    loadedAt="1"
    lookup={lookup}
    loadPlaces={loadPlaces}
    save={async (state) => state}
    {...change}
  />
);
const inMetric = (...of: Parameters<typeof view>) => (
  <AccountUnits units="metric">{view(...of)}</AccountUnits>
);
const show = async (...of: Parameters<typeof view>) => {
  await act(async () => page.root.render(view(...of)));
  await act(async () => base.state("ready"));
};
const all = (test: (node: FakeNode) => boolean) => page.container.all(test);
const text = () => page.container.textContent;
const hasClass = (name: string) => (n: FakeNode) =>
  (n.attributes.get("class") ?? "").split(" ").includes(name);
const card = () => {
  const cards = all(hasClass("map-card"));
  expect(cards).toHaveLength(1);
  return cards[0]!;
};
const button = (label: string, within: FakeNode = page.container) =>
  within.all((n) => n.nodeName === "button" && n.textContent.startsWith(label))[0]!;
/** A radio button or a checkbox by its words; its state is a property, as in a browser. */
const input = (label: string) =>
  all((n) => n.nodeName === "label" && n.textContent === label)[0]!.all(
    (n) => n.nodeName === "input",
  )[0] as FakeNode & { checked: boolean };
const isOff = (label: string) => input(label).attributes.has("disabled");
const turn = (label: string, checked = true) =>
  page.send("click", Object.assign(input(label), { checked }));
const lastAddress = () => new URL(replaced.mock.calls.at(-1)![2], "http://medi").searchParams;
const pressBase = (name: "onPin" | "onPick", given: unknown) =>
  act(async () => base.on[name]!(given as never));

describe("the Maps view as it opens", () => {
  it("GivenNoaaHasData_ThenSnowDepthTheStationsTheKeyAndTheAnalysissDate", async () => {
    await show();
    expect(text()).toContain("On a phone, use two fingers to move the map.");
    expect(base.snow!.tiles).toContain(
      "http://medi/forecast/maps/snow/depth/{z}/{x}/{y}?at=2026-12-31",
    );
    expect(base.zones).toBe(0);
    expect(base.pins.map(({ id, snow }) => [id, snow])).toEqual([
      ["point", undefined],
      ["station:1234", "44″"],
      ["station:5678", "30″"],
      ["station:9012", ""],
    ]);
    expect(text()).toContain("Snow depth, inches.");
    expect(all(hasClass("snow-key"))[0]!.textContent).toContain("0.390.39 to 222 to 3.9");
    expect(text()).toContain(
      "Estimated by NOAA's daily snow analysis on a 1 km grid, for Thu, Dec 31, 5:00 AM MST",
    );
    expect(text()).toContain("Often lower than nearby stations.");
    expect(text()).toContain("Other mapsNOAA's snow map, nohrsc.noaa.gov");
    expect(replaced).not.toHaveBeenCalled();
  });

  it("GivenTheFirstCard_ThenTheAreasOwnSnowTheStationBesideItTheZoneAndTheDanger", async () => {
    await show();
    const words = card().textContent;
    for (const part of [
      "Grand Mesa",
      "10,536 ft",
      "34″ of snow, holding 11.7″ of water",
      "Measured at Invented Mesa SNOTEL, 1.4 miles away: 44″ on Wed, Dec 30.",
      "Zone: Grand Mesa, Colorado Avalanche Information Center",
      "Danger today: 3 Considerable",
      "Open forecast",
      "Save",
    ]) {
      expect(words).toContain(part);
    }
  });

  it("GivenItOpens_ThenOneRequestForThePointAndOneForTheStations_AndNoneForPlaces", async () => {
    await show();
    expect(asked.map((url) => url.split("?")[0]).sort()).toEqual([
      "/forecast/maps/point",
      "/forecast/maps/stations",
    ]);
    expect(loadPlaces).not.toHaveBeenCalled();
    // The page's data is loaded again: so is this.
    await act(async () => page.root.render(view("", { loadedAt: "2" })));
    expect(asked).toHaveLength(4);
  });

  it("GivenAPhone_ThenOneFingerScrollsThePagePastTheMap_AndItStopsWhereTheSnowDoes", async () => {
    await show();
    expect(base.options).toMatchObject({ pageScrolls: true, minZoom: 5 });
    const frame = all(hasClass("map-frame"))[0]!;
    expect(hasClass("map-frame-scrolls")(frame)).toBe(true);
  });

  it("GivenMetric_ThenTheKeyTheCardAndTheSquaresAreInCentimetres", async () => {
    await act(async () => page.root.render(inMetric()));
    await act(async () => base.state("ready"));
    expect(text()).toContain("Snow depth, centimetres.");
    expect(card().textContent).toContain("87 cm of snow, holding 298 mm of water");
    expect(base.pins[1]!.snow).toBe("112 cm");
    expect(card().textContent).toContain("3,211 m");
    expect(card().textContent).not.toContain(" ft");
    // A pressed place, then a saved area's pin.
    await pressBase("onPick", { latitude: 39.2, longitude: -107.5 });
    expect(card().textContent).toContain("3,145 m");
    const lakes = {
      id: "a1",
      name: "Lakes",
      placeName: "Mesa Lakes",
      createdAt: "2026-12-01T00:00:00Z",
    };
    const away = { latitude: 39.05, longitude: -108.05 };
    await act(async () =>
      page.root.render(
        inMetric("", {
          areas: [{ ...lakes, ...away, elevations: [{ label: "Top", feet: 10_000 }] }],
        }),
      ),
    );
    await pressBase("onPin", "area:a1");
    expect(card().textContent).toContain("3,048 m");
  });
});

describe("the choices", () => {
  it("GivenSnowWaterThenDanger_ThenTheBackgroundTheKeyAndTheAddressChangeTogether", async () => {
    await show();
    await turn("Snow water");
    // Each map has its own time.
    expect(base.snow!.tiles).toContain("/water/{z}/{x}/{y}?at=2026-12-30");
    expect(text()).toContain("Snow water, inches.");
    expect(text()).toContain("for Wed, Dec 30, 5:00 AM MST");
    expect(lastAddress().get("map")).toBe("water");
    expect(lastAddress().get("view")).toBe("maps");

    await turn("Danger");
    expect(base.snow).toBeNull();
    expect(base.zones).toBe(2);
    expect(all(hasClass("snow-key"))).toEqual([]);
    expect(text()).toContain("3 Considerable");
    expect(text()).not.toContain("Estimated by NOAA");
    expect(lastAddress().get("map")).toBe("danger");
  });

  it("GivenALinkWithChoices_ThenTheSameMapOpens", async () => {
    await show("map=water&stations=off&places=on");
    expect(base.snow!.tiles).toContain("/water/");
    expect(base.pins.map(({ id }) => id)).toEqual(["point", "place:0", "place:1"]);
    expect(loadPlaces).toHaveBeenCalledTimes(1);
  });

  it("GivenTheSwitches_ThenTheSquaresGoAndThePlacesCome_WithOneRequestTheFirstTime", async () => {
    await show();
    await turn("Stations", false);
    expect(base.pins.map(({ id }) => id)).toEqual(["point"]);
    expect(lastAddress().get("stations")).toBe("off");
    await turn("Places");
    expect(base.pins.map(({ id }) => id)).toEqual(["point", "place:0", "place:1"]);
    expect(text()).toContain("OpenStreetMap");
    await turn("Places", false);
    await turn("Places");
    expect(loadPlaces).toHaveBeenCalledTimes(1);
  });
});

describe("a press on the map", () => {
  it("GivenAStation_ThenItsMeasurementsDateAndLink_AndEscapeGoesBackToTheArea", async () => {
    await show();
    await pressBase("onPin", "station:5678");
    const words = card().textContent;
    for (const part of ["Made Up Creek SNOTEL", "30″", "12.4″", "10,000 ft", "Wed, Dec 30"]) {
      expect(words).toContain(part);
    }
    expect(words).toContain("New, 24 hours—no data");
    const link = card().all((n) => n.nodeName === "a")[0]!;
    expect(link.attributes.get("href")).toContain("sitenum=5678");
    await page.send("keydown", card(), { key: "Escape" });
    expect(card().textContent).toContain("Grand Mesa");
  });

  it("GivenAnyOtherPlace_ThenNoaasSnowThereWithTheZoneDangerOpenForecastAndSave", async () => {
    await show();
    answers.point = (url) =>
      point(url.searchParams.get("latitude") === "39.2" ? { depthInches: 50 } : {});
    await pressBase("onPick", { latitude: 39.2, longitude: -107.5 });
    const words = card().textContent;
    for (const part of [
      "Mesa Lakes",
      "50″ of snow, holding 11.7″ of water",
      "Zone: Grand Mesa",
      "Danger today: 3 Considerable",
      "Open forecast",
      "Save",
    ]) {
      expect(words).toContain(part);
    }
    expect(lookup).toHaveBeenCalledTimes(1);
    expect(asked.filter((url) => url.startsWith("/forecast/maps/point"))).toHaveLength(2);
  });

  it("GivenAPlacesCard_WhenAStationThenTheAreaIsPressed_ThenOneCardShowsEachTime", async () => {
    await show();
    await pressBase("onPick", { latitude: 39.2, longitude: -107.5 });
    await pressBase("onPin", "station:1234");
    expect(card().textContent).toContain("Invented Mesa SNOTEL");
    await pressBase("onPin", "point");
    expect(card().textContent).toContain("Measured at Invented Mesa SNOTEL");
  });

  it("GivenNoaaHasNothingThereOrFails_ThenTheCardSaysWhich_NeverNoSnow", async () => {
    await show();
    answers.point = () => point(NO_DATA);
    await pressBase("onPick", { latitude: 39.2, longitude: -107.5 });
    expect(card().textContent).toContain("NOAA has no snow data at this place.");
    answers.point = () => ({ ok: false });
    await pressBase("onPick", { latitude: 39.3, longitude: -107.5 });
    expect(card().textContent).toContain("NOAA's snow here didn't load.");
    answers.point = () => LIMITED;
    await pressBase("onPick", { latitude: 39.4, longitude: -107.5 });
    expect(card().textContent).toContain("Try again in 40 seconds");
  });

  it("GivenTheListOfStations_ThenAKeyboardOpensTheSameCard", async () => {
    await show();
    const list = all(hasClass("maps-stations"))[0]!;
    expect(list.textContent).toContain("List of these stations (3)");
    await page.press(button("Quiet Park", list));
    expect(card().textContent).toContain("Quiet Park SNOTEL");
    expect(card().textContent).toContain("Depth—no data");
  });
});

describe("the reported avalanches (MEDI-812) and field reports (MEDI-813)", () => {
  const AREA: AreaInView = { west: -108, south: 39, east: -107, north: 39.3, widthPx: 420 };
  beforeEach(() => vi.useFakeTimers({ now: new Date("2026-12-31T20:00:00Z") }));
  afterEach(() => vi.useRealTimers());

  const stops = async (area: AreaInView = AREA) => {
    await act(async () => base.on.onArea!(area as never));
    await act(async () => void (await vi.advanceTimersByTimeAsync(STILL_MS)));
  };
  const moves = () => act(async () => base.on.onArea!(null as never));
  const sent = () =>
    asked
      .filter((url) => url.startsWith("/areas/avalanches"))
      .map((url) => Object.fromEntries(new URL(url, "http://medi").searchParams));
  const marks = () => base.marks as AvalancheMarks | null;
  const range = (value: string) => {
    const field = all((n) => n.attributes.get("aria-label") === "Time range")[0]!;
    for (const option of (field as unknown as { options: FakeNode[] }).options) {
      (option as unknown as { selected: boolean }).selected =
        option.attributes.get("value") === value;
    }
    return page.send("change", Object.assign(field, { value }));
  };
  const link = (words: string) =>
    all((n) => n.nodeName === "a" && n.textContent === words)[0]?.attributes.get("href");

  it("GivenMapsOpens_ThenItAsksForTheLast30DaysOnceTheMapStops_AndDrawsRingedDotsWithTheKey", async () => {
    await show();
    expect(input("Avalanches").checked).toBe(true);
    expect(sent()).toEqual([]);
    await stops();
    expect(sent()).toEqual([
      {
        west: "-108",
        south: "39",
        east: "-107",
        north: "39.3",
        from: "2026-12-01",
        to: "2026-12-31",
      },
    ]);
    expect(marks()).toMatchObject({ ringed: true, avalanches: [{ id: "r1.1" }] });
    for (const words of [
      "1 avalanche reported in this view in the last 30 days.",
      "Other or not reported",
      "Size 3",
      "List of these avalanches",
      "Counts only what was reported to",
      "Medi may not have every report.",
    ]) {
      expect(text()).toContain(words);
    }
    expect(text()).not.toContain("Filters");
    expect(text()).not.toContain("Pattern of");
    expect(link("CAIC field reports")).toBe("https://avalanche.state.co.us/observations");
    expect(link("All seasons and filters")).toBe("/areas?latitude=39.11539&longitude=-107.6584");
    // The map moves: nothing is asked until it has stood still.
    await moves();
    expect(sent()).toHaveLength(1);
    await stops({ ...AREA, west: -109 });
    expect(sent().map(({ west }) => west)).toEqual(["-108", "-109"]);
  });

  it("GivenThePagesDataIsLoadedAgain_WhenTheMapHasNotMoved_ThenTheAvalanchesAreAskedAgain", async () => {
    answers.avalanches = () => reported([]);
    await show();
    await stops();
    expect(text()).toContain(NONE_REPORTED);
    answers.avalanches = () => reported([avalanche()]);
    await act(async () => page.root.render(view("", { loadedAt: "2" })));
    expect(sent()).toHaveLength(2);
    expect(sent()[1]).toEqual(sent()[0]);
    expect(marks()).toMatchObject({ avalanches: [{ id: "r1.1" }] });
    expect(text()).toContain("1 avalanche reported in this view in the last 30 days.");
    // The same data again asks nothing.
    await act(async () => page.root.render(view("", { loadedAt: "2" })));
    expect(sent()).toHaveLength(2);
  });

  it("GivenTheDataIsLoadedAgain_WhenAnAnswerIsStillOnItsWay_ThenTheNewOneIsTheOneShown", async () => {
    await show();
    const fetched = globalThis.fetch;
    const waiting: (() => void)[] = [];
    vi.stubGlobal("fetch", async (url: string) => {
      const answer = await fetched(url);
      if (url.startsWith("/areas/avalanches")) await new Promise<void>((go) => waiting.push(go));
      return answer;
    });
    await stops();
    await act(async () => page.root.render(view("", { loadedAt: "2" })));
    expect(sent()).toHaveLength(2);
    await act(async () => waiting.forEach((go) => go()));
    expect(text()).toContain("1 avalanche reported in this view in the last 30 days.");
  });

  it("GivenARange_ThenTheMapAndTheAddressChange", async () => {
    await show();
    await stops();
    await range("7");
    expect(sent().at(-1)!.from).toBe("2026-12-24");
    expect(lastAddress().get("range")).toBe("7");
    await range("season");
    expect(sent().at(-1)!.from).toBe("2026-10-01");
    expect(text()).toContain("reported in this view this season.");
    await range("30");
    expect(lastAddress().get("range")).toBeNull();
  });

  it("GivenAvalanchesOff_ThenTheDotsGo_AndNoAvalancheRequestIsMade", async () => {
    await show();
    await stops();
    await turn("Avalanches", false);
    expect(lastAddress().get("avalanches")).toBe("off");
    expect(marks()).toBeNull();
    await moves();
    await stops({ ...AREA, west: -109 });
    expect(sent()).toHaveLength(1);
    for (const words of ["Last 30 days", "Other or not reported", "All seasons and filters"]) {
      expect(text()).not.toContain(words);
    }
    await turn("Avalanches");
    expect(sent()).toHaveLength(2);
  });

  it("GivenALinkWithAvalanchesOff_ThenNoRequestAtAll", async () => {
    await show("avalanches=off");
    await stops();
    expect(sent()).toEqual([]);
  });

  it("GivenNoneReturned_ThenItSaysItDoesNotMeanNoneHappened", async () => {
    answers.avalanches = () => reported([]);
    await show();
    await stops();
    expect(text()).toContain(NONE_REPORTED);
    expect(text()).toContain("Medi may not have every report.");
  });

  it("GivenADotAndAStation_ThenOneCardShowsAtATime_AndEscapeClosesIt", async () => {
    answers.avalanches = () => reported([avalanche()]);
    await show();
    await stops();
    await pressBase("onPin", "station:1234");
    await act(async () => base.on.onAvalanche!("r1.1" as never));
    expect(card().textContent).toContain("Avalanche on Thu, Dec 24, 2026");
    expect(marks()!.chosen).toBe("r1.1");
    await pressBase("onPin", "station:1234");
    expect(card().textContent).toContain("Invented Mesa SNOTEL");
    expect(marks()!.chosen).toBeNull();
    // From the two lists: each card takes the other's place.
    await page.press(button("Thu, Dec 24, 2026"));
    expect(card().textContent).toContain("Avalanche on");
    await page.press(button("Quiet Park", all(hasClass("maps-stations"))[0]!));
    expect(card().textContent).toContain("Quiet Park SNOTEL");
    await page.press(button("Thu, Dec 24, 2026"));
    await page.send("keydown", card(), { key: "Escape" });
    expect(card().textContent).toContain("Grand Mesa");
  });

  const section = (label: string) =>
    all((n) => n.nodeName === "section" && n.attributes.get("aria-label") === label)[0];
  const openMark = (id: string) => act(async () => base.on.onAvalanche!(id as never));

  it("GivenFieldReportsOffAtFirst_ThenNoneAreAskedFor_AndOnceOnTheyComeWithTheAvalanches", async () => {
    await show();
    await stops();
    expect(input("Field reports").checked).toBe(false);
    expect(sent().map((query) => query.include)).toEqual([undefined]);
    expect(marks()!.fieldReports).toBeUndefined();
    expect(text()).not.toContain("Field report noting");

    const found = [fieldReport(), fieldReport({ id: "report-8", collapsing: true })];
    answers.avalanches = () =>
      reported([avalanche({ latitude: 39.2 })], { fieldReports: fieldReports(found) });
    await turn("Field reports");
    expect(lastAddress().get("reports")).toBe("on");
    expect(sent()).toHaveLength(2);
    expect(sent()[1]).toEqual({ ...sent()[0], include: "reports" });
    expect(marks()!.fieldReports!.reports.map(({ id }) => id)).toEqual(["report-7", "report-8"]);
    const words = section("Field reports")!.textContent;
    for (const part of [
      "2 field reports in this view in the last 30 days, 1 of them noting cracking or collapsing.",
      "on that avalanche's card",
      "Field report noting cracking or collapsing",
      "List of these field reports",
    ]) {
      expect(words).toContain(part);
    }

    // The two share the range.
    await range("7");
    expect(sent().at(-1)).toMatchObject({ from: "2026-12-24", include: "reports" });

    await turn("Field reports", false);
    expect(sent().at(-1)!.include).toBeUndefined();
    expect(marks()!.fieldReports).toBeUndefined();
    expect(section("Field reports")).toBeUndefined();
    await stops({ ...AREA, west: -109 });
    expect(sent().at(-1)!.include).toBeUndefined();
  });

  it("GivenGroupedAvalanches_ThenNothingSaysAReportIsOnAnAvalanchesCard", async () => {
    answers.avalanches = () => reported([], { grouped: true, fieldReports: fieldReports() });
    await show("reports=on");
    await stops();
    expect(text()).toContain("1 field report in this view in the last 30 days.");
    expect(text()).not.toContain("avalanche's card");
  });

  it("GivenOnlyFieldReports_ThenThoseAloneAreAskedFor_WithTheRangeTheSourcesAndTheCentersList", async () => {
    answers.avalanches = () => reported([], { fieldReports: fieldReports() });
    await show("avalanches=off&reports=on");
    await stops();
    expect(sent().map(({ include }) => include)).toEqual(["onlyReports"]);
    for (const words of ["Last 30 days", "Counts only what was reported to", "own list"]) {
      expect(text()).toContain(words);
    }
    for (const words of ["avalanche's card", "All seasons and filters", NONE_REPORTED]) {
      expect(text()).not.toContain(words);
    }
    // A report with an avalanche is asked for again, as the avalanche.
    await turn("Avalanches");
    expect(sent().at(-1)!.include).toBe("reports");
  });

  it("GivenAReport_WhenPressed_ThenItsDateDistanceSignsPlainTextAndTheOriginal", async () => {
    const script = "<script>alert(1)</script>\nWhumpf";
    const found = fieldReport({
      cracking: true,
      collapsing: true,
      sawAvalanche: true,
      text: script,
    });
    answers.avalanches = () => reported([], { fieldReports: fieldReports([found]) });
    await show("reports=on");
    await stops();
    await openMark("report-7");
    const words = card().textContent;
    for (const part of [
      "Field report on Sat, Dec 26, 2026",
      "3.3 miles from Grand Mesa",
      "Signs of instabilityCracking and collapsing",
      "AvalancheSaw one",
      script,
      "Reported to Colorado Avalanche Information Center.",
    ]) {
      expect(words).toContain(part);
    }
    expect(words).not.toContain(APPROXIMATE);
    expect(link("Original report")).toBe("https://avalanche.state.co.us/invented/report-7");
    expect(marks()!.chosen).toBe("report-7");
    await page.send("keydown", card(), { key: "Escape" });
    expect(card().textContent).toContain("Grand Mesa");
    // From the list, and then another place's card takes its place.
    await page.press(button("Sat, Dec 26, 2026", section("Field reports")));
    expect(card().textContent).toContain("Field report on");
    await pressBase("onPin", "station:1234");
    expect(card().textContent).toContain("Invented Mesa SNOTEL");
    // And back: closing the report's card doesn't bring the station's back.
    await page.press(button("Sat, Dec 26, 2026", section("Field reports")));
    await page.send("keydown", card(), { key: "Escape" });
    expect(card().textContent).toContain("Measured at Invented Mesa SNOTEL");
  });

  it("GivenReportsAtOneApproximatePlace_ThenTheCardSaysSo_AndStepsThroughThem", async () => {
    const hidden = { approximateLocation: true, noSigns: true };
    const found = [fieldReport(hidden), fieldReport({ ...hidden, id: "report-8", noSigns: false })];
    answers.avalanches = () => reported([], { fieldReports: fieldReports(found) });
    await show("reports=on");
    await stops();
    await openMark("report-7");
    expect(card().textContent).toContain(APPROXIMATE);
    expect(card().textContent).toContain("About 3.3 miles from Grand Mesa");
    expect(card().textContent).toContain("No cracking or collapsing");
    await page.press(button("Next here (1 of 2)"));
    expect(card().textContent).toContain("Signs of instabilityNot reported");
  });

  it("GivenAnAvalancheWithAReport_ThenItsCardHasTheReport_AndSaysNothingTwice", async () => {
    const own = { id: "report-1", approximateLocation: true, cracking: true };
    const slid = (change: object) => avalanche({ fieldReport: fieldReport({ ...own, ...change }) });
    answers.avalanches = () =>
      reported([slid({ text: "We dug a pit." })], { fieldReports: fieldReports([]) });
    await show("reports=on");
    await stops();
    expect(text()).toContain(NO_REPORTS);
    await openMark("r1.1");
    for (const part of ["Avalanche on Thu", "Field report on Sat", "Cracking", APPROXIMATE]) {
      expect(card().textContent).toContain(part);
    }
    expect(card().textContent).toContain("We dug a pit.");
    expect(link("Original field report")).toContain("report-7");

    // The same record: its words and its link are on the card once.
    const same = { text: "Cracked above us.…", url: avalanche().url };
    answers.avalanches = () => reported([slid(same)], { fieldReports: fieldReports([]) });
    await stops({ ...AREA, west: -109 });
    expect(card().textContent.split("Cracked above us.")).toHaveLength(2);
    expect(link("Original field report")).toBeUndefined();

    // Switched off, the card is the avalanche's alone, before the next answer is in.
    vi.stubGlobal("fetch", () => new Promise(() => {}));
    await turn("Field reports", false);
    expect(card().textContent).toContain("Avalanche on Thu");
    expect(card().textContent).not.toContain("Field report on");
  });

  it("GivenTooManyOrAFailure_ThenItSaysSo_AndOneTryAgainAsksAgain", async () => {
    const groups = [{ latitude: 39.1, longitude: -107.5, count: 700, unstable: 12 }];
    const many = { grouped: true, count: 700, reports: [], groups };
    answers.avalanches = () => reported([], { fieldReports: many });
    await show("reports=on");
    await stops();
    expect(text()).toContain("700 field reports in this view in the last 30 days, 12 of them");
    expect(text()).toContain("Each numbered diamond counts those around it");
    expect(marks()!.fieldReports!.circles).toMatchObject([
      { id: "report-group-0", count: 700, unstable: 12 },
    ]);

    answers.avalanches = () => LIMITED;
    await stops({ ...AREA, west: -109 });
    expect(all((n) => n.nodeName === "button" && n.textContent === "Try again")).toHaveLength(1);
    await turn("Avalanches", false);
    answers.avalanches = () => ({ ok: false });
    await stops({ ...AREA, west: -108.5 });
    expect(text()).toContain("Medi couldn't load the field reports.");
    answers.avalanches = () => reported([], { fieldReports: fieldReports() });
    await page.press(button("Try again"));
    expect(text()).toContain("1 field report in this view in the last 30 days.");
  });
});

describe("when the snow can't show", () => {
  it("GivenNoDataForTheArea_ThenItSaysSo_DangerShows_TheSnowIsOff_AndStationsStay", async () => {
    answers.point = () => point(NO_DATA);
    await show("map=water", { point: { latitude: 61.2, longitude: -149.9 } });
    expect(text()).toContain("NOAA's snow map doesn't reach this far north.");
    expect(base.snow).toBeNull();
    expect(base.zones).toBe(2);
    expect(input("Danger").checked).toBe(true);
    expect(["Snow depth", "Snow water", "Danger"].map(isOff)).toEqual([true, true, false]);
    expect(base.pins.filter(({ id }) => id.startsWith("station:"))).toHaveLength(3);
    expect(all(hasClass("snow-key"))).toEqual([]);
    expect(card().textContent).toContain("NOAA has no snow data at this place.");
  });

  it("GivenTheBaseMapCantLoad_ThenThePlainMapWithTheZones_AndWhyTheSnowIsOff", async () => {
    await act(async () => page.root.render(view()));
    await act(async () => {
      base.state("failed");
    });
    expect(text()).toContain("The background map couldn't load, so the plain map is shown.");
    expect(text()).toContain(
      "Snow depth and Snow water are off, because they need the background map.",
    );
    expect(isOff("Snow depth")).toBe(true);
    expect(all(hasClass("danger-3"))).toHaveLength(1);
    expect(all((n) => n.nodeName === "rect")).toHaveLength(3);
    // The plain map can't be moved with two fingers, so a phone is sent to the buttons.
    expect(text()).toContain("On a phone, use the + and − buttons to zoom the map.");
    expect(text()).not.toContain("two fingers");
  });

  it("GivenNoaaIsLoading_ThenNoPicturesYet_SoBareGroundIsNotSaid", async () => {
    vi.stubGlobal("fetch", () => new Promise(() => {}));
    await show();
    expect(base.snow).toBeNull();
    expect(text()).toContain("Loading NOAA's snow map.");
    expect(text()).toContain("Loading the snow stations.");
  });

  it("GivenNoaaOrTheStationsFail_ThenEachSaysSo_AndTryAgainAsksAgain", async () => {
    answers = { ...answers, point: () => ({ ok: false }), stations: () => LIMITED };
    await show();
    expect(text()).toContain("NOAA's snow map didn't load.");
    expect(text()).toContain("Try again in 40 seconds");
    expect(base.snow).toBeNull();
    answers = { ...answers, point: () => point(), stations };
    await page.press(button("Try again"));
    expect(text()).not.toContain("didn't load");
    expect(base.snow).not.toBeNull();
  });

  it("GivenOnePictureFails_ThenItSaysAPlaceWithNoColourMayHaveSnow_AndTryAgainDrawsThemAgain", async () => {
    await show();
    const first = base.snow;
    await act(async () => base.on.onSnowFailed!());
    expect(text()).toContain("Part of NOAA's snow map didn't load");
    await page.press(button("Try again"));
    expect(text()).not.toContain("Part of NOAA's snow map");
    expect(base.snow).not.toBe(first);
  });

  it("GivenTheSessionEnded_ThenItGoesToSignIn", async () => {
    vi.stubGlobal("fetch", async () => new Response("{}", { status: 401 }));
    await show();
    expect(window.location.assign).toHaveBeenCalledWith(expect.stringContaining("/sign-in"));
  });
});

describe("a finger on the plain map", () => {
  const FRAME = { left: 0, top: 0, width: 420, height: 420 };
  async function press(pointerType: string, slide: number) {
    const svg = Object.assign(
      all((n) => n.nodeName === "svg" && n.attributes.get("role") === "application")[0]!,
      { getBoundingClientRect: () => FRAME },
    );
    const before = svg.attributes.get("viewBox");
    const fields = { pointerType, pointerId: 1, button: 0, clientX: 40, clientY: 40 };
    await page.send("pointerdown", svg, fields);
    if (slide) await page.send("pointermove", svg, { ...fields, clientY: 40 + slide });
    if (slide) await page.send("pointermove", svg, { ...fields, clientY: 40 + slide * 2 });
    await page.send("pointerup", svg, { ...fields, clientY: 40 + slide * 2 });
    return svg.attributes.get("viewBox") !== before;
  }

  it("GivenOneFingerMoves_ThenTheMapStays_AMousePans_AndATapStillPicksThePlace", async () => {
    await act(async () => page.root.render(view()));
    expect(await press("touch", 30)).toBe(false);
    expect(lookup).not.toHaveBeenCalled();
    expect(await press("mouse", 30)).toBe(true);
    await press("touch", 0);
    expect(lookup).toHaveBeenCalledTimes(1);
  });
});
