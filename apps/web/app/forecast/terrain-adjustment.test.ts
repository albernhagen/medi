import { describe, expect, it } from "vitest";
import { toHourly, toSnowDays, type ApiForecast } from "./forecast";
import { sampleForecast, withoutModels, withRunEnding, withStationFit } from "./sample";
import { terrainMathParagraphs } from "./snow-math";
import { factorLine, forecastTotals } from "./terrain-adjustment";

const base = sampleForecast();
const EVERY_MODEL = Object.fromEntries(base.models.map((m) => [m.id, 0.8]));

const totalsOf = (f: ApiForecast) => forecastTotals(f, toSnowDays(f, toHourly(f)));

describe("forecastTotals", () => {
  it("GivenDaysOfSnow_WhenTotalled_ThenTheRawTotalIsTheAverageRowAddedUp", () => {
    const days = toSnowDays(base, toHourly(base)).filter((d) => d.snow !== null);
    const totals = totalsOf(base)!;
    expect(totals.days).toBe(days.length);
    expect(totals.raw.snow).toBeCloseTo(
      days.reduce((sum, d) => sum + d.snow!.middle, 0),
      9,
    );
    expect(totals.raw.snow).toBeGreaterThan(1);
    expect(totals.raw.water).toBeGreaterThan(0);
  });

  it("GivenOneFactorForEveryModel_WhenTotalled_ThenTheAdjustedTotalIsTheRawTimesIt", () => {
    const { raw, adjustment } = totalsOf(withStationFit(base, EVERY_MODEL))!;
    expect(raw).toEqual(totalsOf(base)!.raw);
    expect(adjustment!.stationName).toBe("Mesa Lakes");
    expect(adjustment!.total.snow).toBeCloseTo(raw.snow * 0.8, 9);
    expect(adjustment!.total.water).toBeCloseTo(raw.water! * 0.8, 9);
    expect(adjustment!.unadjusted).toEqual([]);
    expect(factorLine(adjustment!)).toBe("× 0.80, from Mesa Lakes");
  });

  it("GivenAModelWithNoFactor_WhenTotalled_ThenItsRawNumbersCountInBothTotals", () => {
    const two = withoutModels(base, "NcepNbmConus", "GemSeamless", "EcmwfAifs025Single");
    // A factor of 1 changes nothing: leaving ECMWF out would move the total to GFS's own.
    const same = totalsOf(withStationFit(two, { GfsSeamless: 1 }))!;
    expect(same.adjustment!.total.snow).toBeCloseTo(same.raw.snow, 9);
    expect(same.adjustment!.total.water).toBeCloseTo(same.raw.water!, 9);

    const halved = totalsOf(withStationFit(two, { GfsSeamless: 0.5 }))!;
    const gfs = totalsOf(withoutModels(two, "EcmwIfs"))!;
    // Two models: the average drops by half of what GFS lost.
    expect(halved.adjustment!.total.snow).toBeCloseTo(halved.raw.snow - gfs.raw.snow / 4, 9);
    expect(halved.adjustment!.unadjusted.map((m) => m.name)).toEqual(["ECMWF"]);
  });

  it("GivenFactorsThatDiffer_WhenNamed_ThenGivesTheLowestToTheHighest", () => {
    const f = withStationFit(base, { EcmwIfs: 1.1, GfsSeamless: 0.82 }, "Red Mountain Pass");
    expect(factorLine(totalsOf(f)!.adjustment!)).toBe(
      "× 0.82 to 1.10 by model, from Red Mountain Pass",
    );
  });

  it("GivenNoUsableFactorOrNoStation_WhenTotalled_ThenOnlyTheRawTotalIsThere", () => {
    const fit = withStationFit(base, EVERY_MODEL);
    const cases: ApiForecast[] = [
      base,
      { ...base, adjustment: { status: "no_fit", reason: "None.", modelsWithoutFactor: [] } },
      // Adjusted, but the client dropped every model's bad factor.
      { ...base, adjustment: fit.adjustment! },
      withStationFit(base, EVERY_MODEL, " "),
      { ...fit, adjustment: { ...fit.adjustment!, status: "unavailable" } },
    ];
    for (const f of cases) {
      expect(totalsOf(f)).toEqual({ ...totalsOf(base)!, adjustment: null });
    }
  });

  it("GivenOnlyAModelOutsideTheAverageHasAFactor_WhenTotalled_ThenThereIsNoAdjustment", () => {
    const f = withStationFit(base, { GfsSeamless: 0.5 });
    const models = f.models.map((m) => (m.id === "GfsSeamless" ? { ...m, inConsensus: false } : m));
    expect(totalsOf({ ...f, models })!.adjustment).toBeNull();
  });

  it("GivenAnAdjustedHourMissing_WhenTotalled_ThenThatDayCountsRawNeverAsZero", () => {
    const f = withStationFit(withoutModels(base, "NcepNbmConus"), { GfsSeamless: 0.5 });
    const gfs = f.hourly.models.find((m) => m.model === "GfsSeamless")!;
    const whole = totalsOf(f)!;
    gfs.adjustedSnowfall = gfs.adjustedSnowfall!.map((v, i) => (i === 47 ? null : v));
    const gap = totalsOf(f)!;
    expect(gap.adjustment!.total.snow).toBeGreaterThan(whole.adjustment!.total.snow);
    expect(gap.adjustment!.total.snow).toBeLessThanOrEqual(gap.raw.snow);
  });

  it("GivenADayNoModelCovers_WhenTotalled_ThenCountsOnlyTheDaysBeforeIt", () => {
    const short = base.models.reduce((f, m) => withRunEnding(f, m.id, 30), base);
    expect(totalsOf(short)!.days).toBe(1);
    const none = base.models.reduce((f, m) => withRunEnding(f, m.id, 5), base);
    expect(totalsOf(none)).toBeNull();
  });
});

describe("terrainMathParagraphs", () => {
  it("GivenFactors_WhenExplained_ThenSaysTheMathTheStationAndEachModelsFactor", () => {
    const f = withStationFit(base, { EcmwIfs: 1.1, GfsSeamless: 0.82 }, "Red Mountain Pass");
    const [method, here] = terrainMathParagraphs(totalsOf(f)!.adjustment);
    expect(method).toMatch(/multiplies each model's water by a factor/);
    expect(method).toMatch(/raw total/);
    expect(here).toBe(
      "Here the factors come from Red Mountain Pass: 1.10 for ECMWF and 0.82 for GFS. NBM, GEM and AIFS have no factor, so their raw numbers count in both totals.",
    );
  });

  it("GivenNbmHasAFactor_WhenExplained_ThenSaysItsAdjustedSnowUsesTheHourlyRatio", () => {
    const f = withStationFit(withoutModels(base, "GemSeamless", "EcmwfAifs025Single", "EcmwIfs"), {
      NcepNbmConus: 0.9,
    });
    expect(terrainMathParagraphs(totalsOf(f)!.adjustment)[1]).toBe(
      "Here the factor comes from Mesa Lakes: 0.90 for NBM. GFS has no factor, so its raw numbers count in both totals. The adjusted snow of NBM uses the hourly ratio above, not the model's own, so it can change by more or less than the factor.",
    );
  });

  it("GivenNoAdjustment_WhenExplained_ThenStillSaysTheMathAndThatThereIsNoneHere", () => {
    const [method, here] = terrainMathParagraphs(null);
    expect(method).toMatch(/by a factor/);
    expect(here).toBe("No terrain adjustment is available here.");
  });
});
