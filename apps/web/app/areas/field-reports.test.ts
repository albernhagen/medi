import { describe, expect, it } from "vitest";
import { groupCircles, readQuery, queryParams, NO_FILTERS } from "./avalanche-layer";
import { fieldReport, fieldReports } from "./avalanche-sample";
import { milesBetween, reportFacts, reportsSentence, signsText } from "./field-reports";
import { groupScale, REPORT_IMAGE, reportImages } from "./field-reports-style";

describe("a field report's words (MEDI-813)", () => {
  it.each([
    [{ cracking: true, collapsing: true }, "Cracking and collapsing"],
    [{ cracking: true }, "Cracking"],
    [{ collapsing: true }, "Collapsing"],
    [{ noSigns: true }, "No cracking or collapsing"],
    [{}, "Not reported"],
  ])("Given_%o_ThenItsSignsAre_%s", (signs, words) => {
    expect(signsText(fieldReport(signs))).toBe(words);
  });

  it("GivenTheArea_ThenTheDistanceInTheAccountsUnits_AndNoneWithoutIt", () => {
    const area = { name: "Denver", latitude: 39.7392, longitude: -104.9903 };
    const boulder = fieldReport({ latitude: 40.015, longitude: -105.2705 });
    expect(milesBetween(area, boulder)).toBeCloseTo(24.2, 0);
    expect(reportFacts(boulder, area, "imperial")[0]!.value).toBe("24 miles from Denver");
    expect(reportFacts(boulder, area, "metric")[0]!.value).toBe("39 km from Denver");
    expect(reportFacts(boulder, undefined, "imperial").map(({ name }) => name)).toEqual([
      "Signs of instability",
    ]);
  });

  it("GivenOneReport_ThenTheSentenceIsSingular", () => {
    expect(reportsSentence(fieldReports([fieldReport({ cracking: true })]), "this season")).toBe(
      "1 field report in this view this season, noting cracking or collapsing.",
    );
  });
});

describe("the request and the marks", () => {
  const box = { west: -108, south: 39, east: -107, north: 39.3 };

  it("GivenInclude_ThenItGoesThereAndBack_AndAnythingElseIsRefused", () => {
    const query = { ...box, from: "2026-12-01", to: "2026-12-31", ...NO_FILTERS };
    for (const include of ["reports", "onlyReports", undefined] as const) {
      expect(readQuery(queryParams({ ...query, include }))).toEqual({ ...query, include });
    }
    expect(readQuery(new URLSearchParams(`${queryParams(query)}&include=`))).toBeNull();
  });

  it("GivenGroupsCloserThanAFinger_ThenTheirSignsAddUpToo", () => {
    const at = (longitude: number) => ({ latitude: 39.1, longitude });
    const groups = [
      { ...at(-107.5), count: 5, unstable: 0 },
      { ...at(-107.49), count: 3, unstable: 2 },
      { ...at(-107.1), count: 1, unstable: 0 },
    ];
    expect(groupCircles(groups, { ...box, widthPx: 400 }, "report-group")).toEqual([
      { id: "report-group-0", ...at(-107.5), count: 8, unstable: 2 },
      { id: "report-group-1", ...at(-107.1), count: 1, unstable: 0 },
    ]);
  });

  it("GivenThePictures_ThenDiamondsThatDifferInTheirMiddle_WithClearCorners", () => {
    const danger = { 1: "", 2: "", 3: "", 4: "", 5: "" };
    const colours = { danger, outline: "#555555", pin: "#0a0a0a", halo: "#fff", picked: "#0000ff" };
    const images = reportImages(colours);
    expect(images.map(({ id }) => id)).toEqual(Object.values(REPORT_IMAGE));
    const middles = images.map(({ image: { width, height, data } }) => {
      expect([width, data.length]).toEqual([height, width * height * 4]);
      expect([data[3], data.at(-1)]).toEqual([0, 0]);
      const middle = (width * (height / 2) + width / 2) * 4;
      return [...data.slice(middle, middle + 4)];
    });
    const [light, dark] = [
      [255, 255, 255, 255],
      [10, 10, 10, 255],
    ];
    expect(middles).toEqual([light, dark, light, dark]);
    expect([1, 30, 99_999].map(groupScale)).toEqual([18 / 34, 22 / 34, 1]);
  });
});
