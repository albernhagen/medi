import { describe, expect, it } from "vitest";
import {
  HIDDEN_KEY,
  MODEL_GUIDES,
  allOn,
  closesCard,
  endHour,
  endLabels,
  guideFacts,
  keep,
  keyGroups,
  keyOrder,
  endLabelBaselines,
  lineNames,
  nameAction,
  onlyOn,
  parseHidden,
  pressName,
  readHidden,
  storedChoice,
  hiddenAfterLoad,
  toggleAndKeep,
  toggled,
  writeHidden,
  type HiddenStore,
  valueAtEdge,
} from "./model-lines";

const EIGHT = [
  "NcepNbmConus",
  "EcmwIfs",
  "EcmwfAifs025Single",
  "GfsSeamless",
  "NcepAigfs025",
  "GemSeamless",
  "IconSeamless",
  "NcepRrfsConus",
];

/** An in-memory store, or one that throws like a browser with storage turned off. */
function store(broken = false): HiddenStore & { data: Map<string, string> } {
  const data = new Map<string, string>();
  return {
    data,
    getItem: (k) => {
      if (broken) throw new Error("SecurityError");
      return data.get(k) ?? null;
    },
    setItem: (k, v) => {
      if (broken) throw new Error("QuotaExceededError");
      data.set(k, v);
    },
  };
}

describe("model guides", () => {
  it("GivenTheEightModels_WhenTheirCardsAreRead_ThenEachHasAGridARangeAndAPlainSentence", () => {
    for (const id of EIGHT) {
      const guide = MODEL_GUIDES[id]!;
      expect(guide.grid).toMatch(/km grid$/);
      expect(guide.range).toMatch(/days/);
      expect(guide.text).toMatch(/\.$/);
    }
    expect(guideFacts("blend", MODEL_GUIDES.NcepNbmConus)).toBe("Blend, 2.5 km grid, 11 days.");
    expect(guideFacts("ai", MODEL_GUIDES.NcepAigfs025)).toBe("AI, 25 km grid, 14 days.");
    expect(guideFacts("conventional", MODEL_GUIDES.NcepRrfsConus)).toBe(
      "Conventional, 3 km grid, 3.5 days, US only.",
    );
    expect(guideFacts("conventional", undefined)).toBe("Conventional.");
  });

  it("GivenModelsOfEachKind_WhenGrouped_ThenBlendConventionalThenAiAndEmptyGroupsGo", () => {
    const models = [
      { id: "a", kind: "conventional" as const },
      { id: "b", kind: "ai" as const },
      { id: "c", kind: "blend" as const },
      { id: "d", kind: "conventional" as const },
    ];
    expect(keyGroups(models).map((g) => [g.label, g.models.map((m) => m.id)])).toEqual([
      ["Blend", ["c"]],
      ["Conventional", ["a", "d"]],
      ["AI", ["b"]],
    ]);
    expect(keyGroups(models.filter((m) => m.kind !== "blend")).map((g) => g.label)).toEqual([
      "Conventional",
      "AI",
    ]);
    expect(keyOrder(models).map((m) => m.id)).toEqual(["c", "a", "d", "b"]);
  });

  it("GivenAnOpenCard_WhenEscapeIsPressed_ThenItCloses", () => {
    expect(closesCard("Escape", "EcmwIfs")).toBe(true);
    expect(closesCard("Enter", "EcmwIfs")).toBe(false);
    expect(closesCard("Escape", null)).toBe(false);
  });
});

describe("where a model ends", () => {
  it("GivenARunThatStopsEarly_WhenRead_ThenItEndsAtItsLastValue", () => {
    expect(endHour([1, 2, 3, null, null])).toBe(2);
    expect(endHour([1, 2, 3])).toBeNull();
    expect(endHour([null, null])).toBeNull();
    expect(endHour([])).toBeNull();
  });

  it("GivenEndsCloseTogether_WhenLabelled_ThenTheyStackAndStayInsideTheChart", () => {
    const labels = endLabels(
      [
        { id: "b", name: "ICON", x: 120, y: 80 },
        { id: "a", name: "RRFS", x: 100, y: 80 },
        { id: "c", name: "GEM", x: 320, y: 5 },
      ],
      328,
      16,
    );
    expect(labels.map((l) => l.text)).toEqual(["RRFS ends", "ICON ends", "GEM ends"]);
    const [rrfs, icon, gem] = labels;
    expect(rrfs).toMatchObject({ x: 104, y: 74, anchor: "start" });
    expect(icon!.y).toBe(90);
    // Near the right edge it sits left of the end, and never above the chart's top.
    expect(gem).toMatchObject({ x: 316, y: 32, anchor: "end" });
  });
});

describe("names at the end of each line", () => {
  // A 128 px chart with its plot from 16 to 127: names centre between 23 and 120.
  const names = (ys: number[]) =>
    lineNames(
      ys.map((y, i) => ({ id: `m${i}`, name: `M${i}`, y })),
      16,
      127,
    );

  it("GivenLinesEndingFarApart_WhenNamed_ThenEachNameSitsLevelWithItsLine", () => {
    expect(names([40, 100])).toEqual([
      { id: "m0", text: "M0", y: 45 },
      { id: "m1", text: "M1", y: 105 },
    ]);
  });

  it("GivenLinesEndingClose_WhenNamed_ThenTheNamesMoveApartAndStayInsideTheChart", () => {
    const placed = names([60, 62, 66, 124, 126]);
    expect(placed.map((n) => n.text)).toEqual(["M0", "M1", "M2", "M3", "M4"]);
    const ys = placed.map((n) => n.y);
    for (let i = 1; i < ys.length; i++) expect(ys[i]! - ys[i - 1]!).toBeGreaterThanOrEqual(14);
    expect(Math.max(...ys)).toBeLessThanOrEqual(120 + 5);
    expect(Math.min(...ys)).toBeGreaterThanOrEqual(23 + 5);
    // A name above the plot's top comes down into it.
    expect(names([2])[0]!.y).toBe(28);
  });

  it("GivenMoreThanFiveLinesEndingWithin12Px_WhenNamed_ThenOnlyTheHighestAndLowestShow", () => {
    const placed = names([70, 72, 74, 76, 78, 80, 30]);
    expect(placed.map((n) => n.text)).toEqual(["M6", "M5"]);
    // Five within 12 px still fit, so all five are named.
    expect(names([70, 73, 76, 79, 82])).toHaveLength(5);
  });

  it("GivenMoreNamesThanTheChartHolds_WhenNamed_ThenOnlyTheHighestAndLowestShow", () => {
    // Eight names need 98 px; a 60 px chart has 46.
    const placed = lineNames(
      [10, 20, 30, 40, 50, 60, 15, 25].map((y, i) => ({ id: `m${i}`, name: `M${i}`, y })),
      0,
      60,
    );
    expect(placed.map((n) => n.text)).toEqual(["M0", "M5"]);
    expect(lineNames([], 16, 127)).toEqual([]);
  });
});

describe("names and the other text at the right edge", () => {
  const ends = (ys: number[]) => ys.map((y, i) => ({ id: `m${i}`, name: `M${i}`, y }));
  /** True when two lines of text, given by their baselines, would print on each other. */
  const overlap = (a: number, b: number) => Math.abs(a - b) < 14;

  it("GivenALineEndingAtTheTopScaleLabel_WhenNamed_ThenTheNameMovesClearOfTheLabel", () => {
    // The top scale label's baseline is 5 px above the top gridline at 16. With the plot's top at 0,
    // as on the depth chart, a line ending at the top would put its name right on it.
    const tick = 11;
    const [name] = lineNames(ends([8]), 0, 127, [tick]);
    expect(overlap(name!.y, tick)).toBe(false);
    // It goes to the nearest clear place, one line below the label.
    expect(name!.y).toBe(tick + 14);
    // Without the label it would have sat on it.
    expect(overlap(lineNames(ends([8]), 0, 127)[0]!.y, tick)).toBe(true);
  });

  it("GivenAnEarlyEndingModelAndAFullOneAtNearbyHeights_WhenLabelled_ThenTheTextsDoNotOverlap", () => {
    // AIFS stops at x 314 of 328, 60 px down; its "AIFS ends" label sits at the right edge.
    const labels = endLabels([{ id: "aifs", name: "AIFS", x: 314, y: 60 }], 328, 16);
    expect(labels[0]).toMatchObject({ anchor: "end", y: 54 });
    const blocked = endLabelBaselines(labels, 328);
    expect(blocked).toEqual([54]);
    // A full-length line ends 2 px lower. Its name would print on "AIFS ends".
    expect(overlap(lineNames(ends([58]), 16, 127)[0]!.y, 54)).toBe(true);
    const [name] = lineNames(ends([58]), 16, 127, blocked);
    expect(overlap(name!.y, 54)).toBe(false);
  });

  it("GivenAnEndLabelFarFromTheRightEdge_WhenNamed_ThenItBlocksNothing", () => {
    const labels = endLabels([{ id: "rrfs", name: "RRFS", x: 80, y: 60 }], 328, 16);
    expect(endLabelBaselines(labels, 328)).toEqual([]);
  });

  it("GivenNamesAndBlockedText_WhenPlaced_ThenNoNameSitsOnTextOrOnAnotherName", () => {
    const blocked = [11, 64, 121];
    const placed = lineNames(ends([20, 58, 61, 66, 118]), 16, 127, blocked);
    for (const name of placed) {
      for (const b of blocked) expect(overlap(name.y, b)).toBe(false);
      for (const other of placed) if (other !== name) expect(overlap(name.y, other.y)).toBe(false);
      expect(name.y).toBeGreaterThanOrEqual(23 + 5);
      expect(name.y).toBeLessThanOrEqual(120 + 5);
    }
    // The first line's name is still there; a name with no clear place is left out, not overlapped.
    expect(placed.map((n) => n.text)).toContain("M0");
  });

  it("GivenNoClearPlace_WhenNamed_ThenTheNameIsLeftOut", () => {
    // A 30 px chart whose only places are both taken by other text.
    expect(lineNames(ends([15]), 0, 30, [12, 28])).toEqual([]);
  });
});

describe("what the key's presses do", () => {
  const ids = ["NcepNbmConus", "EcmwIfs", "GfsSeamless"];

  it("GivenEveryModelOn_WhenANameIsPressed_ThenOnlyThatModelStaysOn", () => {
    expect(allOn([], ids)).toBe(true);
    expect(nameAction([], ids, "EcmwIfs")).toBe("only");
    const only = pressName([], ids, "EcmwIfs");
    expect(only).toEqual(["NcepNbmConus", "GfsSeamless"]);
    expect(onlyOn(only, ids, "EcmwIfs")).toBe(true);
    expect(allOn(only, ids)).toBe(false);
  });

  it("GivenOneModelOn_WhenItsNameIsPressedAgain_ThenEveryModelIsOn", () => {
    const only = pressName([], ids, "EcmwIfs");
    expect(nameAction(only, ids, "EcmwIfs")).toBe("all");
    expect(pressName(only, ids, "EcmwIfs")).toEqual([]);
    // Another model's name moves the one model on to it.
    expect(pressName(only, ids, "GfsSeamless")).toEqual(["NcepNbmConus", "EcmwIfs"]);
  });

  it("GivenSomeModelsOff_WhenANameIsPressed_ThenOnlyThatModelIsOn", () => {
    expect(nameAction(["GfsSeamless"], ids, "NcepNbmConus")).toBe("only");
    expect(pressName(["GfsSeamless"], ids, "NcepNbmConus")).toEqual(["EcmwIfs", "GfsSeamless"]);
    // An id from an older forecast, no longer drawn, doesn't count against "every model on".
    expect(allOn(["Gone"], ids)).toBe(true);
  });

  it("GivenANamePressOrShowAll_WhenKept_ThenTheChoiceIsWrittenForTheNextLoad", () => {
    const s = store();
    keep(pressName([], ids, "EcmwIfs"), s);
    expect(hiddenAfterLoad([], s)).toEqual(["NcepNbmConus", "GfsSeamless"]);
    expect(keep([], s)).toEqual([]);
    expect(s.data.get(HIDDEN_KEY)).toBe("[]");
    expect(keep(["EcmwIfs"], store(true))).toEqual(["EcmwIfs"]);
  });
});

describe("lines kept on the device", () => {
  it("GivenAChip_WhenPressedTwice_ThenTheLineGoesOffThenOn", () => {
    const off = toggled([], "EcmwIfs");
    expect(off).toEqual(["EcmwIfs"]);
    expect(toggled(off, "EcmwIfs")).toEqual([]);
  });

  it("GivenAStoredChoice_WhenThePageReloads_ThenTheSameLinesAreOff", () => {
    const s = store();
    writeHidden(s, ["EcmwIfs", "NcepRrfsConus"]);
    expect(s.data.get(HIDDEN_KEY)).toBe('["EcmwIfs","NcepRrfsConus"]');
    expect(readHidden(s)).toEqual(["EcmwIfs", "NcepRrfsConus"]);
  });

  it("GivenAStoredChoice_WhenThePageLoads_ThenItReplacesWhatThePageStartedWith", () => {
    const s = store();
    writeHidden(s, ["EcmwIfs"]);
    expect(hiddenAfterLoad([], s)).toEqual(["EcmwIfs"]);
    expect(hiddenAfterLoad(["NcepRrfsConus"], s)).toEqual(["EcmwIfs"]);
  });

  it("GivenTheReaderTurnedEveryLineBackOn_WhenThePageLoads_ThenNoLineIsOff", () => {
    // An empty stored list is a choice: it must win over a non-empty start.
    const s = store();
    writeHidden(s, []);
    expect(storedChoice(s)).toEqual([]);
    expect(hiddenAfterLoad(["EcmwIfs"], s)).toEqual([]);
  });

  it("GivenNothingStored_WhenThePageLoads_ThenTheStartStands", () => {
    expect(storedChoice(store())).toBeNull();
    expect(hiddenAfterLoad(["EcmwIfs"], store())).toEqual(["EcmwIfs"]);
    expect(hiddenAfterLoad(["EcmwIfs"], null)).toEqual(["EcmwIfs"]);
    expect(hiddenAfterLoad(["EcmwIfs"], store(true))).toEqual(["EcmwIfs"]);
  });

  it("GivenAChipPress_WhenKept_ThenTheNewChoiceIsWrittenAndReadBackOnTheNextLoad", () => {
    const s = store();
    const off = toggleAndKeep([], "EcmwIfs", s);
    expect(off).toEqual(["EcmwIfs"]);
    expect(s.data.get(HIDDEN_KEY)).toBe('["EcmwIfs"]');
    expect(hiddenAfterLoad([], s)).toEqual(["EcmwIfs"]);
    const on = toggleAndKeep(off, "EcmwIfs", s);
    expect(on).toEqual([]);
    expect(s.data.get(HIDDEN_KEY)).toBe("[]");
    expect(hiddenAfterLoad(["EcmwIfs"], s)).toEqual([]);
    // With storage off the choice still changes on this page.
    expect(toggleAndKeep([], "EcmwIfs", store(true))).toEqual(["EcmwIfs"]);
  });

  it("GivenNoStorageOrABadValue_WhenRead_ThenEveryLineIsOnAndNothingThrows", () => {
    expect(readHidden(null)).toEqual([]);
    expect(readHidden(store(true))).toEqual([]);
    expect(() => writeHidden(store(true), ["EcmwIfs"])).not.toThrow();
    expect(() => writeHidden(null, ["EcmwIfs"])).not.toThrow();
    expect(parseHidden("not json")).toEqual([]);
    expect(parseHidden('{"a":1}')).toEqual([]);
    expect(parseHidden('["EcmwIfs", 3, null]')).toEqual(["EcmwIfs"]);
  });
});

describe("a line at the chart's right edge", () => {
  it("GivenTheEdgesHour_WhenRead_ThenItIsTheValueThereOrTheLastBeforeAGapAndNoneOnceTheRunStopped", () => {
    const values = [1, 2, null, 4, 5, null, null];
    expect(valueAtEdge(values, 1)).toBe(2);
    expect(valueAtEdge(values, 2)).toBe(2);
    expect(valueAtEdge(values, 3)).toBe(4);
    // The run stops at hour 4, which has an "ends" label.
    expect(valueAtEdge(values, 4)).toBeNull();
    expect(valueAtEdge(values, 6)).toBeNull();
    expect(valueAtEdge([1, 2, 3], 2)).toBe(3);
    expect(valueAtEdge([null, null], 1)).toBeNull();
  });
});
