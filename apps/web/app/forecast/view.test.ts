import { describe, expect, it } from "vitest";
import type { ApiForecast } from "./forecast";
import { sampleForecast } from "./sample";
import { buildForecastView, FIELD_DAYS, knownZone, TABLE_DAYS } from "./view";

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
          rain: hours(0),
          showers: hours(0),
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
  it("GivenSixteenDays_WhenBuilt_ThenTheFieldDrawsFiveAndTheTableAWeek", () => {
    const view = buildForecastView(sixteenDays(), new Date("2026-03-01T00:00:00Z"));
    expect(view.fieldDays).toHaveLength(FIELD_DAYS);
    expect(view.hourly.times).toHaveLength(FIELD_DAYS * 24);
    expect(view.hourly.times.at(-1)).toBe("2026-03-05T23:00:00-07:00");
    expect(view.tableDays).toHaveLength(TABLE_DAYS);
    expect(view.named.map((m) => m.name)).toEqual(["NBM"]);
    expect(view.shading).toBe("Shading and dotted line: NBM only.");
  });

  it("GivenNoPlaceName_WhenBuilt_ThenNamesThePointByItsCoordinates", () => {
    const f = sampleForecast();
    const view = buildForecastView(
      { ...f, point: { ...f.point, name: "", county: "", state: "", country: "" } },
      new Date(0),
    );
    expect(view.name).toBe("39.11539, -107.6584");
    expect(view.region).toBe("");
  });

  it("GivenEachElevationSource_WhenBuilt_ThenOnlyTheFallbackIsApproximate", () => {
    const f = sampleForecast();
    expect(buildForecastView(f, new Date(0)).elevationApproximate).toBe(false);
    const fallback = { ...f, point: { ...f.point, elevationSource: "open-meteo" as const } };
    const view = buildForecastView(fallback, new Date(0));
    expect(view.elevationApproximate).toBe(true);
    expect(view.elevationFeet).toBe("10,536");
  });

  it("GivenAnUnknownZone_WhenChecked_ThenFallsBackToUtc", () => {
    expect(knownZone("America/Vancouver")).toBe("America/Vancouver");
    expect(knownZone("Mars/Olympus")).toBe("UTC");
  });
});
