import { act, createElement } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom } from "../areas/fake-dom";
import {
  LAST_FORECAST_KEY,
  readLastForecast,
  startPath,
  writeLastForecast,
  type LastForecast,
} from "./last-forecast";
import { RememberForecast } from "./remember-forecast";

const area = (id: string, name: string) => ({ id, name, latitude: 39.1, longitude: -107.6 });
const AREAS = [area("z1", "Telluride"), area("a1", "mesa Lakes"), area("b1", "Aspen")];
const last: LastForecast = { latitude: 39.1, longitude: -107.6, area: "z1", elevation: null };

function fakeStore(stored: string | null = null) {
  let value = stored;
  return {
    getItem: (key: string) => (key === LAST_FORECAST_KEY ? value : null),
    setItem: (_key: string, next: string) => {
      value = next;
    },
  };
}

const throwing = {
  getItem: (): string => {
    throw new Error("blocked");
  },
  setItem: () => {
    throw new Error("blocked");
  },
};

describe("the remembered forecast", () => {
  it("GivenAWrittenForecast_WhenRead_ThenItIsTheSame", () => {
    const store = fakeStore();
    writeLastForecast(store, { ...last, elevation: 12500 });
    expect(readLastForecast(store)).toEqual({ ...last, elevation: 12500 });
  });

  it.each([
    ["nothing", null],
    ["not JSON", "{"],
    ["not an object", "7"],
    ["no point", "{}"],
    ["a point as text", '{"latitude":"39.1","longitude":"-107.6"}'],
    ["a point out of range", '{"latitude":91,"longitude":-107.6}'],
  ])("GivenStorageHolding %s_WhenRead_ThenNothingIsRemembered", (_what, stored) => {
    expect(readLastForecast(fakeStore(stored))).toBeNull();
  });

  it("GivenAnOddAreaAndElevation_WhenRead_ThenOnlyThePointIsKept", () => {
    const stored = '{"latitude":39.1,"longitude":-107.6,"area":"../x","elevation":"12500"}';
    expect(readLastForecast(fakeStore(stored))).toEqual({ ...last, area: null });
  });

  it("GivenStorageIsBlocked_WhenUsed_ThenNothingThrows", () => {
    expect(readLastForecast(throwing)).toBeNull();
    expect(readLastForecast(null)).toBeNull();
    expect(() => writeLastForecast(throwing, last)).not.toThrow();
  });
});

describe("startPath", () => {
  it("GivenARememberedSavedArea_WhenStarting_ThenOpensItAtItsElevation", () => {
    expect(startPath({ ...last, elevation: 12500 }, AREAS)).toBe(
      "/forecast?latitude=39.1&longitude=-107.6&area=z1&elevation=12500",
    );
  });

  it("GivenNothingRemembered_WhenStarting_ThenOpensTheFirstAreaByNameWhateverItsCase", () => {
    expect(startPath(null, AREAS)).toBe("/forecast?latitude=39.1&longitude=-107.6&area=b1");
    expect(startPath(null, AREAS.slice(0, 2))).toContain("area=a1");
  });

  it("GivenNothingRememberedAndNoAreas_WhenStarting_ThenGoesNowhere", () => {
    expect(startPath(null, [])).toBeNull();
    expect(startPath(null, null)).toBeNull();
  });

  it("GivenADeletedArea_WhenStarting_ThenFallsBack", () => {
    const deleted = { ...last, area: "gone", elevation: 12500 };
    expect(startPath(deleted, AREAS)).toBe("/forecast?latitude=39.1&longitude=-107.6&area=b1");
    expect(startPath(deleted, [])).toBeNull();
  });
});

describe("RememberForecast", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("GivenADeleteDrawsThePageWithNoArea_WhenItDoes_ThenTheAreaStaysRemembered", async () => {
    const page = await mountOnFakeDom();
    const store = fakeStore();
    vi.stubGlobal("localStorage", store);
    const show = (now: LastForecast) =>
      act(async () => page.root.render(createElement(RememberForecast, now)));

    await show({ ...last, elevation: 12500 });
    await show({ ...last, area: null });
    expect(readLastForecast(store)).toEqual({ ...last, elevation: 12500 });

    // Another place is remembered as usual, and so is the first point opened again after it.
    await show({ ...last, latitude: 40, area: null });
    expect(readLastForecast(store)).toEqual({ ...last, latitude: 40, area: null });
    await show({ ...last, area: null });
    expect(readLastForecast(store)).toEqual({ ...last, area: null });
    await act(async () => page.root.unmount());
  });
});
