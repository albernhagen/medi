import { describe, expect, it } from "vitest";
import { toNearbyPlaces, toNearbyStations } from "../../lib/medi-api-client";
import type { ApiArea } from "../areas/areas";
import {
  DEPTH_FAILED,
  NO_DEPTHS,
  STATIONS_FAILED,
  missingStationsText,
  nearbyMap,
  noStationsText,
  ownDepth,
  placeRows,
  stationOfPin,
  stationRows,
} from "./nearby";
import { depthBody, placesBody, stationsBody } from "./nearby-sample";
import { toApiSnowDepth } from "../../lib/medi-api-client";

const answer = toNearbyStations(stationsBody())!;
const places = toNearbyPlaces(placesBody())!;
const POINT = { latitude: 39.11539, longitude: -107.6584 };
const area = (id: string, name: string, at: { latitude: number; longitude: number }): ApiArea => ({
  id,
  name,
  ...at,
  placeName: "",
  createdAt: "2026-12-26T09:00:00Z",
});

describe("stationRows", () => {
  it("GivenAReadingTime_ThenItIsInTheAreasZone", () => {
    const stations = answer.stations.map((s) => ({ ...s, readingAt: "2026-12-30T08:00:00Z" }));
    expect(stationRows(stations, "America/Denver")[0]!.readAt).toEqual({
      iso: "2026-12-30T08:00:00Z",
      text: "Wed, Dec 30, 1:00 AM MST",
      oldAt: Date.parse("2026-12-31T14:00:00Z"),
      expires: null,
    });
  });

  it("GivenBothNetworks_ThenEachRowTakesItsOwnLimit", () => {
    const readingAt = "2026-12-30T08:00:00Z";
    const station = { ...answer.stations[0]!, readingAt };
    const rows = stationRows(
      [station, { ...station, id: "bc", network: "BC snow station" }],
      "America/Denver",
    );
    expect(rows.map((row) => (row.readAt!.oldAt! - Date.parse(readingAt)) / 3_600_000)).toEqual([
      30, 6,
    ]);
  });

  it("GivenAnApiThatSendsNoTime_ThenTheRowKeepsTheDay", () => {
    const stations = answer.stations.map((s) => ({ ...s, readingAt: null }));
    expect(stationRows(stations, "America/Denver")[0]).toMatchObject({
      readAt: null,
      day: "Tue, Dec 29",
    });
  });
});

describe("the sentences for missing stations", () => {
  const none = { ...answer, stations: [] };

  it("GivenNoneInRange_ThenSaysSo_ButNotWhenAStationOrSourceDidntAnswer", () => {
    expect(noStationsText(none)).toMatch(/^No snow station is within 15 miles/);
    expect(noStationsText({ ...none, unavailable: ["Idarado"] })).toBe(STATIONS_FAILED);
    expect(noStationsText({ ...none, sourceFailed: true })).toBe(STATIONS_FAILED);
  });

  it("GivenSomeMissing_ThenNamesThem", () => {
    expect(missingStationsText(answer)).toBeNull();
    expect(missingStationsText({ ...answer, unavailable: ["Idarado"] })).toBe(
      "Idarado didn't answer, so it isn't in the table.",
    );
    expect(missingStationsText({ ...answer, unavailable: ["Idarado", "Lizard Head"] })).toBe(
      "Idarado and Lizard Head didn't answer, so they aren't in the table.",
    );
    expect(missingStationsText({ ...answer, sourceFailed: true })).toMatch(/may be missing/);
  });
});

describe("ownDepth", () => {
  const row = { id: "1234", distanceMiles: 2.4 };
  const depth = toApiSnowDepth(depthBody())!;

  it("GivenTheStationsOwnDays_ThenThemWithTheDistanceFromThePoint", () => {
    const own = ownDepth({ ok: true, depth }, row);
    expect(own).toMatchObject({
      ok: true,
      depth: { days: depth.days, station: { distance: 2.4 } },
    });
  });

  it("GivenAnotherStationsDays_ThenNeverShownAsThisOnes", () => {
    expect(ownDepth({ ok: true, depth }, { ...row, id: "5678" })).toEqual({
      ok: false,
      message: NO_DEPTHS,
    });
  });

  it("GivenAFailure_ThenItsOwnSentenceOrTheWait", () => {
    expect(ownDepth({ ok: false, failure: "unavailable" }, row)).toMatchObject({
      message: DEPTH_FAILED,
    });
    const limited = { ok: false, failure: "rate_limited", retryAfterSeconds: 40 } as const;
    expect(ownDepth(limited, row)).toEqual({ ok: false, message: limited });
  });
});

describe("placeRows", () => {
  it("GivenALongName_ThenItIsCutToWhatAnAreaCanBeCalled", () => {
    const [row] = placeRows([{ ...places[0]!, name: "x".repeat(80) }], []);
    expect(row!.name).toHaveLength(60);
  });
});

describe("nearbyMap", () => {
  const map = (areas: ApiArea[] = []) =>
    nearbyMap(POINT, "Grand Mesa", answer.stations, places, areas);

  it("GivenThePoint_ThenItIsInTheMiddleWithEveryStationAndPlaceInView", () => {
    const { first, pins } = map();
    expect(pins[0]).toMatchObject({ id: "point", chosen: true, name: "Grand Mesa" });
    // The farthest station is 11 miles off: the square is a little over twice that wide.
    const milesWide = (first.width / 1000) * 24901 * Math.cos((39.1 * Math.PI) / 180);
    expect(milesWide).toBeGreaterThan(22);
    expect(milesWide).toBeLessThan(33);
  });

  it("GivenSavedAreas_ThenTheOthersArePinsAndThePagesOwnIsNotDrawnTwice", () => {
    const { pins } = map([
      area("a1", "Home", POINT),
      area("a2", "Rogers Pass", { latitude: 51.3, longitude: -117.5 }),
    ]);
    expect(pins.map((p) => p.id)).toEqual([
      "point",
      "station:1234",
      "station:5678",
      "station:9012",
      "area:a2",
      "place:0",
      "place:1",
    ]);
  });

  it("GivenAPinsId_ThenOnlyAStationsNamesAStation", () => {
    expect(stationOfPin("station:1234")).toBe("1234");
    expect(stationOfPin("place:0")).toBeNull();
    expect(stationOfPin("point")).toBeNull();
  });
});
