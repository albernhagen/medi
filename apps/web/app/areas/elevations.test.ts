import { describe, expect, it, vi } from "vitest";
import type { ApiArea } from "./areas";
import {
  checkElevations,
  chosenElevation,
  editorRow,
  editorRows,
  ELEVATION_MESSAGES,
  elevationInput,
  elevationName,
  elevationNote,
  elevationOptions,
  namedElevation,
  rowsInFeet,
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

describe("the editor in metric (MEDI-899)", () => {
  const METRES =
    "Enter each elevation in metres, from 0 to 6,248 and within 1,828 m of the place's own.";
  const typed = (height: string) => [
    editorRow("Pass", "11018", "metric"),
    { ...editorRow("Up", "12500", "metric"), height },
  ];
  const check = (height: string, ownFeet = 11018) =>
    checkElevations(rowsInFeet(typed(height), "metric"), ownFeet, "metric");

  it("GivenAnyStoredElevation_WhenNothingIsEdited_ThenTheSameFeetGoBack", () => {
    for (let feet = 0; feet <= 20_500; feet++) {
      const [row] = rowsInFeet(
        editorRows({ ...pass, elevations: [{ label: "", feet }] }, "metric"),
        "metric",
      );
      if (row?.feet !== String(feet)) throw new Error(`${feet} ft went back as ${row?.feet}`);
    }
  });

  it("GivenAHeightTypedAgainAsItWas_ThenTheSameFeet_AndAnotherInWholeFeet", () => {
    expect(editorRows(pass, "metric").map((r) => r.height)).toEqual(["3358", "3810"]);
    for (const same of ["3810", " 3,810 "]) {
      expect(rowsInFeet(typed(same), "metric")[1]!.feet).toBe("12500");
    }
    expect(rowsInFeet(typed("3811"), "metric")[1]!.feet).toBe("12503");
  });

  it("GivenInches_ThenTheRowsGoOnAsTyped", () => {
    const [own, up] = editorRows(pass);
    expect(rowsInFeet([own!, { ...up!, height: "12,600" }], "imperial")).toEqual([
      { label: "Pass", feet: "11018" },
      { label: "Ski line", feet: "12,600" },
    ]);
  });

  it("GivenAHeightOutOfRangeOrNotANumber_ThenTheLimitsInMetres", () => {
    for (const height of ["", "abc", "-5", "3500.5", "5200", "6249", "99999", "123456"]) {
      expect(check(height)).toEqual({ ok: false, message: METRES });
    }
    expect(check("6249", 20_000)).toEqual({ ok: false, message: METRES });
  });

  it("GivenTheLimitsItNames_ThenEachIsAllowedFromAnyPlace", () => {
    expect(check("6248", 20_000).ok).toBe(true);
    expect(check("0", 3_000).ok).toBe(true);
    for (let own = 6_100; own <= 14_400; own++) {
      const shown = Number(editorRow("", String(own), "metric").height);
      for (const height of [shown - 1828, shown + 1828]) {
        if (!check(String(height), own).ok) throw new Error(`${height} m refused from ${own} ft`);
      }
    }
  });

  it("GivenALabelThatOnlyRepeatsTheHeight_ThenNoName", () => {
    for (const label of ["12,500 ft", "3,810 m", "3810", "Place"]) {
      expect(elevationName({ label, feet: 12500 }, "metric")).toBe("");
    }
    expect(elevationName({ label: "3,810 m", feet: 12500 })).toBe("3,810 m");
    expect(elevationName({ label: "3,810 ft", feet: 12500 }, "metric")).toBe("3,810 ft");
    const elevations = [{ label: "12,500 ft", feet: 12500 }];
    expect(editorRows({ ...pass, elevations }, "metric")[0]!.label).toBe("");
    expect(editorRows({ ...pass, elevations })[0]!.label).toBe("12,500 ft");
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

  it.each([
    ["metric", "in metres, from 0 to 6,248"],
    ["imperial", "in feet, from 0 to 20,500"],
    ["furlongs", "in feet, from 0 to 20,500"],
  ])("GivenTheApiRefusesTheHeight_WhenTheAccountReads %s_ThenItsLimits", async (units, words) => {
    const refused = source({ ok: false, failure: "invalid_elevation" }).source;
    const outcome = await saveElevations("red1", rows, 11018, refused, units);
    expect(outcome.status === "failed" && outcome.message).toContain(words);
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

describe("the forecast page's elevations in metric (MEDI-898)", () => {
  const API_NOTES = [
    "Worked out from the forecast at 11,018 ft. Temperature and the rain or snow line follow the height.",
    "NBM and RRFS snowfall here is the snowfall they send for the place's own elevation.",
  ];
  const area: ApiArea = {
    ...{ id: "a1", name: "Pass", latitude: 37.9, longitude: -107.7, placeName: "" },
    createdAt: "2026-12-26T09:00:00Z",
    elevations: [
      { label: "Place", feet: 11018.4 },
      { label: "12,518 ft", feet: 12518 },
    ],
  };

  it("GivenTheApisNote_ThenThePlacesOwnElevationIsInMetresAndTheRestIsKept", () => {
    const note = elevationNote(11018.4, API_NOTES, "metric");
    expect(note).toBe(API_NOTES.join(" ").replace("11,018 ft", "3,358 m"));
    expect(elevationNote(11018.4, API_NOTES)).toBe(API_NOTES.join(" "));
  });

  it("GivenNoNote_ThenMedisOwnSentenceIsInMetresToo", () => {
    expect(elevationNote(11018, [], "metric")).toMatch(
      /^Worked out from the forecast at 3,358 m\./,
    );
  });

  it("GivenTheChoices_ThenTheyReadInMetresAndStayInFeetUnderneath", () => {
    expect(
      elevationOptions(area, "metric").map(({ feet, text, name }) => [feet, text, name]),
    ).toEqual([
      [12518, "3,815 m", ""],
      [11018, "3,358 m", ""],
    ]);
  });

  it("GivenMakeDefault_ThenTheAnswerIsInThePagesUnits", async () => {
    const source = {
      setAreaElevations: vi.fn(),
      setDefaultElevation: vi.fn().mockResolvedValue({ ok: true, area }),
    };
    expect((await saveDefault("a1", 12518, source, "metric")).message).toBe(
      "3,815 m is now the default.",
    );
    expect((await saveDefault("a1", 12518, source, "furlongs")).message).toBe(
      "12,518 ft is now the default.",
    );
    expect(source.setDefaultElevation).toHaveBeenCalledWith("a1", 12518);
  });
});
