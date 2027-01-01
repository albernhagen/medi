import { describe, expect, it } from "vitest";
import {
  filters,
  groupPlaces,
  listUnavailableText,
  matchingPlaces,
  matchText,
  officialAbout,
  unsavedPlaces,
  wantsCustomPlace,
  type OfficialPlace,
} from "./official-places";

const place = (name: string, more: Partial<OfficialPlace> = {}): OfficialPlace => ({
  id: name.toLowerCase().replaceAll(" ", "-"),
  name,
  alsoCalled: [],
  kind: "pass",
  latitude: 37.9,
  longitude: -107.7,
  elevationFeet: 11_018,
  region: "San Juans",
  state: "Colorado",
  ...more,
});
const names = (places: readonly OfficialPlace[]) => places.map(({ name }) => name);

describe("unsavedPlaces (MEDI-847)", () => {
  const list = { ok: true as const, places: [place("Red Mountain Pass"), place("Molas Pass")] };
  const area = (id: string, placeId?: string) => ({
    id,
    name: "Mine",
    latitude: 37.9,
    longitude: -107.7,
    placeName: "",
    createdAt: "2026-12-26T09:00:00Z",
    ...(placeId ? { placeId } : {}),
  });

  it("GivenAnAreaOnAPlaceAndACustomOneAtAnothersPoint_ThenOnlyTheFirstPlaceIsTaken", () => {
    const areas = [area("a1", "red-mountain-pass"), area("a2")];
    expect(names(unsavedPlaces(list, { ok: true, areas }))).toEqual(["Molas Pass"]);
    expect(names(unsavedPlaces(list, { ok: true, areas: [] }))).toHaveLength(2);
  });

  it("GivenEitherListCouldntBeRead_ThenNone", () => {
    const limited = { ok: false, failure: "rate_limited", retryAfterSeconds: 40 } as const;
    expect(unsavedPlaces({ ok: false }, { ok: true, areas: [] })).toEqual([]);
    expect(unsavedPlaces(limited, { ok: true, areas: [] })).toEqual([]);
    expect(unsavedPlaces(list, { ok: false })).toEqual([]);
  });
});

describe("groupPlaces", () => {
  it("GivenPlacesInAnyOrder_ThenByStateThenRangeThenName_EachAToZ", () => {
    const groups = groupPlaces([
      place("Red Mountain Pass"),
      place("Alta", { state: "Utah", region: "Wasatch" }),
      place("Cameron Pass", { region: "northern Front Range" }),
      place("Coal Bank Pass"),
      place("Crystal Mountain", { state: "British Columbia", region: "Okanagan Highland" }),
    ]);
    expect(
      groups.map(({ state, count, regions }) => [
        state,
        count,
        regions.map(({ region, places }) => [region, names(places)]),
      ]),
    ).toEqual([
      ["British Columbia", 1, [["Okanagan Highland", ["Crystal Mountain"]]]],
      [
        "Colorado",
        3,
        [
          ["Northern Front Range", ["Cameron Pass"]],
          ["San Juans", ["Coal Bank Pass", "Red Mountain Pass"]],
        ],
      ],
      ["Utah", 1, [["Wasatch", ["Alta"]]]],
    ]);
  });

  it("GivenNoPlaces_ThenNoGroups", () => {
    expect(groupPlaces([])).toEqual([]);
  });
});

describe("matchingPlaces", () => {
  const places = [
    place("Red Mountain Pass"),
    place("Molas Pass", { alsoCalled: ["Molas Divide"] }),
    place("St. Mary's Glacier", { alsoCalled: ["Saint Mary's"] }),
    place("Château Peak", { region: "Banff and Lake Louise", state: "Alberta" }),
    place("Silverton Mountain", { alsoCalled: ["Silverton Ski Area", "Storm Peak"] }),
  ];
  it.each([
    ["part of a name", "mola", ["Molas Pass"]],
    ["another name", "DIVIDE", ["Molas Pass"]],
    ["words in any order", "pass  red", ["Red Mountain Pass"]],
    ["no apostrophe or full stop", "st marys", ["St. Mary's Glacier"]],
    ["a phone's curly apostrophe", "mary’s", ["St. Mary's Glacier"]],
    ["no accent", "chateau", ["Château Peak"]],
    ["a word from each of two names", "ski storm", []],
    ["a state, which isn't a name", "colorado", []],
    ["nothing that matches", "zzz", []],
  ])("Given %s_ThenOnlyThePlacesOfThatName", (_what, typed, want) => {
    expect(names(matchingPlaces(places, typed))).toEqual(want);
  });

  it("GivenOnlySpacesOrPunctuation_ThenItIsNoFilter", () => {
    expect(["", "  ", "'-"].map(filters)).toEqual([false, false, false]);
    expect(filters(" a")).toBe(true);
  });
});

describe("the words", () => {
  it("GivenAPlace_ThenItsKindAndElevation_AndAZoneIsARidingArea", () => {
    expect(officialAbout(place("Red Mountain Pass"))).toBe("Pass, 11,018 ft");
    expect(officialAbout(place("Alta", { kind: "ski area" }))).toBe("Ski area, 11,018 ft");
    expect(officialAbout(place("Grand Mesa", { kind: "other" }))).toBe("Riding area, 11,018 ft");
  });

  it("GivenACount_ThenHowManyMatch_OrWhatToDoWithNone", () => {
    expect(matchText(1, "x")).toBe("1 place matches.");
    expect(matchText(12, "x")).toBe("12 places match.");
    expect(matchText(0, " zzz ")).toBe(
      'No place on the list matches "zzz". Check the spelling, or search the whole map below.',
    );
  });

  it("GivenNoList_ThenOneSentence_AndTheRateLimitSaysHowLong", () => {
    expect(listUnavailableText({ ok: false })).toMatch(
      /^Medi's list of places didn't load, [^.]+\.$/,
    );
    expect(
      listUnavailableText({ ok: false, failure: "rate_limited", retryAfterSeconds: 40 }),
    ).toContain("Try again in 40 seconds.");
  });

  it("GivenTheAddress_ThenOnlyPlaceCustomAsksForTheSearch", () => {
    expect([undefined, "", "other", ["custom", "custom"]].map(wantsCustomPlace)).toEqual(
      Array(4).fill(false),
    );
    expect(wantsCustomPlace("custom")).toBe(true);
  });
});
