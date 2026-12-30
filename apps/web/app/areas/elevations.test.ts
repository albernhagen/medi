import { describe, expect, it, vi } from "vitest";
import type { ApiArea } from "./areas";
import {
  checkElevations,
  chosenElevation,
  ELEVATION_MESSAGES,
  elevationInput,
  elevationSegments,
  saveElevations,
  type ElevationRequest,
  type ElevationsSource,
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

describe("chosenElevation", () => {
  it("GivenOneOfTheAreasOtherElevations_WhenChosen_ThenItsFeet", () => {
    expect(chosenElevation(pass, 12500)).toBe(12500);
  });

  it("GivenTheOwnElevationAnUnfollowedOneOrNoArea_WhenChosen_ThenNullForThePlacesOwn", () => {
    expect(chosenElevation(pass, 11018)).toBeNull();
    expect(chosenElevation(pass, 13000)).toBeNull();
    expect(chosenElevation(pass, null)).toBeNull();
    expect(chosenElevation(undefined, 12500)).toBeNull();
    expect(chosenElevation(oneElevation, 12500)).toBeNull();
  });
});

describe("elevationSegments", () => {
  it("GivenAnAreaWithTwoElevations_WhenNothingIsChosen_ThenThePlacesOwnFirstAndSelected", () => {
    const segments = elevationSegments(pass, null);
    expect(segments).toEqual([
      {
        label: "Pass",
        feet: "11,018 ft",
        href: "/forecast?latitude=37.9&longitude=-107.7&area=red1",
        current: true,
      },
      {
        label: "Ski line",
        feet: "12,500 ft",
        href: "/forecast?latitude=37.9&longitude=-107.7&area=red1&elevation=12500",
        current: false,
      },
    ]);
  });

  it("GivenTheSkiLineIsChosen_WhenDrawn_ThenOnlyItIsSelected", () => {
    expect(elevationSegments(pass, 12500).map((s) => s.current)).toEqual([false, true]);
  });

  it("GivenAnAreaWithOneElevationOrNone_WhenDrawn_ThenNoSwitch", () => {
    expect(elevationSegments(oneElevation, null)).toEqual([]);
    expect(elevationSegments({ ...pass, elevations: [] }, null)).toEqual([]);
    const older: ApiArea = { ...pass };
    delete older.elevations;
    expect(elevationSegments(older, null)).toEqual([]);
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
    return { set, source: { setAreaElevations: set } satisfies ElevationsSource };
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
