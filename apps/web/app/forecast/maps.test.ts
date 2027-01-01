import { describe, expect, it } from "vitest";
import { viewBounds } from "../areas/areas-map";
import {
  beyondNoaa,
  choiceParams,
  choicesIn,
  firstView,
  keyNumbers,
  mapPins,
  measuredNearby,
  noDataText,
  otherMaps,
  pointInQuery,
  snowLines,
  snowTile,
  stationFacts,
  stationOfPin,
  withMark,
  type MapStation,
  type SnowPoint,
} from "./maps";

const POINT = { latitude: 37.8989, longitude: -107.7128 };
const station = (change: Partial<MapStation> = {}): MapStation => ({
  id: "713",
  network: "SNOTEL",
  name: "Red Mountain Pass",
  latitude: 37.89168,
  longitude: -107.71389,
  elevationFeet: 11060,
  distanceMiles: 0.5,
  depthInches: 48,
  newSnow24hInches: 4,
  waterInches: 12.4,
  date: "2026-12-26",
  url: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713",
  ...change,
});
const snow = (depthInches: number | null, waterInches: number | null): SnowPoint => ({
  depthInches,
  waterInches,
  depthValidAt: "2026-12-31T12:00:00Z",
  waterValidAt: "2026-12-31T12:00:00Z",
});

describe("the choices in the address", () => {
  it("GivenNoneOrUnknownOnes_ThenSnowDepthWithStations", () => {
    for (const query of ["", "latitude=1", "map=wind&show=volcanoes", "map=&show="]) {
      expect(choicesIn(query), query).toEqual({ background: "depth", show: ["stations"] });
    }
  });

  it.each([
    [{ background: "water", show: ["stations"] }, "map=water&show=stations"],
    [{ background: "danger", show: [] }, "map=danger&show=none"],
    [{ background: "depth", show: ["stations", "places"] }, "map=depth&show=stations-places"],
  ] as const)("Given %j_ThenTheAddressBringsTheSameMapBack", (choices, query) => {
    expect(new URLSearchParams(choiceParams(choices)).toString()).toBe(query);
    expect(choicesIn(query)).toEqual(choices);
  });

  it("GivenASwitch_ThenOnlyItsMarkComesOrGoes", () => {
    expect(withMark(["places"], "stations", true)).toEqual(["stations", "places"]);
    expect(withMark(["stations", "places"], "places", false)).toEqual(["stations"]);
  });
});

describe("a tile's address", () => {
  const tile = { layer: "depth", z: "7", x: "25", y: "49" };
  it("GivenOneTheApiHas_ThenItsNumbers", () => {
    expect(snowTile(tile)).toEqual({ layer: "depth", z: 7, x: 25, y: 49 });
  });
  it.each([
    { layer: "ice" },
    { z: "3" },
    { z: "8" },
    { x: "128" },
    { y: "-1" },
    { y: "1.5" },
    { x: "../25" },
    { x: "" },
  ])("Given %j_ThenNone", (change) => {
    expect(snowTile({ ...tile, ...change })).toBeNull();
  });
  it("GivenAQueryWithNoPoint_ThenNone", () => {
    expect(pointInQuery(new URLSearchParams("latitude=37.9&longitude=-107.7"))).toEqual({
      latitude: 37.9,
      longitude: -107.7,
    });
    for (const query of ["", "latitude=91&longitude=0", "latitude=a&longitude=1"]) {
      expect(pointInQuery(new URLSearchParams(query)), query).toBeNull();
    }
  });
});

describe("the key", () => {
  it("GivenDepth_ThenTheStepsInInches_OrCentimetres", () => {
    const inches = keyNumbers("depth");
    expect(inches.map((step) => step.number)).toEqual(
      ["0.4", "2", "4", "10", "20", "39", "59", "98", "197", "295", "394"], // docs/features/snow-map.md
    );
    expect(inches[1]!.words).toBe("2–4″");
    expect(inches.at(-1)!.words).toBe("394″ or more");
    const metric = keyNumbers("depth", { system: "metric" });
    expect(metric.slice(0, 4).map((step) => step.number)).toEqual(["1", "5", "10", "25"]);
    expect(metric[1]!.words).toBe("5–10 cm");
  });

  it("GivenWater_ThenItsColoursWithNoMadeUpNumber", () => {
    const steps = keyNumbers("water");
    expect(steps).toHaveLength(11);
    expect(steps.every((step) => step.number === null && step.words === null)).toBe(true);
  });
});

describe("what NOAA has at a point", () => {
  it.each([
    [34.25, 11.73, ["NOAA estimates 34″ of snow on the ground.", "Water in it: 11.7″."]],
    [0, 0, ["NOAA estimates no snow on the ground."]],
    [0.2, 0.05, ["NOAA estimates a trace of snow on the ground.", "Water in it: 0.1″."]],
    [null, null, ["NOAA has no snow data here."]],
    [
      12,
      null,
      ["NOAA estimates 12″ of snow on the ground.", "NOAA has no usable water value here."],
    ],
  ])("GivenDepth %s AndWater %s_ThenItSaysSo_NeverMissingAsNoSnow", (depth, water, lines) => {
    expect(snowLines(snow(depth, water))).toEqual(lines);
  });

  it("GivenAPointPastTheGrid_ThenItIsTooFarNorth_AndElsewhereThereIsNoData", () => {
    const north = { latitude: 61.2, longitude: -149.9 };
    expect([beyondNoaa(north), beyondNoaa({ ...north, latitude: 54.5 })]).toEqual([true, false]);
    expect(noDataText({ ...north, latitude: 54.5 })).toContain("doesn't reach this far north");
    expect(noDataText(POINT)).toContain("no data for this place");
  });
});

describe("the stations", () => {
  it("GivenOneWithin2MilesWithADepth_ThenItStandsBesideNoaas_AndElseNone", () => {
    expect(measuredNearby([station()])).toBe(
      "Red Mountain Pass SNOTEL, 0.5 miles away, measured 48″ on Sat, Dec 26.",
    );
    expect(measuredNearby([station({ depthInches: null }), station({ distanceMiles: 2.1 })])).toBe(
      null,
    );
  });

  it("GivenMissingValues_ThenTheyStayMissingOnTheCard", () => {
    expect(stationFacts(station()).map((f) => f.value)).toEqual([
      "48″",
      "4″",
      "12.4″",
      "11,060 ft",
      "Sat, Dec 26",
    ]);
    const none = station({
      depthInches: null,
      newSnow24hInches: null,
      waterInches: null,
      elevationFeet: null,
    });
    expect(stationFacts(none).map((f) => f.value)).toEqual([null, null, null, null, "Sat, Dec 26"]);
  });
});

describe("the map's pins and first view", () => {
  it("GivenThePoint_ThenItIsInTheMiddleOfAbout25Miles", () => {
    const [[west, south], [east, north]] = viewBounds(firstView(POINT));
    expect((west + east) / 2).toBeCloseTo(POINT.longitude, 4);
    expect((north - south) * 69).toBeCloseTo(25, 0);
  });

  it("GivenSavedAreas_ThenTheOthersArePinsAndThePagesOwnIsNotDrawnTwice", () => {
    const area = (id: string, at: { latitude: number; longitude: number }) => ({
      id,
      name: id,
      ...at,
      placeName: "",
      createdAt: "2026-12-26T09:00:00Z",
    });
    const pins = mapPins({
      point: POINT,
      name: "Home",
      areas: [area("a1", POINT), area("a2", { latitude: 51.3, longitude: -117.5 })],
      stations: [station()],
      places: [],
      chosen: "713",
    });
    expect(pins.map((p) => p.id)).toEqual(["point", "station:713", "area:a2"]);
    expect(pins[1]).toMatchObject({ mark: "station", snow: "48″", chosen: true });
    expect(pins.map((p) => stationOfPin(p.id))).toEqual([null, "713", null]);
  });
});

describe("other maps", () => {
  const center = { name: "Made Up Center", url: "https://center.test/" };
  it.each([
    ["us", "Colorado", ["NOAA's snow map", "Made Up Center", "USDA's station map"]],
    [
      "ca",
      "British Columbia",
      ["NOAA's snow map", "Made Up Center", "British Columbia's snow station map"],
    ],
    ["ca", "Alberta", ["NOAA's snow map", "Made Up Center"]],
    ["", "", ["NOAA's snow map", "Made Up Center"]],
  ])("GivenCountry '%s' AndState '%s'_ThenItsOwnLinks", (countryCode, state, links) => {
    expect(otherMaps({ countryCode, state }, center).map((link) => link.text)).toEqual(links);
  });
});
