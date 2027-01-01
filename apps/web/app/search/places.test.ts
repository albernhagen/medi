import { describe, expect, it } from "vitest";
import { enterTarget, announcement, moveActive } from "./combobox";
import {
  MAP_HEADING,
  MAP_UNAVAILABLE_MESSAGE,
  MAX_PLACES,
  OFFICIAL_HEADING,
  placeDetail,
  placeGroups,
  placeHref,
  pointHref,
  resultsHref,
  searchable,
  searchMessage,
  searchQuery,
  toPlacesFound,
  type Place,
} from "./places";

const pass: Place = {
  name: "Red Mountain Pass",
  kind: "pass",
  region: "San Juan County, Colorado, United States",
  latitude: 37.8986,
  longitude: -107.7123,
  official: false,
};
const town: Place = { ...pass, name: "Red Mountain", kind: "town", latitude: 37.9 };
const molas: Place = {
  ...pass,
  name: "Molas Pass",
  region: "San Juans, Colorado, United States",
  official: true,
};

describe("searchQuery", () => {
  it("GivenTypedText_WhenRead_ThenSpacesCollapseAndItIsCutTo80Characters", () => {
    expect(searchQuery("  red   mountain ")).toBe("red mountain");
    expect(searchQuery(["red", "blue"])).toBe("red");
    expect(searchQuery(undefined)).toBe("");
    expect(searchQuery(42)).toBe("");
    expect(searchQuery("x".repeat(100))).toHaveLength(80);
  });

  it("GivenTheLength_WhenChecked_ThenTwoCharactersOrMoreSearch", () => {
    expect(searchable("r")).toBe(false);
    expect(searchable("re")).toBe(true);
  });
});

describe("toPlacesFound", () => {
  it("GivenTheApisAnswer_WhenRead_ThenKeepsItsOrderAndAtMost8", () => {
    expect(toPlacesFound({ places: [pass, town] })).toEqual({ ok: true, places: [pass, town] });
    expect(toPlacesFound({ places: [] })).toEqual({ ok: true, places: [] });
    const many = toPlacesFound({ places: Array.from({ length: 12 }, () => pass) });
    expect(many?.places).toHaveLength(MAX_PLACES);
  });

  it("GivenOfficialPlaces_WhenRead_ThenTheyAreMarkedAndFirst", () => {
    const body = { places: [pass, { ...molas, placeId: "molas-pass-co" }, town] };
    expect(toPlacesFound(body)?.places).toEqual([molas, pass, town]);
    // An API from before the mark, or anything but true, is a map result.
    expect(toPlacesFound({ places: [{ ...pass, official: undefined }] })?.places).toEqual([pass]);
    expect(toPlacesFound({ places: [{ ...pass, official: "yes" }] })?.places).toEqual([pass]);
  });

  it("GivenTheMapCouldNotBeSearched_WhenRead_ThenTheAnswerSaysSo", () => {
    expect(toPlacesFound({ places: [molas], mapUnavailable: true })).toEqual({
      ok: true,
      places: [molas],
      mapUnavailable: true,
    });
    expect(toPlacesFound({ places: [molas], mapUnavailable: false })).toEqual({
      ok: true,
      places: [molas],
    });
  });

  it("GivenAKindMediDoesntKnow_WhenRead_ThenItIsOther", () => {
    expect(toPlacesFound({ places: [{ ...pass, kind: "volcano" }] })?.places).toEqual([
      { ...pass, kind: "other" },
    ]);
  });

  it.each([
    ["no list", {}],
    ["not an object", "places"],
    ["an empty name", { places: [{ ...pass, name: " " }] }],
    ["a long name", { places: [{ ...pass, name: "x".repeat(201) }] }],
    ["no region", { places: [{ ...pass, region: null }] }],
    ["a latitude out of range", { places: [{ ...pass, latitude: 91 }] }],
    ["a longitude as text", { places: [{ ...pass, longitude: "-107" }] }],
    ["a place that is not an object", { places: [null] }],
  ])("GivenAnAnswerWith %s_WhenRead_ThenItIsRefused", (_name, body) => {
    expect(toPlacesFound(body)).toBeUndefined();
  });
});

describe("placeGroups", () => {
  it("GivenBothKinds_WhenGrouped_ThenEachHasItsHeadingAndItsPlaceInTheWholeList", () => {
    expect(placeGroups([molas, pass, town])).toEqual([
      { heading: "Medi places", places: [molas], start: 0 },
      { heading: "Other map results", places: [pass, town], start: 1 },
    ]);
    expect([OFFICIAL_HEADING, MAP_HEADING]).toEqual(["Medi places", "Other map results"]);
  });

  it("GivenOneKind_WhenGrouped_ThenOnlyOfficialPlacesHaveAHeading", () => {
    expect(placeGroups([molas])).toEqual([{ heading: "Medi places", places: [molas], start: 0 }]);
    expect(placeGroups([pass])).toEqual([{ heading: null, places: [pass], start: 0 }]);
    expect(placeGroups([])).toEqual([]);
  });
});

describe("links", () => {
  it("GivenAPlace_WhenLinked_ThenOpensItsForecastAndCarriesItsName", () => {
    expect(placeHref(pass)).toBe(
      "/forecast?latitude=37.8986&longitude=-107.7123&name=Red+Mountain+Pass",
    );
    expect(pointHref({ latitude: 39.11, longitude: -107.65 })).toBe(
      "/forecast?latitude=39.11&longitude=-107.65",
    );
    expect(resultsHref("red mountain")).toBe("/search?q=red+mountain");
  });

  it("GivenAPlace_WhenDescribed_ThenNamesItsKindAndRegion", () => {
    expect(placeDetail(pass)).toBe("pass, San Juan County, Colorado, United States");
    expect(placeDetail({ ...pass, kind: "other", region: "" })).toBe("other");
    expect(placeDetail({ ...molas, kind: "other" })).toBe(
      "riding area, San Juans, Colorado, United States",
    );
  });
});

describe("searchMessage", () => {
  it("GivenNoResultsAFailureAndTheRateLimit_WhenWorded_ThenEachHasItsOwnPlainSentence", () => {
    const none = searchMessage("zzq", { ok: true, places: [] });
    const failed = searchMessage("zzq", { ok: false, failure: "unavailable" });
    const limited = searchMessage("zzq", { ok: false, failure: "rate_limited" });
    expect(none).toEqual({
      text: 'No places match "zzq". Check the spelling, or try a nearby town or peak.',
      alert: false,
    });
    expect(failed?.text).toContain("Place search isn't working right now.");
    expect(failed?.alert).toBe(true);
    expect(limited?.text).toBe(
      "You've searched a lot in the last minute. Wait a minute, then try again.",
    );
    expect(new Set([none?.text, failed?.text, limited?.text]).size).toBe(3);
    expect(searchMessage("red", { ok: true, places: [pass] })).toBeNull();
  });
});

describe("combobox keys", () => {
  it("GivenTheList_WhenArrowsArePressed_ThenTheHighlightMovesAndWraps", () => {
    expect(moveActive(-1, 3, "ArrowDown")).toBe(0);
    expect(moveActive(0, 3, "ArrowDown")).toBe(1);
    expect(moveActive(2, 3, "ArrowDown")).toBe(0);
    expect(moveActive(-1, 3, "ArrowUp")).toBe(2);
    expect(moveActive(0, 3, "ArrowUp")).toBe(2);
    expect(moveActive(2, 3, "ArrowUp")).toBe(1);
    expect(moveActive(1, 3, "a")).toBe(1);
    expect(moveActive(1, 0, "ArrowDown")).toBe(-1);
  });

  it("GivenEnter_WhenPressed_ThenOpensTheHighlightedPlaceOrWithNoneTheFirst", () => {
    expect(enterTarget(1, [pass, town])).toBe(town);
    expect(enterTarget(-1, [pass, town])).toBe(pass);
    expect(enterTarget(-1, [])).toBeNull();
  });

  it("GivenResults_WhenAnnounced_ThenAScreenReaderHearsHowManyAndHowToChoose", () => {
    expect(announcement({ ok: true, places: [pass, town] }, null)).toBe(
      "2 places found. Use the up and down arrows to choose one, then Enter to open it.",
    );
    expect(announcement({ ok: true, places: [pass] }, null)).toMatch(/^1 place found\./);
    expect(announcement({ ok: true, places: [] }, null)).toBe("");
    expect(announcement({ ok: true, places: [molas], mapUnavailable: true }, null)).toBe(
      `1 place found. Use the up and down arrows to choose one, then Enter to open it. ${MAP_UNAVAILABLE_MESSAGE}`,
    );
    expect(announcement(null, "Nothing")).toBe("Nothing");
  });
});
