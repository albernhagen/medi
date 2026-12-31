import { describe, expect, it, vi } from "vitest";
import type { ApiArea } from "./areas";
import {
  checkElevations,
  chosenElevation,
  ELEVATION_MESSAGES,
  elevationInput,
  elevationNote,
  elevationOptions,
  namedElevation,
  saveDefault,
  saveElevations,
  type ElevationRequest,
  type ElevationsSource,
  type SetDefaultResult,
  type SetElevationsResult,
} from "./elevations";

const pass: ApiArea = {
  id: "red1",
  name: "Red Mountain Pass",
  latitude: 37.9,
  longitude: -107.7,
  placeName: "",
  createdAt: "2026-12-29T09:00:00Z",
  elevations: [
    { label: "Pass", feet: 11018 },
    { label: "Ski line", feet: 12500 },
  ],
};

const oneElevation: ApiArea = { ...pass, elevations: [{ label: "Pass", feet: 11018 }] };

describe("elevationInput", () => {
  it("GivenWholeFeetInTheAddress_WhenRead_ThenTheNumber", () => {
    expect(elevationInput("12500")).toBe(12500);
    expect(elevationInput(["12500", "9000"])).toBe(12500);
  });

  it("GivenAnythingElse_WhenRead_ThenNull", () => {
    for (const value of [undefined, "", "12,500", "-100", "1e4", "12500.5", "99999", "abc"]) {
      expect(elevationInput(value)).toBeNull();
    }
  });
});

/** The same area with 12,500 ft picked as its default. */
const highDefault: ApiArea = { ...pass, defaultElevationFeet: 12500 };

describe("chosenElevation", () => {
  it("GivenAnElevationTheAreaFollows_WhenNamed_ThenItWhateverTheDefault", () => {
    expect(chosenElevation(pass, 12500)).toBe(12500);
    // The place's own is asked for with no elevation.
    expect(chosenElevation(pass, 11018)).toBeNull();
    expect(chosenElevation(highDefault, 11018)).toBeNull();
  });

  it("GivenNoneNamedOrOneTheAreaDoesntFollow_ThenTheDefault", () => {
    for (const wanted of [null, 13000]) {
      expect(chosenElevation(highDefault, wanted)).toBe(12500);
      expect(chosenElevation(pass, wanted)).toBeNull();
      // A default the area no longer follows is the place's own.
      expect(chosenElevation({ ...pass, defaultElevationFeet: 9000 }, wanted)).toBeNull();
    }
  });

  it("GivenNoAreaOneElevationOrNoneKnown_ThenThePlacesOwn", () => {
    expect(chosenElevation(undefined, 12500)).toBeNull();
    expect(chosenElevation(oneElevation, 12500)).toBeNull();
    expect(chosenElevation({ ...pass, elevations: [] }, 12500)).toBeNull();
  });
});

describe("namedElevation", () => {
  it("GivenAnElevationTheAreaFollows_ThenItElseNullForTheDefault", () => {
    expect(namedElevation(pass, 11018)).toBe(11018);
    expect(namedElevation(pass, 12500)).toBe(12500);
    expect(namedElevation(pass, 13000)).toBeNull();
    expect(namedElevation(pass, null)).toBeNull();
    expect(namedElevation(undefined, 12500)).toBeNull();
  });
});

describe("elevationOptions", () => {
  it("GivenTwoElevations_ThenHighestFirstWithThePlacesOwnAsTheDefault", () => {
    expect(elevationOptions(pass)).toEqual([
      { feet: 12500, text: "12,500 ft", name: "Ski line", own: false, isDefault: false },
      { feet: 11018, text: "11,018 ft", name: "Pass", own: true, isDefault: true },
    ]);
  });

  it("GivenAnotherDefault_ThenOnlyItIsMarked", () => {
    expect(elevationOptions(highDefault).map((o) => o.isDefault)).toEqual([true, false]);
  });

  it("GivenTheApisOwnLabels_ThenNoName", () => {
    const elevations = [
      { label: "Place", feet: 11018 },
      { label: "12,518 ft", feet: 12518 },
      { label: "Lake", feet: 9800 },
    ];
    const options = elevationOptions({ ...pass, elevations });
    expect(options.map((o) => [o.feet, o.name])).toEqual([
      [12518, ""],
      [11018, ""],
      [9800, "Lake"],
    ]);
  });

  it("GivenOneElevationNoneOrNoArea_ThenNone", () => {
    const older: ApiArea = { ...pass };
    delete older.elevations;
    for (const area of [oneElevation, { ...pass, elevations: [] }, older, undefined]) {
      expect(elevationOptions(area)).toEqual([]);
    }
  });
});

describe("elevationNote", () => {
  it("GivenTheApisNotes_ThenThem_ElseMedisOwnSentence", () => {
    expect(elevationNote(11018, ["One.", "Two."])).toBe("One. Two.");
    expect(elevationNote(11018)).toContain("Worked out from the forecast at 11,018 ft.");
    expect(elevationNote(11018, [])).toContain("Water and wind are the same at every elevation.");
  });
});

describe("saveDefault", () => {
  const source = (result: SetDefaultResult) => {
    const set = vi.fn<ElevationsSource["setDefaultElevation"]>(() => Promise.resolve(result));
    return { set, source: { setAreaElevations: vi.fn(), setDefaultElevation: set } };
  };

  it("GivenAnElevation_WhenSaved_ThenSentOnceAndSaidSo", async () => {
    const { set, source: s } = source({ ok: true, area: highDefault });
    expect(await saveDefault("red1", 12500, s)).toEqual({
      saved: true,
      message: "12,500 ft is now the default.",
    });
    expect(set.mock.calls).toEqual([["red1", 12500]]);
  });

  it("GivenOddInput_WhenSaved_ThenTheApiIsNeverCalled", async () => {
    const { set, source: s } = source({ ok: true, area: pass });
    for (const [id, feet] of [
      ["../x", 12500],
      [7, 12500],
      ["red1", "12500"],
      ["red1", 30000],
      ["red1", 12500.5],
      ["red1", NaN],
    ]) {
      expect((await saveDefault(id, feet, s)).saved).toBe(false);
    }
    expect(set).not.toHaveBeenCalled();
  });

  it.each([
    ["unavailable", "Medi couldn't confirm that 12,500 ft is now the default."],
    ["not_found", "This area was deleted"],
    ["not_an_area_elevation", "This area no longer follows 12,500 ft"],
  ] as const)("GivenTheApiAnswers_%s_ThenNotSavedAndWhy", async (failure, words) => {
    const outcome = await saveDefault("red1", 12500, source({ ok: false, failure }).source);
    expect(outcome.saved).toBe(false);
    expect(outcome.message).toContain(words);
  });
});

describe("checkElevations", () => {
  it("GivenTheOwnAndTwoOthers_WhenChecked_ThenTheOwnSendsNoFeet", () => {
    const result = checkElevations(
      [
        { label: " Pass ", feet: "11018" },
        { label: "Ski line", feet: "12,500" },
        { label: "", feet: "10000" },
      ],
      11018,
    );
    expect(result).toEqual({
      ok: true,
      elevations: [
        { label: "Pass", feet: null },
        { label: "Ski line", feet: 12500 },
        { label: "", feet: 10000 },
      ],
    });
  });

  it("GivenFeetOutOfRangeOrNotANumber_WhenChecked_ThenTheFeetMessage", () => {
    for (const feet of ["", "abc", "17100", "20600", "-5", "12500.5"]) {
      const result = checkElevations(
        [
          { label: "Pass", feet: "11018" },
          { label: "Up", feet },
        ],
        11018,
      );
      expect(result).toEqual({ ok: false, message: ELEVATION_MESSAGES.invalid_elevation });
    }
  });

  it("GivenFourRowsOrALongLabel_WhenChecked_ThenRefused", () => {
    const row = { label: "x", feet: "12000" };
    expect(checkElevations([row, row, row, row], 11018).ok).toBe(false);
    expect(checkElevations([{ label: "x".repeat(61), feet: "" }], 11018)).toEqual({
      ok: false,
      message: ELEVATION_MESSAGES.invalid_elevation_label,
    });
  });
});

describe("saveElevations", () => {
  function source(result: SetElevationsResult) {
    const set = vi.fn<(id: string, e: ElevationRequest[]) => Promise<SetElevationsResult>>(() =>
      Promise.resolve(result),
    );
    const source = { setAreaElevations: set, setDefaultElevation: vi.fn() };
    return { set, source: source satisfies ElevationsSource };
  }
  const rows = [
    { label: "Pass", feet: "11018" },
    { label: "Ski line", feet: "12500" },
  ];

  it("GivenGoodRows_WhenSaved_ThenSentOnceAndSaved", async () => {
    const { set, source: s } = source({ ok: true, area: pass });
    expect(await saveElevations("red1", rows, 11018, s)).toEqual({ status: "saved" });
    expect(set).toHaveBeenCalledWith("red1", [
      { label: "Pass", feet: null },
      { label: "Ski line", feet: 12500 },
    ]);
  });

  it("GivenOddInput_WhenSaved_ThenTheApiIsNeverCalled", async () => {
    const { set, source: s } = source({ ok: true, area: pass });
    expect(await saveElevations("../x", rows, 11018, s)).toEqual({ status: "gone" });
    expect((await saveElevations("red1", "rows", 11018, s)).status).toBe("failed");
    expect((await saveElevations("red1", [{ label: 1, feet: "2" }], 11018, s)).status).toBe(
      "failed",
    );
    expect((await saveElevations("red1", rows, "11018", s)).status).toBe("failed");
    expect(set).not.toHaveBeenCalled();
  });

  it("GivenTheApiRefuses_WhenSaved_ThenItsSentence", async () => {
    expect(
      await saveElevations(
        "red1",
        rows,
        11018,
        source({ ok: false, failure: "invalid_elevation_label" }).source,
      ),
    ).toEqual({ status: "failed", message: ELEVATION_MESSAGES.invalid_elevation_label });
    expect(
      await saveElevations("red1", rows, 11018, source({ ok: false, failure: "not_found" }).source),
    ).toEqual({ status: "gone" });
  });
});
