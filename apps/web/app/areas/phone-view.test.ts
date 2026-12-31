import { describe, expect, it } from "vitest";
import { deviceStore, readView, VIEW_STORAGE_KEY, writeView } from "./phone-view";

const holding = (value: string | null) => ({
  getItem: (key: string) => (key === VIEW_STORAGE_KEY ? value : null),
});
const blocked = () => {
  throw new Error("blocked");
};

describe("the view a phone opens in (MEDI-649)", () => {
  it.each([
    ["map", "map"],
    ["list", "list"],
    [null, "list"],
    ["MAP", "list"],
    ["", "list"],
  ])("GivenTheDeviceHolds %s_ThenItOpensOn %s", (value, view) => {
    expect(readView(holding(value))).toBe(view);
  });

  it("GivenNoStorageOrOneThatThrows_ThenTheListAndNothingThrows", () => {
    expect(readView(null)).toBe("list");
    expect(readView({ getItem: blocked })).toBe("list");
    expect(() => writeView({ setItem: blocked }, "map")).not.toThrow();
    expect(() => writeView(null, "map")).not.toThrow();
  });

  it("GivenNoBrowser_ThenThereIsNoDeviceStore", () => {
    expect(deviceStore()).toBeNull();
  });
});
