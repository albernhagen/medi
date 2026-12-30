import { describe, expect, it } from "vitest";
import {
  CHOICES_KEY,
  DEFAULT_CHOICES,
  parseChoices,
  readChoices,
  writeChoices,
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
  it("GivenNoSavedChoice_WhenRead_ThenThereIsNoneSoTheDefaultsShowLinesAndBandsFromAllTogether", () => {
    expect(readChoices(memory())).toBeNull();
    expect(readChoices(null)).toBeNull();
    expect(DEFAULT_CHOICES).toEqual({ lines: true, bands: true, ensemble: null });
  });

  it("GivenChoicesWritten_WhenThePageReloads_ThenTheyAreReadBack", () => {
    const store = memory();
    writeChoices(store, { lines: false, bands: true, ensemble: "EcmwfEnsemble" });
    expect(store.data[CHOICES_KEY]).toBeDefined();
    expect(readChoices(store)).toEqual({ lines: false, bands: true, ensemble: "EcmwfEnsemble" });
  });

  it("GivenABadOrPartValue_WhenParsed_ThenEachMissingFieldTakesItsDefault", () => {
    expect(parseChoices("not json")).toEqual(DEFAULT_CHOICES);
    expect(parseChoices("[1,2]")).toEqual(DEFAULT_CHOICES);
    expect(parseChoices('{"bands":false,"ensemble":7}')).toEqual({
      lines: true,
      bands: false,
      ensemble: null,
    });
  });

  it("GivenStorageThrows_WhenReadOrWritten_ThenNothingBreaks", () => {
    expect(readChoices(broken)).toBeNull();
    expect(() => writeChoices(broken, DEFAULT_CHOICES)).not.toThrow();
  });
});
