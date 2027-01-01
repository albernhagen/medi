import { describe, expect, it } from "vitest";
import {
  LABEL,
  MAX_WIDTH,
  MIN_WIDTH,
  WORLD,
  dangerLabel,
  elevationText,
  initialView,
  isClick,
  labelLines,
  lookupFailureText,
  onWorld,
  pan,
  placeLabels,
  pointAt,
  project,
  touchedPin,
  unitsPerPixel,
  unproject,
  viewAcross,
  viewBounds,
  viewBox,
  zoneAt,
  zoneLine,
  zonePath,
  zoom,
  type MapZone,
  type PinMark,
  type ZonesResult,
} from "./areas-map";

// A square zone from -108 to -107 longitude and 39 to 40 latitude, with a hole in its middle.
const square: MapZone = {
  id: "2690",
  zone: "Grand Mesa",
  center: "Colorado Avalanche Information Center",
  danger: 3,
  polygons: [
    [
      [
        [-108, 39],
        [-107, 39],
        [-107, 40],
        [-108, 40],
        [-108, 39],
      ],
      [
        [-107.6, 39.4],
        [-107.4, 39.4],
        [-107.4, 39.6],
        [-107.6, 39.6],
        [-107.6, 39.4],
      ],
    ],
  ],
};
const unrated: MapZone = {
  ...square,
  id: "2691",
  zone: "Sawatch",
  danger: null,
  polygons: [
    [
      [
        [-107, 39],
        [-106, 39],
        [-106, 40],
        [-107, 40],
        [-107, 39],
      ],
    ],
  ],
};
const loaded: ZonesResult = { ok: true, zones: [square, unrated], sources: [] };

describe("zoneAt", () => {
  it("GivenAPointInsideAZone_WhenLookedUp_ThenThatZone", () => {
    expect(zoneAt([square], { latitude: 39.1, longitude: -107.9 })?.zone).toBe("Grand Mesa");
  });

  it("GivenAPointInAZonesHole_WhenLookedUp_ThenNoZone", () => {
    expect(zoneAt([square], { latitude: 39.5, longitude: -107.5 })).toBeUndefined();
  });

  it("GivenAPointOutsideEveryZone_WhenLookedUp_ThenNoZone", () => {
    expect(zoneAt([square, unrated], { latitude: 45, longitude: -100 })).toBeUndefined();
  });
});

describe("zoneLine", () => {
  it("GivenARatedZone_WhenTheCardShowsIt_ThenZoneCenterAndLevel", () => {
    expect(zoneLine(loaded, { latitude: 39.1, longitude: -107.9 })).toEqual({
      zone: "Grand Mesa, Colorado Avalanche Information Center",
      danger: 3,
      note: null,
    });
  });

  it("GivenARatingForALaterDay_WhenTheCardShowsIt_ThenThatDayIsNamed", () => {
    const evening: ZonesResult = {
      ok: true,
      zones: [{ ...square, ratingDate: "2027-01-01" }],
      sources: [],
    };
    expect(zoneLine(evening, { latitude: 39.1, longitude: -107.9 }).laterDay).toBe("Fri Jan 1");
  });

  it("GivenAnUnratedZone_WhenTheCardShowsIt_ThenNoRatingAndNoLevel", () => {
    expect(zoneLine(loaded, { latitude: 39.5, longitude: -106.5 })).toMatchObject({
      danger: null,
      note: "No rating",
    });
  });

  it("GivenNoZoneAtThePoint_WhenTheCardShowsIt_ThenSaysSo", () => {
    expect(zoneLine(loaded, { latitude: 45, longitude: -100 }).note).toBe(
      "Not in an avalanche forecast zone.",
    );
  });

  it("GivenTheZonesFailed_WhenTheCardShowsIt_ThenSaysTheDangerIsUnavailable", () => {
    expect(zoneLine({ ok: false }, { latitude: 39.1, longitude: -107.9 })).toEqual({
      zone: null,
      danger: null,
      note: "Avalanche danger isn't available.",
    });
  });
});

describe("projection", () => {
  it("GivenAPoint_WhenProjectedAndBack_ThenTheSamePointToFiveDecimals", () => {
    const point = { latitude: 39.11539, longitude: -107.6584 };
    expect(unproject(project(point))).toEqual(point);
  });

  it("GivenTheEquatorAndGreenwich_WhenProjected_ThenTheMiddleOfTheWorld", () => {
    expect(project({ latitude: 0, longitude: 0 })).toEqual({ x: WORLD / 2, y: WORLD / 2 });
  });

  it("GivenAZone_WhenDrawn_ThenOneClosedPathPerRing", () => {
    const d = zonePath(square);
    expect(d.match(/M/g)).toHaveLength(2);
    expect(d.match(/Z/g)).toHaveLength(2);
  });
});

describe("view", () => {
  it("GivenNoSavedAreas_WhenTheMapOpens_ThenTheWestInView", () => {
    const view = initialView([]);
    const centre = unproject(view);
    expect(centre.longitude).toBeCloseTo(-112, 3);
    expect(centre.latitude).toBeCloseTo(46, 3);
  });

  it("GivenOneSavedArea_WhenTheMapOpens_ThenCentredOnItAtLeastThreeDegreesAcross", () => {
    const view = initialView([{ latitude: 39.1, longitude: -107.6 }]);
    expect(unproject(view).longitude).toBeCloseTo(-107.6, 3);
    expect(view.width).toBeCloseTo((WORLD / 360) * 3, 6);
  });

  it("GivenTwoFarAreas_WhenTheMapOpens_ThenBothAreInView", () => {
    const a = { latitude: 39, longitude: -107 };
    const b = { latitude: 47, longitude: -121 };
    const view = initialView([a, b]);
    for (const p of [a, b].map(project)) {
      expect(Math.abs(p.x - view.x)).toBeLessThan(view.width / 2);
      expect(Math.abs(p.y - view.y)).toBeLessThan(view.width / 2);
    }
  });

  it("GivenAView_WhenZoomedPastEitherEnd_ThenStopsAtTheLimit", () => {
    const view = initialView([]);
    expect(zoom(view, 1e6).width).toBe(MIN_WIDTH);
    expect(zoom(view, 1e-6).width).toBe(MAX_WIDTH);
  });

  it("GivenAView_WhenPanned_ThenTheCentreMovesAndTheWidthStays", () => {
    expect(pan({ x: 10, y: 20, width: 5 }, 1, -2)).toEqual({ x: 11, y: 18, width: 5 });
  });

  it("GivenAView_WhenPannedPastTheDateLine_ThenTheCentreStaysOnTheWorld", () => {
    const east = pan(initialView([]), WORLD * 2, 0);
    expect(east.x).toBe(WORLD);
    expect(unproject(east).longitude).toBe(180);
    const northWest = pan(initialView([]), -WORLD * 2, -WORLD * 2);
    expect(northWest).toMatchObject({ x: 0, y: 0 });
    const centre = unproject(northWest);
    expect(centre.longitude).toBe(-180);
    expect(centre.latitude).toBeLessThanOrEqual(85.1);
  });

  it("GivenAPointOffTheWorld_WhenChecked_ThenNotOnTheWorld", () => {
    expect(onWorld({ x: WORLD / 2, y: WORLD / 2 })).toBe(true);
    expect(onWorld({ x: 0, y: WORLD })).toBe(true);
    expect(onWorld({ x: WORLD + 26, y: WORLD / 2 })).toBe(false);
    expect(onWorld({ x: -1, y: WORLD / 2 })).toBe(false);
    expect(onWorld({ x: WORLD / 2, y: -1 })).toBe(false);
    expect(onWorld({ x: WORLD / 2, y: WORLD + 1 })).toBe(false);
  });

  it("GivenAView_WhenWritten_ThenTheViewBoxIsCentredOnIt", () => {
    expect(viewBox({ x: 100, y: 100, width: 10 })).toBe("95 95 10 10");
  });

  it.each([
    ["the wide phone frame", { left: 16, top: 80, width: 328, height: 320 }, 320],
    ["the square desktop frame", { left: 48, top: 160, width: 420, height: 420 }, 420],
  ])("Given %s_WhenAPlaceIsPressed_ThenThePointUnderThePointer", (_name, frame, side) => {
    const view = { x: 100, y: 200, width: 10 };
    expect(unitsPerPixel(view, frame)).toBeCloseTo(10 / side);
    const middle = { x: frame.left + frame.width / 2, y: frame.top + frame.height / 2 };
    expect(pointAt(view, frame, middle)).toEqual({ x: 100, y: 200 });
    const right = pointAt(view, frame, { x: middle.x + side / 2, y: middle.y - side / 4 });
    expect(right.x).toBeCloseTo(105);
    expect(right.y).toBeCloseTo(197.5);
  });
});

describe("pin labels", () => {
  it("GivenANameAndASnowRange_WhenWritten_ThenTheNameIsAboveTheRange", () => {
    expect(labelLines("Mesa Lakes", "6.0–14.0″")).toEqual(["Mesa Lakes", "6.0–14.0″"]);
    expect(labelLines("Mesa Lakes", "")).toEqual(["Mesa Lakes"]);
  });

  it("GivenA60CharacterName_WhenWritten_ThenItIsCutToFitAPhone", () => {
    const [name] = labelLines("x".repeat(60), "");
    expect(name).toHaveLength(LABEL.maxChars);
    expect(name!.endsWith("…")).toBe(true);
  });

  it("GivenPinsCloseTogether_WhenLabelled_ThenUnderElseOverThePinElseLeftOut", () => {
    const lines = ["Mesa Lakes", "6.0–14.0″"];
    const tops = placeLabels([
      { id: "first", x: 100, y: 100, lines },
      { id: "beside", x: 260, y: 100, lines },
      // Its label would cover the first one's under it, so it goes over the pin.
      { id: "above", x: 130, y: 85, lines },
      // No room on either side.
      { id: "crowded", x: 102, y: 84, lines },
    ]);
    expect(tops.get("first")).toBe(LABEL.gap);
    expect(tops.get("beside")).toBe(LABEL.gap);
    expect(tops.get("above")).toBe(-LABEL.gap - 2 * LABEL.line);
    expect(tops.has("crowded")).toBe(false);
  });

  it("GivenACrowdedPinIsChosen_WhenLabelled_ThenItsLabelStillShows", () => {
    const lines = ["Mesa Lakes"];
    const crowd = [
      { id: "under", x: 100, y: 120, lines },
      { id: "over", x: 100, y: 80, lines },
    ];
    const pin = { id: "a1", x: 100, y: 100, lines };
    expect(placeLabels([pin, ...crowd]).has("a1")).toBe(false);
    expect(placeLabels([{ ...pin, chosen: true }, ...crowd]).get("a1")).toBe(LABEL.gap);
  });

  it("GivenAPinJustUnderAnother_WhenLabelled_ThenTheLabelNeverCoversThatPin", () => {
    const tops = placeLabels([
      { id: "upper", x: 100, y: 100, lines: ["Mesa Lakes"] },
      { id: "lower", x: 104, y: 120, lines: ["Skyway"] },
    ]);
    expect(tops.get("upper")).toBeLessThan(0);
    expect(tops.get("lower")).toBeGreaterThan(0);
  });
});

describe("isClick", () => {
  it("GivenAPressThatBarelyMoves_WhenItEnds_ThenItIsAClick", () => {
    expect(isClick({ x: 0, y: 0 }, { x: 3, y: 4 })).toBe(true);
  });

  it("GivenAPressThatDrags_WhenItEnds_ThenItIsAPanNotAClick", () => {
    expect(isClick({ x: 0, y: 0 }, { x: 10, y: 0 })).toBe(false);
  });
});

describe("touchedPin (MEDI-650)", () => {
  const a = { id: "a", x: 100, y: 100 };
  const b = { id: "b", x: 120, y: 100 };

  it.each([
    ["on its middle", 100, 100, "a"],
    ["22 px away, a 44 px target's edge", 78, 100, "a"],
    ["farther than that", 77.9, 100, undefined],
    ["in reach of both, nearer the first", 109, 100, "a"],
    ["in reach of both, nearer the second", 111, 100, "b"],
  ])("GivenAFinger %s_ThenTheNearestPinInReachElseNone", (_name, x, y, id) => {
    expect(touchedPin([a, b], { x, y })?.id).toBe(id);
    expect(touchedPin([b, a], { x, y })?.id).toBe(id);
  });

  const at = (id: string, x: number, mark?: PinMark) => ({ id, x, y: 100, ...(mark && { mark }) });
  it.each([
    ["a saved area in reach", [at("saved", 100, "area")], "saved"],
    ["a saved area out of reach", [at("saved", 90, "area")], "place"],
    ["a farther avalanche", [at("avalanche", 110)], "place"],
    [
      "a nearer avalanche and a saved area",
      [at("avalanche", 119), at("saved", 100, "area")],
      "avalanche",
    ],
  ])(
    "GivenAnOfficialPlaceAnd %s_ThenOnlyASavedAreaWinsFromFartherAway (MEDI-847)",
    (_name, others, id) => {
      const pins = [at("place", 122, "official"), ...others];
      expect(touchedPin(pins, { x: 120, y: 100 })?.id).toBe(id);
    },
  );
});

describe("card text", () => {
  it("GivenEachLevel_WhenLabelled_ThenTheNumberAndTheWord", () => {
    expect([1, 2, 3, 4, 5].map((l) => dangerLabel(l as 1 | 2 | 3 | 4 | 5))).toEqual([
      "1 Low",
      "2 Moderate",
      "3 Considerable",
      "4 High",
      "5 Extreme",
    ]);
  });

  it("GivenAnElevation_WhenWritten_ThenWholeFeetWithACommas", () => {
    expect(elevationText({ name: "x", elevationFeet: 10318.4 })).toBe("10,318 ft");
    expect(elevationText({ name: "x", elevationFeet: null })).toBeNull();
  });

  it("GivenEachLookupFailure_WhenWritten_ThenAPlainSentence", () => {
    expect(lookupFailureText({ ok: false, failure: "not_covered" })).toBe(
      "Medi covers the US and Canada only.",
    );
    expect(lookupFailureText({ ok: false, failure: "unavailable" })).toMatch(/couldn't look up/);
    expect(
      lookupFailureText({ ok: false, failure: "rate_limited", retryAfterSeconds: 40 }),
    ).toContain("Try again in 40 seconds");
  });
});

describe("viewAcross and viewBounds (MEDI-811)", () => {
  const point = { latitude: 37.8986, longitude: -107.7123 };

  it.each([
    ["Colorado", point],
    ["far north", { latitude: 61.2, longitude: -149.9 }],
  ])("GivenAPointIn %s_ThenItIsInTheMiddleOf25MilesOfGround", (_name, at) => {
    const [[west, south], [east, north]] = viewBounds(viewAcross(at, 25));
    expect((west + east) / 2).toBeCloseTo(at.longitude, 4);
    expect((south + north) / 2).toBeCloseTo(at.latitude, 2);
    const miles = 69.17 * Math.cos((at.latitude * Math.PI) / 180);
    expect((east - west) * miles).toBeCloseTo(25, 0);
    expect((north - south) * 69.05).toBeCloseTo(25, 0);
  });
});
