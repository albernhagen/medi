import { describe, expect, it, vi } from "vitest";
import { toApiAvalancheForecast } from "../../lib/medi-api-client";
import {
  asksAvalanche,
  avalancheShown,
  dangerLabel,
  dangerRows,
  dangerText,
  likelihoodWords,
  lookUpAvalanche,
  observationsLink,
  sizeWords,
  toProblems,
  zoneName,
  type ApiAvalancheForecast,
  type ApiDangerDay,
  type AvalancheResult,
} from "./avalanche-forecast";
import type { ForecastState } from "./forecast";
import { sampleAvalancheBody, sampleForecast } from "./sample";

const forecast = (change: Partial<ApiAvalancheForecast> = {}): ApiAvalancheForecast => ({
  ...toApiAvalancheForecast(sampleAvalancheBody())!,
  ...change,
});
const ok = (f: ApiAvalancheForecast = forecast()): AvalancheResult => ({ ok: true, forecast: f });
const day = (
  upper: number | null,
  middle: number | null,
  lower: number | null,
  name = "today",
): ApiDangerDay => ({
  day: name,
  upper: { level: upper },
  middle: { level: middle },
  lower: { level: lower },
});

describe("danger", () => {
  it("GivenTheSampleDay_WhenMapped_ThenListsTopBandFirstWithNumberAndWord", () => {
    const rows = dangerRows(forecast().danger[0]!);
    expect(rows.map((r) => `${r.label}, ${r.bandName}`)).toEqual([
      "4 High, Above treeline",
      "4 High, Near treeline",
      "3 Considerable, Below treeline",
    ]);
  });

  it("GivenNoRating_WhenMapped_ThenSaysNoRatingWithoutALevel", () => {
    const rows = dangerRows(day(null, 2, 1));
    expect(rows.map((r) => r.level)).toEqual([null, 2, 1]);
    expect(rows.map((r) => r.label)).toEqual(["No rating", "2 Moderate", "1 Low"]);
    expect(dangerLabel(5)).toBe("5 Extreme");
    expect(dangerLabel(0)).toBe("No rating");
  });

  it("GivenADay_WhenWritten_ThenGroupsBandsWithTheSameRating", () => {
    expect(dangerText(dangerRows(day(3, 3, 3)))).toBe(
      "3 Considerable above, near and below treeline",
    );
    expect(dangerText(dangerRows(day(4, 3, 3)))).toBe(
      "4 High above treeline, 3 Considerable near and below treeline",
    );
    expect(dangerText(dangerRows(day(null, 1, 1)))).toBe(
      "No rating above treeline, 1 Low near and below treeline",
    );
    expect(dangerText(dangerRows(day(null, null, null)))).toBe("No rating");
  });
});

describe("problems", () => {
  it("GivenTheSampleProblems_WhenMapped_ThenUsesTheCentersWords", () => {
    const [persistent, wind] = toProblems(forecast().problems);
    expect(persistent!.name).toBe("Persistent Slab");
    expect(persistent!.likelihood).toBe("Very likely");
    expect(persistent!.size).toBe("Size 1 to 2");
    expect(persistent!.locations.has("north upper")).toBe(true);
    expect(persistent!.locationText).toBe(
      "north, northeast, east, northwest above treeline; north, northeast, east, northwest near treeline; north, northeast, east, northwest below treeline",
    );
    expect(wind!.name).toBe("Wind Slab");
    expect(wind!.locationText).not.toContain("below treeline");
  });

  it("GivenTetonsSizesAndMissingValues_WhenWorded_ThenKeepsTheCentersNumbers", () => {
    expect(sizeWords({ min: 1, max: 1.5 })).toBe("Size 1 to 1.5");
    expect(sizeWords({ min: 2, max: 2 })).toBe("Size 2");
    expect(likelihoodWords("almostCertain")).toBe("Almost certain");
    const [p] = toProblems([
      { name: "Loose Wet", rank: 1, likelihood: null, size: null, locations: [], discussion: "" },
    ]);
    expect(p).toMatchObject({ likelihood: null, size: null, locationText: "" });
  });

  it("GivenProblemsOutOfOrder_WhenMapped_ThenThePrimaryComesFirst", () => {
    const [a, b] = forecast().problems;
    expect(toProblems([b!, a!]).map((p) => p.rank)).toEqual([1, 2]);
  });
});

describe("avalancheShown", () => {
  it("GivenACurrentForecast_WhenShown_ThenHasTodayAndTomorrow", () => {
    const shown = avalancheShown(ok());
    expect(shown.kind).toBe("forecast");
    if (shown.kind !== "forecast") return;
    expect(shown.today!.map((r) => r.level)).toEqual([4, 4, 3]);
    expect(shown.tomorrow!.map((r) => r.level)).toEqual([3, 3, 3]);
  });

  it("GivenAnExpiredForecast_WhenShown_ThenItIsOnlyExpiredWhateverElseItHas", () => {
    expect(avalancheShown(ok(forecast({ expired: true }))).kind).toBe("expired");
    expect(avalancheShown(ok(forecast({ expired: true, linkOnly: true }))).kind).toBe("expired");
    expect(avalancheShown(ok(forecast({ expired: true, kind: "summary" }))).kind).toBe("expired");
  });

  it("GivenLinkOnly_WhenShown_ThenGivesTheZonesSingleRating", () => {
    const shown = avalancheShown(
      ok(forecast({ linkOnly: true, overallDanger: { level: 2 }, danger: [], problems: [] })),
    );
    expect(shown).toMatchObject({ kind: "link_only", overall: { level: 2, label: "2 Moderate" } });
    const none = avalancheShown(ok(forecast({ linkOnly: true, overallDanger: null })));
    expect(none).toMatchObject({ kind: "link_only", overall: { level: null, label: "No rating" } });
  });

  it("GivenASummary_WhenShown_ThenHasNoDanger", () => {
    expect(avalancheShown(ok(forecast({ kind: "summary", danger: [] })))).toMatchObject({
      kind: "summary",
    });
  });

  it("GivenAForecastWithNoDays_WhenShown_ThenTodayIsMissing", () => {
    expect(avalancheShown(ok(forecast({ danger: [] })))).toMatchObject({
      kind: "forecast",
      today: null,
      tomorrow: null,
    });
  });

  it("GivenEachFailure_WhenShown_ThenEachHasItsOwnKind", () => {
    const kinds = (["no_zone", "off_season", "no_forecast", "unavailable"] as const).map(
      (failure) => avalancheShown({ ok: false, failure }).kind,
    );
    expect(kinds).toEqual(["no_zone", "off_season", "no_forecast", "failed"]);
    expect(avalancheShown(null).kind).toBe("failed");
  });
});

describe("links and names", () => {
  it("GivenCaic_WhenLinkingObservations_ThenOpensItsFieldReports", () => {
    expect(observationsLink(forecast().center)).toEqual({
      url: "https://avalanche.state.co.us/observations/view-field-reports",
      reports: true,
    });
    expect(observationsLink({ id: "NWAC", name: "NWAC", url: "https://nwac.us/" })).toEqual({
      url: "https://nwac.us/",
      reports: false,
    });
    expect(observationsLink({ id: "X", name: "X", url: null })).toBeNull();
  });

  it("GivenCaicsZoneName_WhenNamed_ThenLeavesItOut", () => {
    expect(zoneName(forecast({ zone: { name: "CAIC zone", url: null } }))).toBeNull();
    expect(zoneName(forecast({ zone: { name: "Snoqualmie Pass", url: null } }))).toBe(
      "Snoqualmie Pass",
    );
  });
});

describe("lookUpAvalanche", () => {
  const input = { latitude: "39.11539", longitude: "-107.65840" };
  const us: ForecastState = { status: "ready", input, forecast: sampleForecast() };
  const f = sampleForecast();
  const canada: ForecastState = {
    status: "ready",
    input,
    forecast: { ...f, point: { ...f.point, countryCode: "CA" } },
  };

  it("GivenEachPoint_WhenDeciding_ThenNeverAsksForACanadianOrUncoveredPoint", () => {
    expect(asksAvalanche(us)).toBe(true);
    expect(asksAvalanche(canada)).toBe(false);
    expect(asksAvalanche({ status: "failed", input, failure: "daily_limit" })).toBe(true);
    expect(asksAvalanche({ status: "failed", input, failure: "unavailable" })).toBe(true);
    expect(asksAvalanche({ status: "failed", input, failure: "not_covered" })).toBe(false);
    expect(asksAvalanche({ status: "form", input, errors: {} })).toBe(false);
  });

  it("GivenAUsPoint_WhenLookedUp_ThenAsksForTheTypedPoint", async () => {
    const source = { getAvalancheForecast: vi.fn(() => Promise.resolve(ok())) };
    expect(await lookUpAvalanche(us, source)).toEqual(ok());
    expect(source.getAvalancheForecast).toHaveBeenCalledWith({
      latitude: 39.11539,
      longitude: -107.6584,
    });
  });

  it("GivenACanadianPoint_WhenLookedUp_ThenMakesNoCall", async () => {
    const source = { getAvalancheForecast: vi.fn(() => Promise.resolve(ok())) };
    expect(await lookUpAvalanche(canada, source)).toBeNull();
    expect(source.getAvalancheForecast).not.toHaveBeenCalled();
  });
});
