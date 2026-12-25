import { describe, expect, it, vi } from "vitest";
import {
  bandWords,
  chanceText,
  lookUpProbabilities,
  probabilityFailureText,
  snowWords,
  toProbabilityView,
  windWords,
  type ApiProbabilities,
} from "./probabilities";
import { sampleForecast, sampleProbabilities } from "./sample";

const forecast = sampleForecast();
const times = forecast.hourly.times.slice(0, 48);

describe("toProbabilityView", () => {
  it("GivenTheSameHours_WhenLinedUp_ThenEachBandTakesItsPercentilesInOrder", () => {
    const api = sampleProbabilities(forecast);
    const view = toProbabilityView(api, times)!;
    expect(view.snowTotal).toHaveLength(48);
    const raw = api.combined.hourly.snowTotal[40]!;
    expect(view.snowTotal[40]).toEqual({
      outerLow: raw.p10,
      innerLow: raw.p25,
      middle: raw.p50,
      innerHigh: raw.p75,
      outerHigh: raw.p90,
      members: raw.members,
    });
    expect(view.members).toBe(82);
    expect(view.modelNames).toEqual(["GFS ensemble", "ECMWF ensemble"]);
  });

  it("GivenTimesWrittenWithoutSeconds_WhenLinedUp_ThenTheyStillMatch", () => {
    const api = sampleProbabilities(forecast);
    const short = { ...api, times: api.times.map((t) => t.replace(":00-07:00", "-07:00")) };
    expect(toProbabilityView(short, times)?.snowTotal[40]).not.toBeNull();
  });

  it("GivenTheEnsembleStartsAtAnotherHour_WhenLinedUp_ThenThereIsNoViewSoTotalsNeverSitOnAnotherBaseline", () => {
    const api = sampleProbabilities(forecast);
    const later: ApiProbabilities = { ...api, times: api.times.slice(1) };
    expect(toProbabilityView(later, times)).toBeNull();
    expect(toProbabilityView(api, [])).toBeNull();
  });

  it("GivenAnHourPastTheEnsembleOrWithNoMembers_WhenLinedUp_ThenItsBandIsMissingNotZero", () => {
    const api = sampleProbabilities(forecast);
    const short: ApiProbabilities = { ...api, times: api.times.slice(0, 10) };
    const view = toProbabilityView(short, times)!;
    expect(view.snowTotal[9]).not.toBeNull();
    expect(view.snowTotal[10]).toBeNull();
    const empty = structuredClone(api);
    empty.combined.hourly.wind[3] = { p10: 0, p25: 0, p50: 0, p75: 0, p90: 0, members: 0 };
    expect(toProbabilityView(empty, times)!.wind[3]).toBeNull();
  });

  it("GivenEachDay_WhenLinedUp_ThenTakesTheChanceOf1612InchesAndTheMembers", () => {
    const api = sampleProbabilities(forecast);
    const view = toProbabilityView(api, times)!;
    expect(view.days[0]).toEqual({
      date: "2026-02-19",
      dayName: "Thursday",
      chances: [80.6, 35.3, 0.2],
      members: 82,
    });
    // The last, part day: no member covers it.
    expect(view.days.at(-1)).toMatchObject({ chances: [null, null, null], members: 0 });
  });

  it("GivenAThresholdTheApiLeftOut_WhenLinedUp_ThenItsChanceIsADash", () => {
    const api = structuredClone(sampleProbabilities(forecast));
    api.combined.daily[0]!.snow = api.combined.daily[0]!.snow.filter((c) => c.atLeast !== 12);
    expect(toProbabilityView(api, times)!.days[0]!.chances).toEqual([80.6, 35.3, null]);
  });
});

describe("band words", () => {
  const band = {
    outerLow: 1,
    innerLow: 3.14,
    middle: 5,
    innerHigh: 7.04,
    outerHigh: 9.2,
    members: 82,
  };

  it("GivenABand_WhenRead_ThenSaysLikelyPossibleAndTheMedian", () => {
    expect(snowWords(band)).toEqual({
      likely: "3.1 to 7.0",
      possible: "1.0 to 9.2",
      middle: "5.0",
      members: 82,
    });
    expect(windWords(band)?.likely).toBe("3 to 7");
  });

  it("GivenABandThatRoundsToOneValue_WhenRead_ThenSaysItOnce", () => {
    const flat = { ...band, outerLow: 0, innerLow: 0, innerHigh: 0.01, outerHigh: 0.02 };
    expect(snowWords(flat)?.likely).toBe("0.0");
    expect(bandWords(null, String)).toBeNull();
  });

  it("GivenChances_WhenWritten_ThenRoundsAndNeverCallsATraceZero", () => {
    expect(chanceText(35.3)).toBe("35%");
    expect(chanceText(0.2)).toBe("<1%");
    expect(chanceText(0)).toBe("0%");
    expect(chanceText(null)).toBeNull();
  });

  it("GivenEachFailure_WhenWritten_ThenSaysTheModelsViewStillWorks", () => {
    for (const f of ["daily_limit", "unavailable", "not_covered", "out_of_step"] as const) {
      expect(probabilityFailureText(f)).toContain("The models view still works.");
    }
    expect(probabilityFailureText("daily_limit")).toContain("Try again tomorrow");
  });
});

describe("lookUpProbabilities", () => {
  it("GivenABadPoint_WhenLookedUp_ThenTheApiIsNotCalled", async () => {
    const source = { getWeatherProbabilities: vi.fn() };
    expect(await lookUpProbabilities({ latitude: "x", longitude: "1" }, source)).toBeNull();
    expect(source.getWeatherProbabilities).not.toHaveBeenCalled();
  });

  it("GivenAPoint_WhenLookedUp_ThenAsksForItsCoordinates", async () => {
    const result = { ok: false, failure: "unavailable" } as const;
    const source = { getWeatherProbabilities: vi.fn(() => Promise.resolve(result)) };
    expect(await lookUpProbabilities({ latitude: "39.1", longitude: "-107.6" }, source)).toBe(
      result,
    );
    expect(source.getWeatherProbabilities).toHaveBeenCalledWith({
      latitude: 39.1,
      longitude: -107.6,
    });
  });
});
