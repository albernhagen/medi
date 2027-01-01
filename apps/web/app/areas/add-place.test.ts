import { describe, expect, it } from "vitest";
import type { NearbyPlace } from "../forecast/nearby";
import {
  addNearby,
  addPlace,
  firstElevations,
  forecastForChoices,
  NEARBY_NOT_CHECKED,
  nearbyChoices,
  placeAbout,
  placeToSave,
  readAddPlace,
  readNearby,
  type AddPlaceInput,
  type SharedPlace,
  type SharedPlacesResult,
  type SharedPlacesSource,
} from "./add-place";
import {
  CREATE_MESSAGES,
  NAME_MESSAGE,
  type ApiArea,
  type AreasResult,
  type AreasSource,
  type CreateAreaResult,
  type NewAreaInput,
} from "./areas";
import { ELEVATION_MESSAGES } from "./elevations";

const near = (change: Partial<NearbyPlace> = {}): NearbyPlace => ({
  name: "Invented Peak",
  kind: "peak",
  latitude: 37.95,
  longitude: -107.7,
  elevationFeet: 12_890,
  distanceMiles: 3,
  bearingDegrees: 0,
  ...change,
});

const pass: SharedPlace = {
  id: "p1",
  name: "Red Mountain Pass",
  kind: "pass",
  latitude: 37.8986,
  longitude: -107.7123,
  elevationFeet: 11_018,
  distanceMiles: 0.31,
};

const area = (id: string, input: NewAreaInput): ApiArea => ({
  id,
  name: input.name,
  latitude: input.latitude,
  longitude: input.longitude,
  placeName: "",
  createdAt: "2026-12-26T09:00:00Z",
});

/** A fake API: shared places by the latitude asked about, and an answer per name when it refuses. */
function api({
  saved = [],
  shared = {},
  refuse = {},
  list,
}: {
  saved?: ApiArea[];
  shared?: Record<number, SharedPlacesResult>;
  refuse?: Record<string, CreateAreaResult>;
  list?: AreasResult;
} = {}) {
  const created: NewAreaInput[] = [];
  const source = {
    listAreas: async () => list ?? { ok: true, areas: saved },
    getSharedPlaces: async (at) => shared[at.latitude] ?? { ok: true, places: [] },
    createArea: async (input) => {
      created.push(input);
      return refuse[input.name] ?? { ok: true, area: area(`a${created.length}`, input) };
    },
  } satisfies Partial<AreasSource & SharedPlacesSource> as unknown as AreasSource &
    SharedPlacesSource;
  return { created, source };
}

const input = (change: Partial<AddPlaceInput> = {}): AddPlaceInput => ({
  name: "Mill Creek",
  latitude: 37.9,
  longitude: -107.71,
  placeId: null,
  elevations: null,
  ...change,
});
const trico = { name: "Trico Peak", latitude: 37.95, longitude: -107.7 };

describe("nearbyChoices", () => {
  it("GivenPeaksAndASkiArea_ThenSkiAreasComeFirstEachNearestFirst", () => {
    const names = nearbyChoices([
      near({ name: "Near Peak", distanceMiles: 1 }),
      near({ name: "Far Ski", kind: "ski area", distanceMiles: 9 }),
      near({ name: "Mid Pass", kind: "pass", distanceMiles: 0.5 }),
      near({ name: "Close Ski", kind: "ski area", distanceMiles: 4 }),
    ]).map((p) => p.name);
    expect(names).toEqual(["Close Ski", "Far Ski", "Mid Pass", "Near Peak"]);
  });

  it("GivenTenPlacesAndOneTooFar_ThenAtMostEightWithinTenMiles", () => {
    const many = Array.from({ length: 10 }, (_, i) => near({ name: `P${i}`, distanceMiles: i }));
    const choices = nearbyChoices([near({ kind: "ski area", distanceMiles: 10.4 }), ...many]);
    expect(choices).toHaveLength(8);
    expect(choices.every((p) => p.kind === "peak")).toBe(true);
  });
});

describe("placeToSave", () => {
  const at = (distanceMiles: number, name = pass.name, id = `${name} ${distanceMiles}`) => ({
    ...pass,
    id,
    name,
    distanceMiles,
  });
  it.each([
    ["a map press, nothing near", [], null, null, false],
    ["a map press, a place 0.09 mile away", [at(0.09)], null, 0.09, false],
    ["a map press, a place 0.1 mile away", [at(0.1)], null, 0.1, true],
    ["a map press, places 0.3 and 0.9 mile away", [at(0.3), at(0.9)], null, 0.3, true],
    ["a picked name, another name 0.09 mile away", [at(0.09)], "Wolf Creek", 0.09, false],
    ["a picked name, another name 0.3 mile away", [at(0.3)], "Wolf Creek", null, false],
    [
      "a picked name, its own farther than another's",
      [at(0.05), at(0.9, "Wolf Creek")],
      " wolf creek ",
      0.9,
      false,
    ],
  ])("Given %s_ThenPicksItAndAsksOnlyWhenItMatters", (_name, places, picked, miles, ask) => {
    const chosen = placeToSave(places, picked);
    expect(chosen.place?.distanceMiles ?? null).toBe(miles);
    expect(chosen.ask).toBe(ask);
  });
});

describe("forecastForChoices", () => {
  it("GivenAPlaceOfNoKnownKindAndNoPinElevation_ThenLeavesThemOut", () => {
    expect(forecastForChoices({ ...pass, kind: "other" }, null)).toEqual({
      place: {
        title: "Red Mountain Pass, 11,018 ft",
        note: "0.3 mi from your pin. Best when you mean the place itself.",
      },
      pin: { title: "Your pin", note: "Best when the spot sits higher or lower than the place." },
    });
  });
});

describe("placeAbout", () => {
  it("GivenEverythingIsKnown_ThenKindElevationAndDistance", () => {
    expect(placeAbout(near({ elevationFeet: 12_493, distanceMiles: 0.94 }))).toBe(
      "Peak, 12,493 ft, 0.9 mi away",
    );
  });
  it("GivenNoElevation_ThenLeavesItOut", () => {
    expect(placeAbout(near({ kind: "ski area", elevationFeet: null }))).toBe("Ski area, 3 mi away");
  });
});

describe("firstElevations", () => {
  it("GivenAPass_ThenItsOwnElevationAnd1500FtAbove", () => {
    expect(firstElevations(11_018, "pass")).toEqual([
      { label: "Pass", feet: "11018" },
      { label: "1,500 ft above", feet: "12518" },
    ]);
  });
  it("GivenAPlaceTooHighForASuggestion_ThenItsOwnOnly", () => {
    expect(firstElevations(19_500, "other")).toEqual([{ label: "Place", feet: "19500" }]);
  });
});

describe("readAddPlace", () => {
  it("GivenWhatTheSheetSends_ThenKeepsIt", () => {
    const sent = input({
      placeId: "p1",
      elevations: { rows: [{ label: "Pass", feet: "11018" }], ownFeet: 11_018 },
    });
    expect(readAddPlace(sent)).toEqual(sent);
  });

  it.each([
    ["nothing", null],
    ["a point off the world", input({ latitude: 91 })],
    ["a point that isn't a number", input({ longitude: NaN })],
    ["a place id that isn't plain", input({ placeId: "../me" })],
    ["four elevations", { ...input(), elevations: { rows: Array(4).fill({}), ownFeet: 1 } }],
    ["no own feet", { ...input(), elevations: { rows: [{ label: "", feet: "" }] } }],
  ])("Given %s_ThenNull", (_name, odd) => {
    expect(readAddPlace(odd)).toBeNull();
  });
});

describe("readNearby", () => {
  it("GivenWhatAddSends_ThenKeepsItAndNothingElse", () => {
    expect(readNearby({ ...trico, placeId: "p1" })).toEqual(trico);
  });
  it.each([
    ["nothing", null],
    ["no point", { name: "x" }],
    ["a point off the world", { ...trico, longitude: 181 }],
    ["no name", { ...trico, name: 4 }],
  ])("Given %s_ThenNull", (_name, odd) => {
    expect(readNearby(odd)).toBeNull();
  });
});

describe("addPlace", () => {
  it("GivenASharedPlaceAndElevations_ThenOneAreaPointsAtItAndItsForecastIsNext", async () => {
    const { created, source } = api();
    const rows = firstElevations(pass.elevationFeet, "pass");
    const outcome = await addPlace(
      input({
        ...pass,
        placeId: "p1",
        elevations: { rows, ownFeet: pass.elevationFeet },
      }),
      source,
    );
    expect(created).toEqual([
      {
        name: "Red Mountain Pass",
        latitude: pass.latitude,
        longitude: pass.longitude,
        placeId: "p1",
        elevations: [
          { label: "Pass", feet: null },
          { label: "1,500 ft above", feet: 12_518 },
        ],
      },
    ]);
    expect(outcome).toEqual({
      status: "saved",
      name: "Red Mountain Pass",
      href: "/forecast?latitude=37.8986&longitude=-107.7123&area=a1",
      latitude: pass.latitude,
      longitude: pass.longitude,
    });
  });

  it("GivenASharedPlaceUnderAnotherName_ThenTheAreaIsSavedWithTheUsersOwn (MEDI-842)", async () => {
    const { created, source } = api();
    const outcome = await addPlace(
      input({ ...pass, name: " Dawn patrol ", placeId: "p1" }),
      source,
    );
    expect(created).toMatchObject([{ name: "Dawn patrol", placeId: "p1" }]);
    expect(outcome).toMatchObject({ status: "saved", name: "Dawn patrol" });
  });

  it.each([
    ["a refusal", "not_covered", { status: "failed", message: CREATE_MESSAGES.not_covered }],
    [
      "that the user has the place",
      "place_already_saved",
      { status: "failed", message: CREATE_MESSAGES.place_already_saved },
    ],
    ["no clear answer", "unavailable", { status: "unconfirmed" }],
  ] as const)("Given %s_ThenSaysSo", async (_name, failure, want) => {
    const { source } = api({ refuse: { "Mill Creek": { ok: false, failure } } });
    expect(await addPlace(input(), source)).toEqual(want);
  });

  it.each([
    ["at its point", {}],
    ["from a point half a mile off", { latitude: 37.905, placeId: "p1" }],
  ])("GivenASharedPlaceTheUserAlreadySaved %s_ThenSaysSoAndSavesNothing", async (_name, was) => {
    const { created, source } = api({
      saved: [area("other", trico), { ...area("mine", pass), name: "Our pass", ...was }],
    });
    const outcome = await addPlace(input({ ...pass, placeId: "p1" }), source);
    expect(outcome).toMatchObject({ status: "failed" });
    expect(outcome.status === "failed" && outcome.message).toContain("saved this area as Our pass");
    expect(created).toEqual([]);
  });

  it.each([
    ["a blank name", input({ name: "  " }), NAME_MESSAGE],
    [
      "a blank elevation",
      input({
        elevations: {
          rows: [
            { label: "Place", feet: "9000" },
            { label: "Up", feet: "" },
          ],
          ownFeet: 9_000,
        },
      }),
      ELEVATION_MESSAGES.invalid_elevation,
    ],
  ])("Given %s_ThenSaysWhyAndSavesNothing", async (_name, odd, message) => {
    const { created, source } = api();
    expect(await addPlace(odd, source)).toEqual({ status: "failed", message });
    expect(created).toEqual([]);
  });
});

describe("addNearby (MEDI-665)", () => {
  const sharedNear = (...places: SharedPlace[]) => ({ 37.95: { ok: true as const, places } });

  it("GivenASharedPlaceWithinAMile_ThenTheAreaPointsAtIt", async () => {
    const summit = { ...pass, id: "p2", name: "Trico summit", kind: "peak" as const, latitude: 38 };
    const { created, source } = api({ shared: sharedNear(summit) });
    // The row says which place it became, because the Areas page lists it under that name.
    expect(await addNearby(trico, source)).toEqual({
      status: "added",
      savedAs: "Saved as Trico summit, 11,018 ft, 0.3 mi from Trico Peak.",
    });
    expect(created).toEqual([
      {
        name: "Trico summit",
        latitude: 38,
        longitude: pass.longitude,
        placeId: "p2",
      },
    ]);
  });

  it.each([
    ["another name 0.8 mile away", "US 550", 0.8, "Saved as US 550, 11,018 ft, 0.8 mi from"],
    ["another name closer than 0.1 mile", "US 550", 0.04, "11,018 ft, less than 0.1 mi from"],
    ["its own name", "trico peak", 0.8, undefined],
  ])("GivenASharedPlaceOf %s_ThenSaysSoOnlyWhenTheNameDiffers", async (_n, name, miles, words) => {
    const { created, source } = api({
      shared: sharedNear({ ...pass, name, distanceMiles: miles }),
    });
    const answer = await addNearby(trico, source);
    expect(created.map((c) => c.placeId)).toEqual(["p1"]);
    const said = answer.status === "added" ? answer.savedAs : "not added";
    if (words === undefined) expect(said).toBeUndefined();
    else expect(said).toContain(words);
  });

  it("GivenNoSharedPlace_ThenItIsAPlaceOfTheUsersOwn", async () => {
    const { created, source } = api();
    expect(await addNearby(trico, source)).toEqual({ status: "added" });
    expect(created).toEqual([{ ...trico, placeId: undefined }]);
  });

  it("GivenASharedPlaceAtItsOwnPoint_ThenTheAreaKeepsTheShownName (MEDI-488)", async () => {
    const road = { ...pass, ...trico, id: "p2", name: "US 550", distanceMiles: 0 };
    const { created, source } = api({ shared: sharedNear(road) });
    expect(await addNearby(trico, source)).toEqual({ status: "added" });
    expect(created.map((c) => [c.name, c.placeId])).toEqual([["Trico Peak", "p2"]]);
  });

  it.each([
    ["nearest", [{ ...pass, distanceMiles: 0.6 }], undefined],
    [
      "nearest but not the next",
      [
        { ...pass, distanceMiles: 0.6 },
        { ...pass, id: "p3", latitude: 37.96, distanceMiles: 0.8 },
      ],
      "p3",
    ],
  ])("GivenTheUserHasThe %s SharedPlace_ThenItIsNotSavedTwice", async (_name, places, placeId) => {
    const { created, source } = api({
      saved: [area("mine", pass)],
      shared: sharedNear(...places),
    });
    expect(await addNearby(trico, source)).toMatchObject({ status: "added" });
    expect(created.map((c) => c.placeId)).toEqual([placeId]);
  });

  it.each([
    ["at its own point", area("mine", trico), []],
    ["on a shared place within 0.1 mile", area("mine", pass), [{ ...pass, distanceMiles: 0.02 }]],
    [
      "on that place from a point half a mile off",
      { ...area("mine", { ...pass, latitude: 37.905 }), placeId: "p1" },
      [{ ...pass, distanceMiles: 0.02 }],
    ],
  ])("GivenTheUserAlreadyHasIt %s_ThenNothingIsSaved", async (_name, mine, places) => {
    const { created, source } = api({
      saved: [mine],
      shared: sharedNear(...places),
    });
    expect(await addNearby(trico, source)).toEqual({ status: "already" });
    expect(created).toEqual([]);
  });

  it.each([
    ["didn't load", { ok: false as const }, NEARBY_NOT_CHECKED],
    [
      "were held back by the rate limit",
      { ok: false as const, failure: "rate_limited" as const, retryAfterSeconds: 40 },
      /Try again in 40 seconds/,
    ],
  ])("GivenTheSavedAreas %s_ThenNothingIsSavedBecauseItMayBeOne", async (_name, list, message) => {
    const { created, source } = api({ list });
    const answer = await addNearby(trico, source);
    expect(answer).toMatchObject({ status: "failed" });
    expect(answer.status === "failed" && answer.message).toMatch(message);
    expect(created).toEqual([]);
  });

  it.each([
    ["the shared place", "trico peak", "Our summit"],
    ["the user's area", "US 550", "Trico Peak"],
  ])("GivenItsNameIsOn %s 0.3MileAway_ThenItIsNotSavedTwice", async (_name, theirs, mine) => {
    const free = { ...pass, id: "p3", latitude: 37.96, distanceMiles: 0.8 };
    const { created, source } = api({
      saved: [area("other", { ...pass, latitude: 40 }), { ...area("mine", pass), name: mine }],
      shared: sharedNear({ ...pass, name: theirs }, free),
    });
    expect(await addNearby(trico, source)).toEqual({ status: "already" });
    expect(created).toEqual([]);
  });

  it("GivenTheSharedPlacesCantBeRead_ThenItIsSavedUnderItsName", async () => {
    const { created, source } = api({ shared: { 37.95: { ok: false } } });
    expect(await addNearby(trico, source)).toEqual({ status: "added" });
    expect(created.map((c) => c.name)).toEqual(["Trico Peak"]);
  });

  it.each([
    ["area_limit", { status: "failed", message: CREATE_MESSAGES.area_limit }],
    ["place_already_saved", { status: "already" }],
    ["unavailable", { status: "unconfirmed" }],
  ] as const)("GivenTheApiAnswers %s_ThenSaysSo", async (failure, want) => {
    const { source } = api({ refuse: { "Trico Peak": { ok: false, failure } } });
    expect(await addNearby(trico, source)).toEqual(want);
  });

  it("GivenTheSharedPlaceIsGone_ThenSaysToPressAddAndNamesNoButtonOfAnotherScreen", async () => {
    const { source } = api({ refuse: { "Trico Peak": { ok: false, failure: "place_not_found" } } });
    const answer = await addNearby(trico, source);
    expect(answer.status === "failed" && answer.message).toContain("Press Add again.");
    expect(answer.status === "failed" && answer.message).not.toContain("Cancel");
  });
});
