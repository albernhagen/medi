import { describe, expect, it } from "vitest";
import type { Coordinates } from "../../lib/coordinates";
import {
  addNearby,
  addPlace,
  customNameNote,
  firstElevations,
  forecastForChoices,
  nearbyOfficial,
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

/** A fake API: the official places near the saved area, and an answer per name when it refuses. */
function api({
  saved = [],
  near = [],
  refuse = {},
  list,
}: {
  saved?: ApiArea[];
  near?: SharedPlace[] | SharedPlacesResult;
  refuse?: Record<string, CreateAreaResult>;
  list?: AreasResult;
} = {}) {
  const created: NewAreaInput[] = [];
  const asked: [Coordinates, number][] = [];
  const source = {
    listAreas: async () => list ?? { ok: true, areas: saved },
    getOfficialPlacesNear: async (at, miles) => {
      asked.push([at, miles]);
      return Array.isArray(near) ? { ok: true, places: near } : near;
    },
    createArea: async (input) => {
      created.push(input);
      return refuse[input.name] ?? { ok: true, area: area(`a${created.length}`, input) };
    },
  } satisfies Partial<AreasSource & SharedPlacesSource> as unknown as AreasSource &
    SharedPlacesSource;
  return { asked, created, source };
}

const input = (change: Partial<AddPlaceInput> = {}): AddPlaceInput => ({
  name: "Mill Creek",
  latitude: 37.9,
  longitude: -107.71,
  placeId: null,
  elevations: null,
  ...change,
});
const molas = { placeId: "molas-pass-co", name: "Molas Pass", latitude: 37.74, longitude: -107.7 };

describe("placeToSave", () => {
  const point = { latitude: 37.9, longitude: -107.71 };
  const at = (distanceMiles: number, name = pass.name) => ({
    ...pass,
    id: `${name} ${distanceMiles}`,
    name,
    distanceMiles,
  });
  const here = { ...pass, ...point, distanceMiles: 0 };
  it.each([
    ["a pin, nothing near", [], null, null, false],
    ["a pin, a place 0.02 mile away", [at(0.02)], null, 0.02, true],
    ["a pin, places 0.3 and 0.9 mile away", [at(0.3), at(0.9)], null, 0.3, true],
    ["a pin at an official place", [here, at(0.3)], null, 0, false],
    ["a picked name at an official place of another", [here], "US 550", 0, false],
    ["a picked name near one of its own", [at(0.3)], " red mountain pass ", 0.3, true],
    ["a picked name, its own farther", [at(0.3), at(0.9, "Trico")], "Trico", 0.9, true],
    ["a picked name near one of another name", [at(0.02)], "Trico", null, true],
    ["a picked name, nothing near", [], "Trico", null, false],
  ])("Given %s_ThenStartsOnTheRightOneAndAsksOnlyNearOne", (_name, places, picked, miles, ask) => {
    const start = placeToSave(places, point, picked);
    expect(start.place?.distanceMiles ?? null).toBe(miles);
    expect(start.ask).toBe(ask);
  });
});

describe("forecastForChoices", () => {
  it("GivenTwoOfficialPlacesAndNoPinElevation_ThenEachInOrderThenThePinAndEachSaysItsKind", () => {
    const far = { ...pass, id: "p2", name: "Trico, San Juans", distanceMiles: 0.94 };
    expect(forecastForChoices([{ ...pass, distanceMiles: 0.04 }, far], null)).toEqual([
      {
        id: "p1",
        title: "Red Mountain Pass, 11,018 ft",
        note: "Official Medi place, less than 0.1 mi from your pin.",
      },
      {
        id: "p2",
        title: "Trico, 11,018 ft",
        note: "Official Medi place, 0.9 mi from your pin.",
      },
      { id: null, title: "Your pin", note: "Custom place." },
    ]);
  });
});

describe("placeAbout", () => {
  it.each([
    ["pass", 7.94, "Pass, 11,018 ft, 7.9 mi away"],
    ["other", 0.05, "Riding area, 11,018 ft, less than 0.1 mi away"],
  ] as const)("GivenA %s_ThenKindElevationAndDistance", (kind, distanceMiles, words) => {
    expect(placeAbout({ ...pass, kind, distanceMiles })).toBe(words);
  });
});

describe("the sheet's words in metric (MEDI-899)", () => {
  it("GivenPlacesNearThePin_ThenMetresAndKilometres", () => {
    const near = { ...pass, distanceMiles: 0.02 };
    const words = forecastForChoices([near, { ...pass, distanceMiles: 0.31 }], 10_500, "metric");
    expect(words.map(({ title, note }) => `${title}. ${note}`)).toEqual([
      "Red Mountain Pass, 3,358 m. Official Medi place, less than 0.1 km from your pin.",
      "Red Mountain Pass, 3,358 m. Official Medi place, 0.5 km from your pin.",
      "Your pin, 3,200 m. Custom place.",
    ]);
    expect(placeAbout({ ...pass, distanceMiles: 7.9 }, "metric")).toBe("Pass, 3,358 m, 13 km away");
    expect(customNameNote("metric")).toContain("within 1.6 km of yours");
    expect(customNameNote("imperial")).toContain("within a mile of yours");
  });

  it("GivenTheSuggestedElevations_ThenTheSameFeetWithTheNewNameInMetres", () => {
    expect(firstElevations(11_018, "pass", "metric")).toEqual([
      { label: "Pass", feet: "11018" },
      { label: "457 m above", feet: "12518" },
    ]);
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
    expect(readNearby({ ...molas, kind: "pass" })).toEqual(molas);
  });
  it.each([
    ["nothing", null],
    ["no point", { placeId: "p1", name: "x" }],
    ["a point off the world", { ...molas, longitude: 181 }],
    ["no name", { ...molas, name: 4 }],
    ["no official place", { ...molas, placeId: null }],
    ["a place id that isn't plain", { ...molas, placeId: "../me" }],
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
      saved: [area("other", molas), { ...area("mine", pass), name: "Our pass", ...was }],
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

describe("nearbyOfficial (MEDI-846)", () => {
  const at = { latitude: 37.9, longitude: -107.71 };
  const places = (count: number) =>
    Array.from({ length: count }, (_, i) => ({
      ...pass,
      id: `p${i + 1}`,
      latitude: 37.91 + i / 100,
      distanceMiles: i + 1,
    }));
  const ids = async (options: Parameters<typeof api>[0]) =>
    (await nearbyOfficial(at, api(options).source)).map((place) => place.id);

  it("GivenTenPlaces_ThenTheNearestEightWithin25Miles", async () => {
    const { asked, source } = api({ near: places(10) });
    const offered = await nearbyOfficial(at, source);
    expect(offered.map((place) => place.distanceMiles)).toEqual([1, 2, 3, 4, 5, 6, 7, 8]);
    expect(asked).toEqual([[at, 25]]);
  });

  it("GivenOnesTheUserHas_ThenTheyAreLeftOutBeforeTheEightAreCounted", async () => {
    const near = places(10);
    const saved = [
      // Saved on the place from a point up to a mile away, under the user's own name.
      { ...area("a1", { name: "Dawn patrol", latitude: 37.9, longitude: -107.7 }), placeId: "p1" },
      // Saved at its very point as a place of the user's own.
      area("a2", { ...near[2]!, name: "My spot" }),
    ];
    expect(await ids({ near, saved })).toEqual(["p2", "p4", "p5", "p6", "p7", "p8", "p9", "p10"]);
  });

  it.each([
    ["none are near", { near: [] }],
    ["the user has them all", { near: [pass], saved: [area("a1", pass)] }],
    ["the places don't load", { near: { ok: false as const } }],
    ["the saved areas don't load", { near: [pass], list: { ok: false as const } }],
  ])("Given %s_ThenNone", async (_name, options) => {
    expect(await ids(options)).toEqual([]);
  });
});

describe("addNearby (MEDI-665, MEDI-846)", () => {
  it("GivenAnOfficialPlace_ThenTheAreaIsOnIt", async () => {
    const { created, source } = api();
    expect(await addNearby(molas, source)).toEqual({ status: "added" });
    expect(created).toEqual([molas]);
  });

  it.each([
    ["area_limit", { status: "failed", message: CREATE_MESSAGES.area_limit }],
    ["place_already_saved", { status: "already" }],
    ["unavailable", { status: "unconfirmed" }],
    [
      "place_not_found",
      {
        status: "failed",
        message: "This place is no longer on Medi's list, so it wasn't added.",
      },
    ],
  ] as const)("GivenTheApiAnswers %s_ThenSaysSo", async (failure, want) => {
    const { source } = api({ refuse: { "Molas Pass": { ok: false, failure } } });
    expect(await addNearby(molas, source)).toEqual(want);
  });
});
