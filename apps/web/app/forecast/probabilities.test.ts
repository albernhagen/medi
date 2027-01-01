import { describe, expect, it, vi } from "vitest";
import {
  COMBINED_ID,
  bandWords,
  chanceRows,
  chanceText,
  familyName,
  gustNote,
  pickEnsemble,
  lookUpProbabilities,
  probabilityPanel,
  snowWords,
  temperatureNote,
  temperatureWords,
  toProbabilityView,
  gustWords,
  type ApiProbabilities,
  type ProbabilityResult,
} from "./probabilities";
import { sampleForecast, sampleProbabilities } from "./sample";

const forecast = sampleForecast();
const times = forecast.hourly.times.slice(0, 48);

const combined = (api: ApiProbabilities) => toProbabilityView(api, times)!.ensembles[0]!;

describe("toProbabilityView", () => {
  it("GivenTheSameHours_WhenLinedUp_ThenEachBandTakesItsPercentilesInOrder", () => {
    const api = sampleProbabilities(forecast);
    const all = combined(api);
    expect(all.snowTotal).toHaveLength(48);
    const raw = api.combined.hourly.snowTotal[40]!;
    expect(all.snowTotal[40]).toEqual({
      outerLow: raw.p10,
      innerLow: raw.p25,
      middle: raw.p50,
      innerHigh: raw.p75,
      outerHigh: raw.p90,
      members: raw.members,
    });
    expect(all.members).toBe(82);
    expect(all.id).toBe(COMBINED_ID);
  });

  it("GivenTwoEnsembles_WhenLinedUp_ThenOffersAllTogetherFirstThenEachByNameWithItsRuns", () => {
    const view = toProbabilityView(sampleProbabilities(forecast), times)!;
    expect(view.ensembles.map((e) => e.label)).toEqual([
      "All model families",
      "GFS, 31 runs",
      "ECMWF, 51 runs",
    ]);
    expect(view.ensembles.map((e) => e.name)).toEqual(["all model families", "GFS", "ECMWF"]);
    expect(view.gustNames).toEqual(["GFS", "ECMWF"]);
  });

  it("GivenOneEnsembleChosen_WhenLinedUp_ThenItsBandsAndChancesAreItsOwn", () => {
    const api = structuredClone(sampleProbabilities(forecast));
    api.models[0]!.hourly.snowTotal[40] = { p10: 1, p25: 2, p50: 3, p75: 4, p90: 5, members: 31 };
    api.models[0]!.daily[0]!.snow[0]!.chance = 12;
    const gfs = pickEnsemble(toProbabilityView(api, times)!, "GfsEnsemble");
    expect(gfs.snowTotal[40]).toMatchObject({ outerLow: 1, innerLow: 2, innerHigh: 4 });
    expect(gfs.days[0]!.chances[0]).toBe(12);
    expect(combined(api).days[0]!.chances[0]).toBe(80.6);
  });

  it("GivenNoOrAStaleChoice_WhenPicked_ThenAllTogetherIsChosen", () => {
    const view = toProbabilityView(sampleProbabilities(forecast), times)!;
    expect(pickEnsemble(view, null).id).toBe(COMBINED_ID);
    expect(pickEnsemble(view, "DroppedEnsemble").id).toBe(COMBINED_ID);
  });

  it("GivenTheApisNames_WhenShown_ThenTheyNameTheModelFamilyWithoutTheWordEnsemble (MEDI-654)", () => {
    expect(
      ["GFS ensemble", "ECMWF AI ensemble", "Ensemble GEM", "GEM", "ensemble"].map(familyName),
    ).toEqual(["GFS", "ECMWF AI", "GEM", "GEM", "One model family"]);
  });

  it("GivenAnEnsembleWithNoGusts_WhenItsGustRowIsWritten_ThenSaysItHasNoBands", () => {
    const api = structuredClone(sampleProbabilities(forecast));
    api.models[1]!.hourly.gust = api.models[1]!.hourly.gust.map(() => null);
    const view = toProbabilityView(api, times)!;
    const ecmwf = pickEnsemble(view, "EcmwfEnsemble");
    expect(ecmwf.hasGust).toBe(false);
    expect(gustNote(view, ecmwf)).toBe(
      "The ECMWF runs have no gusts, so this chart has no likely range.",
    );
    expect(gustNote(view, view.ensembles[0]!)).toBe("The likely gust range comes from GFS only.");
    expect(gustNote(view, pickEnsemble(view, "GfsEnsemble"))).toBe("");
  });

  it("GivenAnEnsembleWithNoTemperature_WhenItsRowIsWritten_ThenSaysItHasNoBandsAndAllNamesTheOthers", () => {
    const api = structuredClone(sampleProbabilities(forecast));
    api.models[1]!.hourly.temperature = api.models[1]!.hourly.temperature!.map(() => null);
    const view = toProbabilityView(api, times)!;
    const ecmwf = pickEnsemble(view, "EcmwfEnsemble");
    expect(ecmwf.hasTemperature).toBe(false);
    expect(temperatureNote(view, ecmwf)).toBe(
      "The ECMWF runs have no temperature, so this chart has no likely range.",
    );
    expect(temperatureNote(view, view.ensembles[0]!)).toBe(
      "The likely temperature range comes from GFS only.",
    );
    const gfs = pickEnsemble(view, "GfsEnsemble");
    expect(temperatureNote(view, gfs)).toBe("");
    expect(gfs.temperature[40]).toMatchObject({
      outerLow: api.models[0]!.hourly.temperature![40]!.p10,
      innerHigh: api.models[0]!.hourly.temperature![40]!.p75,
    });
  });

  it("GivenAnAnswerWithNoTemperatureAtAll_WhenLinedUp_ThenTheOtherBandsStayAndTheRowSaysNoEnsembleSendsIt", () => {
    const api = structuredClone(sampleProbabilities(forecast));
    for (const m of [...api.models, api.combined]) delete m.hourly.temperature;
    const view = toProbabilityView(api, times)!;
    expect(view.ensembles[0]!.snowTotal[40]).not.toBeNull();
    expect(temperatureNote(view, view.ensembles[0]!)).toBe(
      "No model family sends temperature here, so this chart has no likely range.",
    );
  });

  it("GivenTimesWrittenWithoutSeconds_WhenLinedUp_ThenTheyStillMatch", () => {
    const api = sampleProbabilities(forecast);
    const short = { ...api, times: api.times.map((t) => t.replace(":00-07:00", "-07:00")) };
    expect(combined(short).snowTotal[40]).not.toBeNull();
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
    const all = combined(short);
    expect(all.snowTotal[9]).not.toBeNull();
    expect(all.snowTotal[10]).toBeNull();
    const empty = structuredClone(api);
    empty.combined.hourly.gust[3] = { p10: 0, p25: 0, p50: 0, p75: 0, p90: 0, members: 0 };
    expect(combined(empty).gust[3]).toBeNull();
  });

  it("GivenEachDay_WhenLinedUp_ThenTakesTheChanceOf1612InchesAndTheMembers", () => {
    const all = combined(sampleProbabilities(forecast));
    expect(all.days[0]).toEqual({
      date: "2026-02-19",
      dayName: "Thursday",
      chances: [80.6, 35.3, 0.2],
      members: 82,
    });
    // The last, part day: no member covers it.
    expect(all.days.at(-1)).toMatchObject({ chances: [null, null, null], members: 0 });
  });

  it("GivenAThresholdTheApiLeftOut_WhenLinedUp_ThenItsChanceIsADash", () => {
    const api = structuredClone(sampleProbabilities(forecast));
    api.combined.daily[0]!.snow = api.combined.daily[0]!.snow.filter((c) => c.atLeast !== 12);
    expect(combined(api).days[0]!.chances).toEqual([80.6, 35.3, null]);
  });
});

describe("chanceRows", () => {
  it("GivenTheShownDates_WhenLaidOut_ThenThreeRowsHaveACellPerDateAndADashForAMissingDay", () => {
    const days = combined(sampleProbabilities(forecast)).days;
    const rows = chanceRows(days, ["2026-02-19", "2026-02-20", "2030-01-01"]);
    expect(rows.map((r) => r.label)).toEqual(["1″ or more", "6″ or more", "12″ or more"]);
    expect(rows[0]!.cells).toEqual([
      { date: "2026-02-19", chance: 80.6 },
      { date: "2026-02-20", chance: 40.3 },
      { date: "2030-01-01", chance: null },
    ]);
    expect(rows[2]!.cells[0]!.chance).toBe(0.2);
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
      likely: "3.1–7.0″",
      possible: "1.0–9.2″",
      middle: "5.0″",
      members: 82,
    });
    expect(gustWords(band)?.likely).toBe("3 to 7");
    expect(temperatureWords({ ...band, innerLow: -4.6, innerHigh: -0.3 })?.likely).toBe("-5 to 0");
  });

  it("GivenABandThatRoundsToOneValue_WhenRead_ThenSaysItOnce", () => {
    const flat = { ...band, outerLow: 0, innerLow: 0, innerHigh: 0.01, outerHigh: 0.02 };
    expect(snowWords(flat)?.likely).toBe("0.0″");
    expect(bandWords(null, String)).toBeNull();
  });

  it("GivenChances_WhenWritten_ThenRoundsAndNeverCallsATraceZero", () => {
    expect(chanceText(35.3)).toBe("35%");
    expect(chanceText(0.2)).toBe("<1%");
    expect(chanceText(0)).toBe("0%");
    expect(chanceText(null)).toBeNull();
  });
});

describe("probabilityPanel (MEDI-654)", () => {
  const failed = (result: ProbabilityResult | null) => {
    const panel = probabilityPanel(result, times);
    return panel.status === "failed" ? panel : expect.unreachable("the range loaded");
  };
  const LATER: ProbabilityResult = {
    ok: true,
    probabilities: {
      ...sampleProbabilities(forecast),
      times: sampleProbabilities(forecast).times.slice(24),
    },
  };

  it.each<[string, ProbabilityResult | null, string, boolean]>([
    ["no answer", null, "Wait a minute before trying again.", true],
    [
      "an unavailable API",
      { ok: false, failure: "unavailable" },
      "Wait a minute before trying again.",
      true,
    ],
    [
      "too many requests",
      { ok: false, failure: "rate_limited", retryAfterSeconds: 40 },
      "Try again in 40 seconds.",
      true,
    ],
    ["the daily limit", { ok: false, failure: "daily_limit" }, "Come back tomorrow.", false],
    [
      "an ended sign-in",
      { ok: false, failure: "signed_out" },
      "Your sign-in has ended. Reload the page to sign in again.",
      false,
    ],
    [
      "an answer that starts on the next day",
      LATER,
      "It starts on a different day than the forecast on this page. Reload the page to see both.",
      false,
    ],
    ["a point with none", { ok: false, failure: "not_covered" }, "for this point.", false],
  ])(
    "GivenThePageGets_%s_WhenWritten_ThenItSaysWhatToDoAndOffersARetryOnlyWhenOneCanWork",
    (_, result, next, canRetry) => {
      const { message, canRetry: offered } = failed(result);
      expect(message).toMatch(/^Couldn't load the likely range\. /);
      expect(message).toContain(next);
      expect(message).toContain("The model lines still show.");
      expect(offered).toBe(canRetry);
    },
  );

  it("GivenAnAnswerWithNoHours_WhenWritten_ThenItIsAFailedLoadAndNotAnotherDay", () => {
    const probabilities = { ...sampleProbabilities(forecast), times: [] };
    expect(failed({ ok: true, probabilities }).canRetry).toBe(true);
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

// The sample with a station and a factor on GFS only, and higher adjusted chances and bands
// (MEDI-339, MEDI-633). As in the API's answer, ECMWF has no adjusted bands.
function withAdjustment(): ApiProbabilities {
  const api = structuredClone(sampleProbabilities(forecast));
  api.adjustment = { stationName: "Red Mountain Pass" };
  api.models[0]!.adjustmentFactor = 1.3;
  for (const model of [...api.models, api.combined]) {
    for (const day of model.daily) {
      day.adjustedSnow = day.snow.map((c) => ({
        ...c,
        chance: c.chance === null ? null : Math.min(100, c.chance + 10),
      }));
    }
  }
  for (const model of [api.models[0]!, api.combined]) {
    model.hourly.adjustedSnowTotal = model.hourly.snowTotal.map((s) =>
      s
        ? { p10: s.p10, p25: s.p25, p50: s.p50, p75: s.p75 + 1, p90: 20, members: s.members }
        : null,
    );
  }
  return api;
}

describe("toProbabilityView adjusted chances", () => {
  it("GivenAFactor_WhenLinedUp_ThenKeepsRawChancesAndAddsAdjustedOnesWithAnExplanation", () => {
    const all = combined(withAdjustment());
    expect(all.days[0]!.chances[1]).toBe(35.3);
    expect(all.adjusted!.days[0]!.chances[1]).toBeCloseTo(45.3);
    expect(all.adjusted!.note).toBe(
      "Adjusted for terrain: before snow is worked out, each run's water is multiplied by its model's factor (× 1.30), from Red Mountain Pass. A factor compares the water that snow station measured with what the model forecast. No factor for ECMWF, so its runs are not adjusted.",
    );
    expect(all.unadjustedNote).toBe("");
  });

  it("GivenAFactor_WhenLinedUp_ThenTheAdjustedBandsAreOnTheFieldsHoursBesideTheRawOnes", () => {
    const api = withAdjustment();
    const raw = api.combined.hourly.snowTotal[40]!;
    const all = combined(api);
    expect(all.adjusted!.snowTotal).toHaveLength(times.length);
    expect(all.adjusted!.snowTotal[40]).toMatchObject({
      innerHigh: raw.p75 + 1,
      outerHigh: 20,
      members: 82,
    });
    expect(all.snowTotal).toEqual(combined(sampleProbabilities(forecast)).snowTotal);
    // Paired by time, not by position: a field that skips hours still gets the right band.
    const skipped = toProbabilityView(api, [times[0]!, times[40]!])!.ensembles[0]!;
    expect(skipped.adjusted!.snowTotal[1]).toEqual(all.adjusted!.snowTotal[40]);
  });

  it("GivenAdjustedChancesWithoutAdjustedBands_WhenLinedUp_ThenShowsNeitherSoTheyNeverDisagree", () => {
    const api = withAdjustment();
    delete api.combined.hourly.adjustedSnowTotal;
    expect(combined(api).adjusted).toBeNull();
  });

  it("GivenFactorsThatDiffer_WhenExplained_ThenGivesTheLowestToHighest", () => {
    const api = withAdjustment();
    api.models[1]!.adjustmentFactor = 1.1;
    const note = combined(api).adjusted!.note;
    expect(note).toContain("(× 1.10 to 1.30 by model family)");
    expect(note).not.toContain("No factor");
  });

  it("GivenOneEnsemble_WhenItHasNoFactor_ThenHasNoAdjustedRowsAndSaysSo", () => {
    const view = toProbabilityView(withAdjustment(), times)!;
    expect(pickEnsemble(view, "GfsEnsemble").adjusted!.note).toContain("(× 1.30)");
    const ecmwf = pickEnsemble(view, "EcmwfEnsemble");
    expect(ecmwf.adjusted).toBeNull();
    expect(ecmwf.unadjustedNote).toBe("No terrain adjustment is available for ECMWF.");
  });

  it("GivenNoFit_WhenLinedUp_ThenShowsNoAdjustedRowsAndNoNote", () => {
    const view = toProbabilityView(sampleProbabilities(forecast), times)!;
    for (const e of view.ensembles) {
      expect(e.adjusted).toBeNull();
      expect(e.unadjustedNote).toBe("");
    }
  });
});
