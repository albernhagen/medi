import { describe, expect, it } from "vitest";
import {
  CHOICES_KEY,
  DEFAULT_CHOICES,
  HELP_SEEN_KEY,
  parseChoices,
  readChoices,
  readHelpSeen,
  writeChoices,
  writeHelpSeen,
  type ChoiceStore,
} from "./chart-choices";

const memory = (start: Record<string, string> = {}): ChoiceStore & { data: typeof start } => {
  const data = { ...start };
  return {
    data,
    getItem: (key) => data[key] ?? null,
    setItem: (key, value) => {
      data[key] = value;
    },
  };
};

const broken: ChoiceStore = {
  getItem: () => {
    throw new Error("storage off");
  },
  setItem: () => {
    throw new Error("storage off");
  },
};

describe("chart choices", () => {
  it("GivenNoSavedChoice_WhenRead_ThenThereIsNoneSoTheDefaultIsAllFamiliesTogether", () => {
    expect(readChoices(memory())).toBeNull();
    expect(readChoices(null)).toBeNull();
    expect(DEFAULT_CHOICES).toEqual({ ensemble: null });
  });

  it("GivenAChoiceWritten_WhenThePageReloads_ThenItIsReadBack", () => {
    const store = memory();
    writeChoices(store, { ensemble: "EcmwfEnsemble" });
    expect(store.data[CHOICES_KEY]).toBeDefined();
    expect(readChoices(store)).toEqual({ ensemble: "EcmwfEnsemble" });
  });

  it("GivenAChoiceStoredWithALayerOff_WhenRead_ThenOnlyTheModelFamilyIsKept (MEDI-654)", () => {
    const stored = '{"lines":false,"bands":false,"ensemble":"GfsEnsemble"}';
    expect(readChoices(memory({ [CHOICES_KEY]: stored }))).toEqual({ ensemble: "GfsEnsemble" });
  });

  it("GivenABadValue_WhenParsed_ThenTheDefaultIsUsed", () => {
    for (const bad of ["not json", "[1,2]", "null", '{"ensemble":7}']) {
      expect(parseChoices(bad)).toEqual(DEFAULT_CHOICES);
    }
  });

  it("GivenStorageThrows_WhenReadOrWritten_ThenNothingBreaks", () => {
    expect(readChoices(broken)).toBeNull();
    expect(() => writeChoices(broken, DEFAULT_CHOICES)).not.toThrow();
  });
});

describe("the likely range's explainer (MEDI-654)", () => {
  it("GivenItWasShown_WhenTheDeviceIsAskedAgain_ThenItHasSeenIt", () => {
    const store = memory();
    expect(readHelpSeen(store)).toBe(false);
    writeHelpSeen(store);
    expect(store.data[HELP_SEEN_KEY]).toBeDefined();
    expect(readHelpSeen(store)).toBe(true);
  });

  it("GivenNoStorageOrOneThatThrows_WhenReadOrWritten_ThenItCountsAsNotSeen", () => {
    for (const store of [null, broken]) {
      expect(readHelpSeen(store)).toBe(false);
      expect(() => writeHelpSeen(store)).not.toThrow();
    }
  });
});
