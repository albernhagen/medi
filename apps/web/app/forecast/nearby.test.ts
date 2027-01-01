import { describe, expect, it } from "vitest";
import { toNearbyPlaces, toNearbyStations } from "../../lib/medi-api-client";
import {
  DEPTH_FAILED,
  NO_DEPTHS,
  STATIONS_FAILED,
  missingStationsText,
  noStationsText,
  ownDepth,
  placeRows,
  stationRows,
} from "./nearby";
import { depthBody, placesBody, stationsBody } from "./nearby-sample";
import { toApiSnowDepth } from "../../lib/medi-api-client";

const answer = toNearbyStations(stationsBody())!;
const places = toNearbyPlaces(placesBody())!;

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
