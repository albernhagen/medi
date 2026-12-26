import { describe, expect, it, vi } from "vitest";
import {
  avalancheWords,
  codeWords,
  distanceWords,
  instabilityWords,
  lookUpReports,
  reportDay,
  reportsShown,
  type ApiPublicReport,
} from "./avalanche-reports";
import type { ForecastState } from "./forecast";
import { sampleForecast } from "./sample";

const report = (i: number): ApiPublicReport => ({
  id: `id-${i}`,
  date: "2026-12-24",
  distanceMiles: 1.25,
  title: `Report ${i}`,
  region: "Selkirks",
  activities: ["snowmobiling", "iceClimbing"],
  sawAvalanche: false,
  instability: [],
  comments: "",
  avalanches: [],
});

const input = { latitude: "51.3", longitude: "-117.52" };
const ready = (countryCode: string): ForecastState => {
  const f = sampleForecast();
  return { status: "ready", input, forecast: { ...f, point: { ...f.point, countryCode } } };
};

describe("public report words", () => {
  it.each([
    ["shootingCracks", "Shooting cracks"],
    ["whumpfing", "Whumpfing"],
    ["belowTreeline", "Below treeline"],
    ["deepPersistentSlab", "Deep persistent slab"],
    ["iceClimbing", "Ice climbing"],
  ])("GivenTheCode %s_ThenTheWordsAre %s", (code, words) => {
    expect(codeWords(code)).toBe(words);
  });

  it("GivenReportFacts_ThenTheyReadInPlainWords", () => {
    expect(reportDay("2026-12-24")).toBe("Thursday, Dec 24");
    expect(reportDay("odd")).toBe("odd");
    expect(distanceWords(0.4)).toBe("Under a mile away");
    expect(distanceWords(12.44)).toBe("12.4 miles away");
    expect(instabilityWords(["none"])).toBe("No signs of instability");
    expect(instabilityWords(["windLoading", "newSnow"])).toBe(
      "Signs of instability: Wind loading, New snow",
    );
    expect(instabilityWords([])).toBeNull();
    expect(
      avalancheWords({ size: "", aspect: "", elevation: "alpine", trigger: "", problem: "" }),
    ).toBe("Alpine");
    expect(
      avalancheWords({
        size: "unsure",
        aspect: "N, NE",
        elevation: "alpine",
        trigger: "remote",
        problem: "unsure",
      }),
    ).toBe("N and NE aspects, alpine, remote trigger");
    expect(
      avalancheWords({ size: "", aspect: "", elevation: "", trigger: "", problem: "" }),
    ).toBeNull();
  });
});

describe("reportsShown", () => {
  it("GivenNoAnswerOrAFailure_ThenFailed", () => {
    expect(reportsShown(null)).toEqual({ kind: "failed" });
    expect(reportsShown({ ok: false })).toEqual({ kind: "failed" });
  });

  it("GivenNoReports_ThenNone", () => {
    expect(reportsShown({ ok: true, reports: { reports: [], total: 0 } })).toEqual({
      kind: "none",
    });
  });

  it("GivenReportsFoundButNoneReadable_ThenFailedNotNone", () => {
    expect(reportsShown({ ok: true, reports: { reports: [], total: 2 } })).toEqual({
      kind: "failed",
    });
  });

  it("GivenTwelveOfThirty_ThenFiveFirstSevenMoreAndTheTotal", () => {
    const reports = Array.from({ length: 12 }, (_, i) => report(i));
    const shown = reportsShown({ ok: true, reports: { reports, total: 30 } });
    if (shown.kind !== "list") throw new Error(shown.kind);
    expect(shown.first.map((r) => r.title)).toEqual([0, 1, 2, 3, 4].map((i) => `Report ${i}`));
    expect(shown.rest).toHaveLength(7);
    expect(shown.total).toBe(30);
    expect(shown.first[0]!.context).toBe("Selkirks. Snowmobiling, ice climbing.");
  });

  it("GivenNoAvalancheSeen_ThenItsAvalanchesAreNotListed", () => {
    const r = {
      ...report(0),
      avalanches: [{ size: "1", aspect: "", elevation: "", trigger: "", problem: "" }],
    };
    const shown = reportsShown({ ok: true, reports: { reports: [r], total: 1 } });
    if (shown.kind !== "list") throw new Error(shown.kind);
    expect(shown.first[0]!.avalanches).toEqual([]);
  });
});

describe("lookUpReports", () => {
  it("GivenACanadianPoint_ThenAsksTheSource", async () => {
    const source = { getPublicReports: vi.fn(async () => ({ ok: false }) as const) };
    await lookUpReports(ready("CA"), source);
    expect(source.getPublicReports).toHaveBeenCalledWith({ latitude: 51.3, longitude: -117.52 });
  });

  it.each(["us", ""])("GivenCountry %j_ThenNoCall", async (country) => {
    const source = { getPublicReports: vi.fn(async () => ({ ok: false }) as const) };
    expect(await lookUpReports(ready(country), source)).toBeNull();
    expect(source.getPublicReports).not.toHaveBeenCalled();
  });
});
