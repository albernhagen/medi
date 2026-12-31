import { describe, expect, it } from "vitest";
import type { NearbyPlace } from "../forecast/nearby";
import {
  addPlace,
  firstElevations,
  nearbyChoices,
  placeLine,
  readAddPlace,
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
      return (
        refuse[input.name] ?? {
          ok: true,
          area: area(`a${created.length}`, input),
        }
      );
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
  nearby: [],
  ...change,
});
const trico = { name: "Trico Peak", kind: "peak" as const, latitude: 37.95, longitude: -107.7 };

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

describe("placeLine", () => {
  it("GivenEverythingIsKnown_ThenNameKindElevationAndDistance", () => {
    expect(placeLine(pass)).toBe("Red Mountain Pass, pass, 11,018 ft, 0.3 mi away");
  });
  it("GivenNoKindOrElevationAndASmallDistance_ThenLeavesThemOut", () => {
    expect(placeLine({ ...pass, kind: "other", elevationFeet: null, distanceMiles: 0.01 })).toBe(
      "Red Mountain Pass, less than 0.1 mi away",
    );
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
      nearby: [trico],
    });
    expect(readAddPlace(sent)).toEqual(sent);
  });

  it.each([
    ["nothing", null],
    ["a point off the world", input({ latitude: 91 })],
    ["a point that isn't a number", input({ longitude: NaN })],
    ["a place id that isn't plain", input({ placeId: "../me" })],
    ["nine nearby places", input({ nearby: Array.from({ length: 9 }, () => trico) })],
    ["a nearby place with no point", { ...input(), nearby: [{ name: "x", kind: "peak" }] }],
    ["four elevations", { ...input(), elevations: { rows: Array(4).fill({}), ownFeet: 1 } }],
    ["no own feet", { ...input(), elevations: { rows: [{ label: "", feet: "" }] } }],
  ])("Given %s_ThenNull", (_name, odd) => {
    expect(readAddPlace(odd)).toBeNull();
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
        nearby: [],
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
      href: "/forecast?latitude=37.8986&longitude=-107.7123&area=a1",
    });
  });

  it("GivenTickedPlaces_ThenEachIsAnAreaReusingASharedPlaceWithinAMile", async () => {
    const summit = { ...pass, id: "p2", name: "Trico summit", kind: "peak" as const, latitude: 38 };
    const { created, source } = api({ shared: { 37.95: { ok: true, places: [summit] } } });
    const other = { ...trico, name: "Red Peak", latitude: 37.97 };
    const outcome = await addPlace(input({ nearby: [trico, other] }), source);
    expect(outcome.status).toBe("saved");
    expect(created.map((c) => [c.name, c.placeId, c.kind])).toEqual([
      ["Mill Creek", undefined, undefined],
      ["Trico summit", "p2", "peak"],
      ["Red Peak", undefined, "peak"],
    ]);
  });

  it("GivenASharedPlaceAtATickedOnesOwnPoint_ThenTheAreaKeepsTheTickedName (MEDI-488)", async () => {
    // Saved with no place id, the API links the area to the shared place at that point.
    const road = { ...pass, ...trico, id: "p2", name: "US 550", distanceMiles: 0 };
    const { created, source } = api({ shared: { 37.95: { ok: true, places: [road] } } });
    await addPlace(input({ nearby: [trico] }), source);
    expect(created.map((c) => [c.name, c.placeId])).toEqual([
      ["Mill Creek", undefined],
      ["Trico Peak", undefined],
    ]);
  });

  it("GivenTheOnlySharedPlaceNearATickedOneIsTheOneJustSaved_ThenTheTickedOneIsItsOwnArea", async () => {
    const { created, source } = api({
      shared: { 37.95: { ok: true, places: [{ ...pass, distanceMiles: 0.8 }] } },
    });
    await addPlace(input({ ...pass, placeId: "p1", nearby: [trico] }), source);
    expect(created.map((c) => [c.name, c.placeId])).toEqual([
      ["Red Mountain Pass", "p1"],
      ["Trico Peak", undefined],
    ]);
  });

  it("GivenATickedPlaceTheUserAlreadyHas_ThenItIsntSavedAgain", async () => {
    const mine = area("mine", { ...pass });
    const { created, source } = api({
      saved: [mine],
      shared: { 37.95: { ok: true, places: [{ ...pass, distanceMiles: 0.02 }] } },
    });
    const outcome = await addPlace(
      input({ nearby: [trico, { ...trico, latitude: pass.latitude, longitude: pass.longitude }] }),
      source,
    );
    expect(outcome.status).toBe("saved");
    expect(created.map((c) => c.name)).toEqual(["Mill Creek"]);
  });

  it("GivenTwoTickedPlacesNearOneSharedPlace_ThenOnlyTheFirstTakesIt", async () => {
    const shared = { ok: true as const, places: [{ ...pass, distanceMiles: 0.6 }] };
    const { created, source } = api({ shared: { 37.95: shared, 37.96: shared } });
    await addPlace(input({ nearby: [trico, { ...trico, name: "Twin", latitude: 37.96 }] }), source);
    expect(created.map((c) => c.placeId)).toEqual([undefined, "p1", undefined]);
  });

  it("GivenTheSharedPlacesCantBeRead_ThenATickedPlaceIsStillSavedUnderItsName", async () => {
    const { created, source } = api({ shared: { 37.95: { ok: false } }, list: { ok: false } });
    expect((await addPlace(input({ nearby: [trico] }), source)).status).toBe("saved");
    expect(created.map((c) => c.name)).toEqual(["Mill Creek", "Trico Peak"]);
  });

  it("GivenATickedPlaceIsRefused_ThenThePlaceIsSavedAndTheAnswerSaysWhichWasnt", async () => {
    const { source } = api({ refuse: { "Trico Peak": { ok: false, failure: "area_limit" } } });
    expect(await addPlace(input({ nearby: [trico] }), source)).toEqual({
      status: "partly",
      name: "Mill Creek",
      href: "/forecast?latitude=37.9&longitude=-107.71&area=a1",
      unsaved: [{ name: "Trico Peak", message: CREATE_MESSAGES.area_limit }],
    });
  });

  it.each([
    ["a refusal", "not_covered", { status: "failed", message: CREATE_MESSAGES.not_covered }],
    ["no clear answer", "unavailable", { status: "unconfirmed" }],
  ] as const)("Given %s for the place_ThenNoTickedPlaceIsSaved", async (_name, failure, want) => {
    const { created, source } = api({ refuse: { "Mill Creek": { ok: false, failure } } });
    expect(await addPlace(input({ nearby: [trico] }), source)).toEqual(want);
    expect(created).toHaveLength(1);
  });

  it("GivenASharedPlaceTheUserAlreadySaved_ThenSaysSoAndSavesNothing", async () => {
    const { created, source } = api({ saved: [{ ...area("mine", pass), name: "Our pass" }] });
    const outcome = await addPlace(input({ ...pass, placeId: "p1", nearby: [] }), source);
    expect(outcome).toMatchObject({ status: "failed" });
    expect(outcome.status === "failed" && outcome.message).toContain(
      "saved this place as Our pass",
    );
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
