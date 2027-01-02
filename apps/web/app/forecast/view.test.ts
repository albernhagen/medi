import { describe, expect, it } from "vitest";
import type { ApiForecast } from "./forecast";
import { sampleForecast } from "./sample";
import { buildForecastView, FIELD_DAYS, fullAddress, headingName, TABLE_DAYS } from "./view";
import { knownZone } from "./time-text";

/** Sixteen days of one model, as the API returns by default. */
function sixteenDays(): ApiForecast {
  const base = sampleForecast();
  const dates = Array.from({ length: 16 }, (_, d) => `2026-03-${String(d + 1).padStart(2, "0")}`);
  const times = dates.flatMap((date) =>
    Array.from({ length: 24 }, (_, h) => `${date}T${String(h).padStart(2, "0")}:00:00-07:00`),
  );
  const hours = (v: number) => times.map(() => v);
  const days = (v: number) => dates.map(() => v);
  return {
    ...base,
    models: [{ id: "NcepNbmConus", name: "NBM", primary: true }],
    hourly: {
      times,
      models: [
        {
          model: "NcepNbmConus",
          temperature: hours(20),
          precipitation: hours(0.01),
          snowWater: hours(0.01),
          rainWater: hours(0),
          snowfall: hours(0.1),
          windSpeed: hours(5),
          windGust: hours(10),
          windDirection: hours(270),
          snowDepth: hours(2),
        },
      ],
    },
    daily: {
      dates,
      models: [
        {
          model: "NcepNbmConus",
          partial: dates.map(() => false),
          snowfall: days(2.4),
        },
      ],
    },
  };
}

describe("buildForecastView", () => {
  it("GivenSixteenDays_WhenBuilt_ThenTheFieldGetsFourteenAndTheTableAWeek", () => {
    const view = buildForecastView(sixteenDays(), new Date("2026-03-01T00:00:00Z"));
    expect(FIELD_DAYS).toBe(14);
    expect(view.fieldDays).toHaveLength(FIELD_DAYS);
    expect(view.hourly.times).toHaveLength(FIELD_DAYS * 24);
    expect(view.hourly.times.at(-1)).toBe("2026-03-14T23:00:00-07:00");
    expect(view.tableDays).toHaveLength(TABLE_DAYS);
    expect(view.hourly.models.map((m) => m.name)).toEqual(["NBM"]);
  });

  it("GivenSunriseAndSunset_WhenBuilt_ThenNightRunsFromEachSunsetToTheNextSunrise", () => {
    const f = sampleForecast();
    const view = buildForecastView(f, new Date("2026-02-20T00:00:00Z"));
    // The sample's sun rises at 7:02 AM and sets at 5:48 PM every day, over five days.
    expect(view.nights[0]![0]).toBe(0);
    expect(view.nights[0]![1]).toBeCloseTo(7 + 2 / 60);
    expect(view.nights[1]![0]).toBeCloseTo(17 + 48 / 60);
    expect(view.nights[1]![1]).toBeCloseTo(24 + 7 + 2 / 60);
    expect(view.nights.at(-1)![1]).toBe(120);
    expect(view.nights).toHaveLength(6);
  });

  it("GivenNoPlaceName_WhenBuilt_ThenNamesThePointByItsCoordinates", () => {
    const f = sampleForecast();
    const view = buildForecastView(
      { ...f, point: { ...f.point, name: "", county: "", state: "", country: "" } },
      new Date(0),
    );
    expect(view.name).toBe("39.11539, -107.6584");
    expect(view.address).toBe("39.11539, -107.6584");
  });

  it("GivenEachElevationSource_WhenBuilt_ThenOnlyTheFallbackIsApproximate", () => {
    const f = sampleForecast();
    expect(buildForecastView(f, new Date(0)).elevationApproximate).toBe(false);
    const fallback = { ...f, point: { ...f.point, elevationSource: "open-meteo" as const } };
    const view = buildForecastView(fallback, new Date(0));
    expect(view.elevationApproximate).toBe(true);
    expect(view.elevationText).toBe("10,536 ft");
  });

  it("GivenAnUnknownZone_WhenChecked_ThenFallsBackToUtc", () => {
    expect(knownZone("America/Vancouver")).toBe("America/Vancouver");
    expect(knownZone("Mars/Olympus")).toBe("UTC");
  });
});

describe("headingName and fullAddress (MEDI-280)", () => {
  const point = (change: Partial<ApiForecast["point"]>) => ({
    ...sampleForecast().point,
    ...change,
  });
  const pass = point({
    name: "Million Dollar Highway, Ouray County, Colorado, United States",
    county: "Ouray County",
    state: "Colorado",
    country: "United States",
  });

  it("GivenASavedArea_WhenHeaded_ThenItsSavedNameIsTheHeading", () => {
    expect(headingName(pass, "Red Mountain Pass")).toBe("Red Mountain Pass");
    expect(
      buildForecastView({ ...sampleForecast(), point: pass }, new Date(0), "Red Mountain Pass")
        .name,
    ).toBe("Red Mountain Pass");
  });

  it("GivenAnUnsavedPoint_WhenHeaded_ThenThePlaceNameUpToItsFirstCommaIsTheHeading", () => {
    expect(headingName(pass)).toBe("Million Dollar Highway");
    expect(headingName(pass, null)).toBe("Million Dollar Highway");
    expect(headingName(point({ name: "Grand Mesa" }))).toBe("Grand Mesa");
    // No place name: the coordinates, whole, though they hold a comma.
    expect(headingName(point({ name: "" }))).toBe("39.11539, -107.6584");
  });

  it("GivenAPlace_WhenAddressed_ThenEachPartShowsOnce", () => {
    expect(fullAddress(pass)).toBe("Million Dollar Highway, Ouray County, Colorado, United States");
    expect(fullAddress(point({ name: "Grand Mesa" }))).toBe(
      "Grand Mesa, Mesa County, Colorado, United States",
    );
    expect(fullAddress(point({ name: "", county: "", state: "Colorado", country: "" }))).toBe(
      "Colorado",
    );
  });
});
