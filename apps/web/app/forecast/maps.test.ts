import { describe, expect, it } from "vitest";
import {
  toApiAvalancheForecast,
  toMapStations,
  toNearbyPlaces,
  toSnowPoint,
} from "../../lib/medi-api-client";
import type { ApiArea } from "../areas/areas";
import {
  choiceParams,
  choicesFrom,
  estimateText,
  hasNoSnowData,
  keySteps,
  mapPins,
  measuredBesideText,
  noColourText,
  noSnowDataText,
  otherMaps,
  readTile,
  reportsList,
  stationFacts,
  stationOfPin,
  stationsNote,
  tilesAddress,
  type SnowPoint,
} from "./maps";
import { mapStationsBody, snowPointBody } from "./maps-sample";
import { placesBody } from "./nearby-sample";
import { sampleAvalancheBody, sampleForecast } from "./sample";

const POINT = { latitude: 39.11539, longitude: -107.6584 };
const answer = toMapStations(mapStationsBody())!;
const snow = (change: object = {}): SnowPoint => toSnowPoint(snowPointBody(change))!;

describe("readTile", () => {
  const tile = { layer: "depth", z: "7", x: "25", y: "49" };
  it("GivenATileTheApiHas_ThenItsNumbers_AndNullForAnythingElse", () => {
    expect(readTile(tile)).toEqual({ layer: "depth", z: 7, x: 25, y: 49 });
    expect(readTile({ ...tile, layer: "water", z: "4", x: "15", y: "0" })).not.toBeNull();
    for (const odd of [
      { layer: "danger" },
      { layer: "../me" },
      { z: "3" },
      { z: "8" },
      { x: "128" },
      { z: "4", x: "16", y: "1" },
      { y: "-1" },
      { y: "1e1" },
      { x: "" },
      { x: "2.5" },
    ]) {
      expect(readTile({ ...tile, ...odd }), JSON.stringify(odd)).toBeNull();
    }
  });

  it("GivenANewAnalysis_ThenThePicturesHaveANewAddress", () => {
    const address = (at: string) => tilesAddress("http://medi", "depth", at);
    expect(address("2026-12-31T12:00:00.000Z")).toBe(
      "http://medi/forecast/maps/snow/depth/{z}/{x}/{y}?at=2026-12-31T12%3A00%3A00.000Z",
    );
  });
});

describe("the choices in the address", () => {
  it("GivenNone_ThenSnowDepthWithStationsNoPlacesAndThe30DaysAvalanches", () => {
    const first = choicesFrom("latitude=1&map=nope&stations=maybe&range=all");
    expect(first).toEqual({
      background: "depth",
      shown: { stations: true, places: false, avalanches: true, reports: false },
      range: "30",
    });
  });

  it("GivenChoices_ThenASharedLinkOpensTheSameMap", () => {
    for (const background of ["depth", "water", "danger"] as const) {
      for (const [on, range] of [
        [true, "7"],
        [false, "season"],
      ] as const) {
        const choices = {
          background,
          shown: { stations: on, places: !on, avalanches: on, reports: !on },
          range,
        };
        const params = new URLSearchParams();
        for (const [name, value] of Object.entries(choiceParams(choices))) {
          if (value !== null) params.set(name, value);
        }
        expect(choicesFrom(params.toString())).toEqual(choices);
      }
    }
    // What is as the view first opens stays out of the address.
    expect(choiceParams(choicesFrom(""))).toEqual({
      map: "depth",
      range: null,
      stations: null,
      places: null,
      avalanches: null,
      reports: null,
    });
  });
});

describe("where else the avalanches are listed", () => {
  const failed = {
    status: "failed",
    failure: "unavailable",
    input: { latitude: "1", longitude: "2" },
  } as const;
  const center = (id: string, url: string) => {
    const forecast = toApiAvalancheForecast(sampleAvalancheBody())!;
    return {
      ok: true,
      forecast: { ...forecast, center: { id, name: `${id} name`, url } },
    } as const;
  };

  it("GivenACentersList_ThenItElseItsSite_ElseAvalancheOrg", () => {
    expect(reportsList(failed, center("CAIC", "https://avalanche.state.co.us/"))).toEqual({
      text: "CAIC name field reports",
      url: "https://avalanche.state.co.us/observations/view-field-reports",
    });
    expect(reportsList(failed, center("UAC", "https://utahavalanchecenter.org/"))).toEqual({
      text: "UAC name",
      url: "https://utahavalanchecenter.org/",
    });
    for (const none of [null, center("UAC", "javascript:alert(1)"), center("UAC", "")]) {
      expect(reportsList(failed, none)).toEqual({
        text: "avalanche.org",
        url: "https://avalanche.org/",
      });
    }
  });

  it("GivenACanadianPoint_ThenAvalancheCanadasPublicReports", () => {
    const forecast = sampleForecast();
    const state = {
      status: "ready",
      forecast: { ...forecast, point: { ...forecast.point, countryCode: "CA" } },
    } as never;
    expect(reportsList(state, null)).toEqual({
      text: "Avalanche Canada Mountain Information Network",
      url: "https://avalanche.ca/min",
    });
  });
});

describe("the key", () => {
  const froms = (...of: Parameters<typeof keySteps>) => keySteps(...of).map(({ from }) => from);

  it("GivenInches_ThenNoaasOwnNumbersForEachMap", () => {
    expect(froms("depth", "imperial").join(" ")).toBe("0.39 2 3.9 9.8 20 39 59 98 197 295 394");
    expect(froms("water", "imperial").join(" ")).toBe("0.04 0.2 0.39 0.98 2 3.9 5.9 9.8 20 30 39");
    expect(keySteps("depth", "imperial")[2]).toEqual({
      colour: "#63a9cb",
      from: "3.9",
      words: "3.9 to 9.8",
    });
    expect(keySteps("water", "imperial").at(-1)).toMatchObject({
      colour: "#b39e99",
      words: "39 or more",
    });
  });

  it("GivenMetric_ThenCentimetresOfSnowAndMillimetresOfWater", () => {
    expect(froms("depth", "metric").join(" ")).toBe("1 5 10 25 50 100 150 250 500 750 1000");
    expect(noColourText("depth", "metric")).toContain("less than 1 centimetre, or no NOAA data");
    expect(noColourText("water", "metric")).toContain("less than 1 millimetre, or no NOAA data");
    expect(noColourText("depth", "imperial")).toContain("less than 0.39 inches, or no NOAA data");
  });

  it("GivenTheTwoMaps_ThenNoColourMeansTwoThings", () => {
    const depth = new Set(keySteps("depth", "imperial").map(({ colour }) => colour));
    expect(depth.size).toBe(11);
    expect(keySteps("water", "imperial").some(({ colour }) => depth.has(colour))).toBe(false);
  });
});

describe("NOAA's estimate in a card", () => {
  it.each([
    [{}, "NOAA's estimate: 34″ of snow, holding 11.7″ of water."],
    [{ waterInches: null }, "NOAA's estimate: 34″ of snow."],
    [{ depthInches: 0, waterInches: 0 }, "NOAA's estimate: no snow on the ground."],
    [{ depthInches: null, waterInches: null }, "NOAA has no snow data at this place."],
    [{ depthInches: null }, "NOAA's estimate: 11.7″ of water in the snow. It has no depth here."],
  ])("Given%j_ThenItSays_%s", (change, words) => {
    expect(estimateText(snow(change), "imperial")).toBe(words);
  });

  it("GivenMetric_ThenCentimetresAndMillimetres", () => {
    expect(estimateText(snow(), "metric")).toBe(
      "NOAA's estimate: 87 cm of snow, holding 298 mm of water.",
    );
  });

  it("GivenNoDataAtAll_ThenItIsToldApartFromNoSnow_AndOnlyTheNorthIsTooFarNorth", () => {
    expect(hasNoSnowData(snow({ depthInches: null, waterInches: null }))).toBe(true);
    expect(hasNoSnowData(snow({ depthInches: 0, waterInches: 0 }))).toBe(false);
    expect(noSnowDataText({ latitude: 61, longitude: -149 })).toBe(
      "NOAA's snow map doesn't reach this far north.",
    );
    expect(noSnowDataText({ latitude: 19.8, longitude: -155 })).toBe(
      "NOAA's snow map has no data here.",
    );
  });
});

describe("the stations", () => {
  it("GivenOneWithinTwoMiles_ThenItsMeasuredDepthAndDate_AndNoneFartherOrWithoutADepth", () => {
    expect(measuredBesideText(answer.stations, "imperial")).toBe(
      "Measured at Invented Mesa SNOTEL, 1.4 miles away: 44″ on Wed, Dec 30.",
    );
    expect(measuredBesideText(answer.stations, "metric")).toContain(
      "SNOTEL, 2.3 km away: 112 cm on",
    );
    expect(measuredBesideText(answer.stations.slice(1), "imperial")).toBeNull();
    const silent = { ...answer.stations[0]!, depthInches: null };
    expect(measuredBesideText([silent], "imperial")).toBeNull();
  });

  it("GivenAStation_ThenItsMeasurementsInTheReadersUnits_AndAMissingOneIsNull", () => {
    expect(stationFacts(answer.stations[1]!, "imperial")).toEqual([
      { name: "Depth", value: "30″" },
      { name: "New, 24 hours", value: null },
      { name: "Water content", value: "12.4″" },
      { name: "Elevation", value: "10,000 ft" },
      { name: "Date", value: "Wed, Dec 30" },
    ]);
    expect(stationFacts(answer.stations[0]!, "metric").map(({ value }) => value)).toEqual([
      "112 cm",
      "8 cm",
      "316 mm",
      "3,048 m",
      "Wed, Dec 30",
    ]);
  });

  it("GivenNoneOrASourceThatFailed_ThenItSaysWhich", () => {
    expect(stationsNote(answer, "imperial")).toBeNull();
    expect(stationsNote({ ...answer, stations: [] }, "imperial")).toContain("within 50 miles");
    expect(stationsNote({ ...answer, stations: [] }, "metric")).toContain("within 80 km");
    expect(stationsNote({ ...answer, sourceFailed: true }, "imperial")).toContain(
      "some may be missing",
    );
    expect(stationsNote({ ...answer, stations: [], sourceFailed: true }, "imperial")).toContain(
      "didn't load",
    );
  });
});

describe("mapPins", () => {
  const area = (id: string, name: string, at: object): ApiArea => ({
    id,
    name,
    ...POINT,
    ...at,
    placeName: "",
    createdAt: "2026-12-26T09:00:00Z",
  });
  const pins = (areas: ApiArea[] = [], chosenStation: string | null = null) =>
    mapPins({
      point: POINT,
      name: "Grand Mesa",
      stations: answer.stations,
      places: toNearbyPlaces(placesBody())!,
      areas,
      chosenStation,
      system: "imperial",
    });

  it("GivenSavedAreas_ThenTheOthersArePins_AndThisOneAndASavedPlaceAreDrawnOnce", () => {
    const drawn = pins([
      area("a1", "Home", {}),
      area("a2", "Rogers Pass", { latitude: 51.3, longitude: -117.5 }),
      area("a3", "My peak", { latitude: 39.13, longitude: -107.64 }),
    ]);
    expect(drawn.map((p) => p.id)).toEqual([
      "point",
      "station:1234",
      "station:5678",
      "station:9012",
      "area:a2",
      "area:a3",
      "place:1",
    ]);
  });

  it("GivenAStation_ThenASquareWithItsNameAndDepth_AndNoDepthIsNeverZero", () => {
    const [, first, , third] = pins([], "1234");
    expect(first).toMatchObject({
      mark: "station",
      name: "Invented Mesa",
      snow: "44″",
      chosen: true,
    });
    expect(third).toMatchObject({ snow: "", about: "Quiet Park SNOTEL, no depth reading" });
    expect(stationOfPin(first!.id)).toBe("1234");
    expect(stationOfPin("place:0")).toBeNull();
    expect(stationOfPin("point")).toBeNull();
  });
});

describe("other maps", () => {
  const at = (countryCode: string, state: string) => {
    const forecast = sampleForecast();
    return {
      status: "ready" as const,
      input: { latitude: "1", longitude: "1" },
      forecast: { ...forecast, point: { ...forecast.point, countryCode, state } },
    };
  };
  const sites = (...of: Parameters<typeof otherMaps>) =>
    otherMaps(...of).map(({ url }) => new URL(url).hostname);

  it("GivenThePlace_ThenNoaasTheCentersAndItsOwnStationNetworks", () => {
    const forecast = toApiAvalancheForecast(sampleAvalancheBody())!;
    const center = new URL(forecast.center.url!).hostname;
    expect(sites(at("us", "Colorado"), { ok: true, forecast })).toEqual([
      "www.nohrsc.noaa.gov",
      center,
      "nwcc-apps.sc.egov.usda.gov",
    ]);
    expect(sites(at("ca", "British Columbia"), null)).toEqual([
      "www.nohrsc.noaa.gov",
      "aqrt.nrs.gov.bc.ca",
    ]);
    expect(sites(at("ca", "Alberta"), { ok: false, failure: "unavailable" })).toHaveLength(1);
  });
});
