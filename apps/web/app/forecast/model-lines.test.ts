import { describe, expect, it } from "vitest";
import {
  HIDDEN_KEY,
  MODEL_GUIDES,
  chipSnow,
  closesCard,
  endHour,
  endLabels,
  guideFacts,
  keyGroups,
  parseHidden,
  readHidden,
  storedChoice,
  hiddenAfterLoad,
  toggleAndKeep,
  toggled,
  writeHidden,
  type HiddenStore,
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

  it("GivenTheStake_WhenAChipIsRead_ThenInchesThenEndedPastTheRunNeverZero", () => {
    const rrfs = { snowTotal: [0, 1.24, 2.5, null, null] };
    expect(chipSnow(rrfs, 1)).toBe("1.2″");
    expect(chipSnow(rrfs, 2)).toBe("2.5″");
    expect(chipSnow(rrfs, 3)).toBe("ended");
    expect(chipSnow({ snowTotal: [null, null] }, 1)).toBeNull();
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
