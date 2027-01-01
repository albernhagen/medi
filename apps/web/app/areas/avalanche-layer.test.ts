import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { keySteps, SNOW_LAYERS } from "../forecast/maps";
import {
  areaInView,
  atSamePoint,
  cardFacts,
  countSentence,
  fitsOneRequest,
  groupCircles,
  monthBars,
  NO_FILTERS,
  pastSeasons,
  queryParams,
  rangeDays,
  rangeWords,
  readQuery,
} from "./avalanche-layer";
import {
  AVALANCHE_LAYER,
  avalancheLayers,
  avalanchesGeoJson,
  circleRadius,
  dotRadius,
  groupsGeoJson,
  RING,
} from "./avalanche-layer-style";
import { avalanche } from "./avalanche-sample";
import { LAYER, readMapColours, SNOW_OPACITY } from "./map-style";

const BOX = { west: -109.1, south: 36.9, east: -102, north: 41.1 };
const AREA = { ...BOX, widthPx: 420 };
const QUERY = { ...BOX, from: "2026-10-01", to: "2026-12-31", ...NO_FILTERS };

describe("the time range", () => {
  it.each([
    ["7", "2027-01-05", { from: "2026-12-29", to: "2027-01-05" }, "in the last 7 days"],
    ["30", "2027-03-01", { from: "2027-01-30", to: "2027-03-01" }, "in the last 30 days"],
    ["season", "2027-01-05", { from: "2026-10-01", to: "2027-01-05" }, "this season"],
    ["season", "2026-10-01", { from: "2026-10-01", to: "2026-10-01" }, "this season"],
    [
      "all",
      "2027-01-05",
      { from: "2010-10-01", to: "2027-01-05" },
      "in all seasons since October 2010",
    ],
    ["2019", "2027-01-05", { from: "2019-10-01", to: "2020-09-30" }, "in the 2019–20 season"],
  ])("Given_%s_On_%s_ThenItsDaysAndWords", (range, today, days, words) => {
    expect(rangeDays(range, today)).toEqual(days);
    expect(rangeWords(range)).toBe(words);
  });

  it("GivenADay_ThenThePastSeasonsGoBackToTheFirst_WithoutThisOne", () => {
    const seasons = pastSeasons("2026-09-30");
    expect(seasons[0]).toEqual({ value: "2024", words: "2024–25 season" });
    expect(seasons.at(-1)).toEqual({ value: "2010", words: "2010–11 season" });
    expect(pastSeasons("2026-10-01")[0]!.value).toBe("2025");
  });
});

describe("what is in view", () => {
  it("GivenABox_ThenItIsRoundedOutwardAndKeptOnTheWorld", () => {
    expect(
      areaInView({ west: -190, south: 36.90001, east: -101.99999, north: 41.10001 }, 420),
    ).toEqual({ west: -180, south: 36.9, east: -101.9999, north: 41.1001, widthPx: 420 });
  });

  it("GivenAMapWithNoSize_ThenNull", () => {
    expect(areaInView(BOX, 0)).toBeNull();
    expect(areaInView({ ...BOX, west: -190, east: -185 }, 420)).toBeNull();
  });

  it("GivenABoxLargerThanTheApiTakes_ThenItDoesNotFit", () => {
    expect(fitsOneRequest({ west: -170, south: 10, east: -50, north: 70 })).toBe(true);
    expect(fitsOneRequest({ west: -170.1, south: 10, east: -50, north: 70 })).toBe(false);
    expect(fitsOneRequest({ west: -170, south: 9.9, east: -50, north: 70 })).toBe(false);
  });
});

describe("the query", () => {
  it("GivenFilters_ThenOnlyTheChosenOnesAreSent_AndTheRouteReadsTheSameBack", () => {
    const query = { ...QUERY, size: "2", trigger: "person", month: "12" };
    const params = queryParams(query);
    expect(params.toString()).toBe(
      "west=-109.1&south=36.9&east=-102&north=41.1&from=2026-10-01&to=2026-12-31&size=2&trigger=person&month=12",
    );
    expect(readQuery(params)).toEqual(query);
    expect(readQuery(queryParams(QUERY))).toEqual(QUERY);
  });

  it.each([
    ["west", "x"],
    ["west", ""],
    ["west", "-181"],
    ["west", "-102"],
    ["north", "1e1"],
    ["north", "99"],
    ["from", "yesterday"],
    ["to", "2026-12-31&x=1"],
    ["size", "9"],
    ["trigger", "skier"],
    ["aspect", "NNE"],
    ["elevation", "alpine"],
    ["month", "13"],
  ])("Given_%s_Is_%s_ThenItIsRefused", (name, value) => {
    const params = queryParams(QUERY);
    params.set(name, value);
    expect(readQuery(params)).toBeNull();
  });
});

describe("the circles of a grouped answer", () => {
  it("GivenGroupsCloserThanAFinger_ThenTheLargestTakesThemInAndNoneIsLost", () => {
    // 420 px for 7.1 degrees: half a degree is 30 px.
    const groups = [
      { latitude: 39, longitude: -106, count: 5 },
      { latitude: 39, longitude: -106.5, count: 40 },
      { latitude: 39, longitude: -104, count: 7 },
    ];
    expect(groupCircles(groups, AREA)).toEqual([
      { id: "group-0", latitude: 39, longitude: -106.5, count: 45 },
      { id: "group-1", latitude: 39, longitude: -104, count: 7 },
    ]);
    // Closer in, each has its own.
    expect(groupCircles(groups, { ...AREA, west: -107, east: -103.5 })).toHaveLength(3);
  });

  it("GivenACircle_ThenItsNumberIsWrittenAndFits", () => {
    const circles = [{ id: "group-0", latitude: 39, longitude: -106, count: 1204 }];
    const [feature] = groupsGeoJson({ avalanches: [], circles, chosen: null }).features;
    expect(feature).toMatchObject({
      properties: { id: "group-0", count: "1,204", radius: circleRadius(1204) },
      geometry: { coordinates: [-106, 39] },
    });
    expect(circleRadius(12345)).toBeGreaterThan(circleRadius(7));
  });
});

describe("the dots", () => {
  it("GivenAvalanches_ThenEachIsSizedBySizeAndMarkedByTrigger", () => {
    expect([null, 1, 2.5, 5].map(dotRadius)).toEqual([5, 6, 9, 14]);
    const { features } = avalanchesGeoJson({
      avalanches: [avalanche(), avalanche({ id: "r2.1", size: null, trigger: "other" })],
      circles: [],
      chosen: "r1.1",
    });
    expect(features.map((f) => f.properties)).toEqual([
      { id: "r1.1", trigger: "person", radius: 9, chosen: true },
      { id: "r2.1", trigger: "unknown", radius: 5, chosen: false },
    ]);
  });

  it("GivenTheMapsColours_ThenEachTriggerDiffersInFillOrOutline_WithNoDangerColour", () => {
    const danger = { 1: "d1", 2: "d2", 3: "d3", 4: "d4", 5: "d5" };
    const colours = { danger, outline: "quiet", pin: "ink", halo: "ground", picked: "link" };
    const [points] = avalancheLayers(colours, ["Noto"]);
    const looks = ["natural", "person", "explosive", "unknown"].map((trigger) =>
      (["circle-color", "circle-stroke-color"] as const).map((paint) => {
        const match = points!.paint![paint] as unknown[];
        const at = match.indexOf(trigger);
        return at > 0 ? match[at + 1] : match.at(-1);
      }),
    );
    expect(looks).toEqual([
      ["ground", "ink"],
      ["link", "ink"],
      ["ground", "link"],
      ["quiet", "ground"],
    ]);
    expect(JSON.stringify(points)).not.toMatch(/"d\d"/);
    expect(Object.values(LAYER)).not.toContain(points!.id);
  });
});

describe("a ringed dot on the snow (MEDI-812)", () => {
  const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
  const colours = readMapColours(
    (name) => css.match(new RegExp(`${name}:\\s*(#[0-9a-f]{6})`, "i"))?.[1] ?? "",
  );
  const rgb = (hex: string) => [1, 3, 5].map((i) => Number.parseInt(hex.slice(i, i + 2), 16));
  const luminance = (channels: number[]) => {
    const [r, g, b] = channels.map((c) =>
      c / 255 <= 0.04045 ? c / 255 / 12.92 : ((c / 255 + 0.055) / 1.055) ** 2.4,
    );
    return 0.2126 * r! + 0.7152 * g! + 0.0722 * b!;
  };
  const contrast = (a: number[], b: number[]) => {
    const [low, high] = [luminance(a), luminance(b)].sort((x, y) => x - y);
    return (high! + 0.05) / (low! + 0.05);
  };

  it("GivenARingedMap_ThenTheRingIsUnderTheDot_AndOutsideItsOutline", () => {
    const [ring, points] = avalancheLayers(colours, ["Noto"], true);
    expect([ring!.id, points!.id]).toEqual([AVALANCHE_LAYER.rings, AVALANCHE_LAYER.points]);
    expect(ring!.paint).toMatchObject({
      "circle-radius": ["+", ["get", "radius"], points!.paint!["circle-stroke-width"], RING.light],
      "circle-color": colours.halo,
      "circle-stroke-color": colours.pin,
      "circle-stroke-width": RING.dark,
    });
    expect(avalancheLayers(colours, ["Noto"]).map(({ id }) => id)).not.toContain(
      AVALANCHE_LAYER.rings,
    );
  });

  it("GivenAnyOfNoaasSnowColours_ThenTheRingsLightOrDarkStandsOut_InBothThemes", () => {
    // The base map is light in both themes, so its tokens have one value each.
    expect(css.match(/--map-(ground|ink):/g)).toHaveLength(2);
    const ground = rgb(colours.halo);
    for (const layer of SNOW_LAYERS) {
      for (const { colour } of keySteps(layer, "imperial")) {
        const drawn = rgb(colour).map((c, i) => c * SNOW_OPACITY + ground[i]! * (1 - SNOW_OPACITY));
        const best = Math.max(contrast(drawn, ground), contrast(drawn, rgb(colours.pin)));
        expect(best, `${layer} ${colour}`).toBeGreaterThanOrEqual(3);
      }
    }
  });
});

describe("the card", () => {
  it("GivenAnAvalanche_ThenItsFactsInWords", () => {
    expect(cardFacts(avalanche())).toEqual([
      { name: "Size", value: "2.5 of 5" },
      { name: "Trigger", value: "Person" },
      { name: "Aspect", value: "North, northeast" },
      { name: "Elevation", value: "Near treeline" },
      { name: "Problem", value: "Storm slab" },
      { name: "Location as reported", value: "39.120, -106.340" },
    ]);
  });

  it("GivenNothingButAPoint_ThenEachFactSaysItWasNotReported", () => {
    const bare = avalanche({
      size: null,
      trigger: "unknown",
      aspects: [],
      elevations: ["somewhere"],
      problem: "newCode",
    });
    expect(cardFacts(bare).map((f) => f.value)).toEqual([
      ...Array.from({ length: 5 }, () => "Not reported"),
      "39.120, -106.340",
    ]);
  });

  it("GivenOneReportsAvalanches_ThenTheyAreTogetherAtItsPoint", () => {
    const all = [avalanche(), avalanche({ id: "r1.2" }), avalanche({ id: "r2.1", latitude: 39.2 })];
    expect(atSamePoint(all, all[1]!).map((a) => a.id)).toEqual(["r1.1", "r1.2"]);
  });
});

describe("the pattern", () => {
  it("GivenMonths_ThenTheBarsRunInTheSeasonsOrderWithNoGapLeftOut", () => {
    expect(
      monthBars([
        { month: 2, count: 50 },
        { month: 12, count: 100 },
      ]),
    ).toEqual([
      { month: "December", count: 100, share: 1 },
      { month: "January", count: 0, share: 0 },
      { month: "February", count: 50, share: 0.5 },
    ]);
    expect(monthBars([])).toEqual([]);
  });

  it("GivenACount_ThenTheSentenceSaysWhatItCovers", () => {
    expect(countSentence(1, "this season")).toBe("1 avalanche reported in this view this season.");
    expect(countSentence(1204, "in the last 7 days")).toBe(
      "1,204 avalanches reported in this view in the last 7 days.",
    );
  });
});
