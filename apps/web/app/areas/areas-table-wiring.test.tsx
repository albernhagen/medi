import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AccountUnits } from "../../components/account-units";
import type { ApiArea } from "./areas";
import { AreasTable } from "./areas-table";
import { mountOnFakeDom, type FakeNode, type FakePage } from "./fake-dom";
import type { ApiGlance, ApiSnowRange } from "./glance";

// Presses the table's "more elevations", sort and column buttons (MEDI-637). The browser tests press
// nothing, so React mounts the real table on the stand-in for the DOM in fake-dom.ts.

const area = (id: string, name: string): ApiArea => ({
  id,
  name,
  latitude: 39.1,
  longitude: -107.6,
  placeName: "",
  createdAt: "2026-12-26T09:00:00Z",
  placeId: `${id}-co`,
});

const snow = (average: number): ApiSnowRange => ({
  average,
  likely: { low: average - 1, high: average + 1 },
  modelsSplit: false,
});

/** An area at 10,000 ft that follows one or two higher elevations. */
const glance = (average: number, others: readonly number[]): ApiGlance => ({
  elevationFeet: 10000,
  station: null,
  weather: {
    status: "ok",
    snow: null,
    noSnow: false,
    modelsDisagree: false,
    gustMph: null,
    next24h: snow(average),
    next3d: snow(average),
    next7d: snow(average),
    // The warmer an area, the less wind it has.
    days: [
      {
        date: "2026-12-30",
        highF: { average: 20 + average, likely: null },
        lowF: null,
        sky: null,
        gust: { average: 40 - average, likely: null, peakHour: 14, windFromDeg: 270 },
        windMph: null,
        freezingFt: null,
      },
    ],
  },
  avalanche: {
    status: "rated",
    level: 2,
    day: "today",
    dayName: "",
    center: "Colorado Avalanche Information Center",
    warning: false,
    centerShortName: "CAIC",
    today: { above: 2, near: 2, below: 1 },
    tomorrow: { above: 2, near: 2, below: 1 },
    problems: [],
    issuedDate: "",
  },
  elevations: [10000, ...others].map((feet) => ({
    label: "",
    feet,
    next24h: snow(average),
    next3d: snow(average),
    next7d: snow(average),
  })),
});

const areas = [area("a1", "Alta"), area("a2", "Skyway")];
const glances = {
  a1: { ok: true, glance: glance(4, [11000, 12000]) },
  a2: { ok: true, glance: glance(9, [11500]) },
} as const;

/** A tab's or device's storage, which outlives the page. */
const fakeStorage = (saved: Record<string, string> = {}) => {
  const items = new Map(Object.entries(saved));
  return {
    getItem: (key: string) => items.get(key) ?? null,
    setItem: (key: string, value: string) => void items.set(key, value),
  };
};

let page = {} as FakePage;

const open = async () => {
  page = await mountOnFakeDom();
  await act(async () => page.root.render(<AreasTable areas={areas} glances={glances} />));
};
const className = (node: FakeNode) => node.attributes.get("class");
const button = (test: (node: FakeNode) => boolean): FakeNode => {
  const [found] = page.container.all((n) => n.nodeName === "button" && test(n));
  if (!found) throw new Error("no such button on the page");
  return found;
};
const bodyRows = () =>
  page.container
    .all((n) => n.nodeName === "tbody")[0]!
    .all((n) => n.nodeName === "tr")
    .map((row) => ({
      row,
      header: row.all((n) => n.nodeName === "th")[0]!,
      sub: className(row) === "area-elevation",
    }));
/** Each row in page order: an area's name, or its sub-row's header. */
const shown = () =>
  bodyRows().map(({ header, sub }) =>
    sub ? header.textContent : header.all((n) => className(n) === "area-name")[0]!.textContent,
  );
const more = (name: string): FakeNode =>
  bodyRows()
    .find(({ header, sub }) => !sub && header.textContent.startsWith(name))!
    .row.all((n) => className(n) === "more-elevations")[0]!;
const expanded = (name: string) => more(name).attributes.get("aria-expanded");
const sortBy = (label: string) =>
  page.press(button((n) => className(n) === "sort-button" && n.textContent.startsWith(label)));

const CLOSED = ["Alta", "Skyway"];
const ALTA_OPEN = ["Alta", "Alta, 11,000 ft", "Alta, 12,000 ft", "Skyway"];

beforeEach(async () => {
  vi.stubGlobal("sessionStorage", fakeStorage());
  vi.stubGlobal("localStorage", fakeStorage());
  await open();
});

afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

describe("an area's more elevations button (MEDI-637)", () => {
  it("GivenAClosedArea_WhenItsButtonIsPressedTwice_ThenItsRowsOpenUnderItAndCloseAgain", async () => {
    expect(shown()).toEqual(CLOSED);
    expect(expanded("Alta")).toBe("false");
    expect(more("Alta").textContent).toContain("2 more elevations");
    expect(more("Skyway").textContent).toContain("1 more elevation");

    await page.press(more("Alta"));
    expect(shown()).toEqual(ALTA_OPEN);
    expect(expanded("Alta")).toBe("true");
    expect(expanded("Skyway")).toBe("false");

    await page.press(more("Alta"));
    expect(shown()).toEqual(CLOSED);
    expect(expanded("Alta")).toBe("false");
  });

  it("GivenAnOpenArea_WhenTheTableIsSorted_ThenItStaysOpenAndItsRowsMoveWithIt", async () => {
    await page.press(more("Alta"));
    await sortBy("7 days");
    expect(shown()).toEqual(["Skyway", "Alta", "Alta, 11,000 ft", "Alta, 12,000 ft"]);
    expect(expanded("Alta")).toBe("true");
    await sortBy("7 days");
    expect(shown()).toEqual(ALTA_OPEN);
  });

  it("GivenAnOpenArea_WhenTheColumnGroupChanges_ThenItStaysOpen", async () => {
    await page.press(more("Alta"));
    await page.press(
      button((n) => n.textContent === "Snowpack" && n.attributes.has("aria-pressed")),
    );
    const [table] = page.container.all((n) => n.nodeName === "table");
    expect(table!.attributes.get("data-group")).toBe("snowpack");
    expect(shown()).toEqual(ALTA_OPEN);
    expect(expanded("Alta")).toBe("true");
  });

  it("GivenEachColumnButton_WhenPressed_ThenItsGroupShowsAndNoOtherIsPressed", async () => {
    const groups = () => page.container.all((n) => n.attributes.has("aria-pressed"));
    for (const [name, group] of [
      ["Safety", "safety"],
      ["Weather", "weather"],
      ["Wind", "wind"],
      ["Snowpack", "snowpack"],
      ["Snow", "snow"],
    ]) {
      await page.press(button((n) => n.textContent === name && n.attributes.has("aria-pressed")));
      const [table] = page.container.all((n) => n.nodeName === "table");
      expect(table!.attributes.get("data-group")).toBe(group);
      const pressed = groups().filter((n) => n.attributes.get("aria-pressed") === "true");
      expect(pressed.map((n) => n.textContent)).toEqual([name]);
    }
  });

  it("GivenAWeatherOrWindHeading_WhenPressed_ThenTheRowsSortByTodaysHighOrPeakGust", async () => {
    const caption = () => page.container.all((n) => n.nodeName === "caption")[0]!.textContent;
    const names = () => shown().filter((name) => !name.includes(","));
    expect(names()).toEqual(["Alta", "Skyway"]);
    expect(caption()).toBe("Your areas, sorted by Area, A to Z");
    await sortBy("Weather Today");
    expect(names()).toEqual(["Skyway", "Alta"]);
    expect(caption()).toBe("Your areas, sorted by High temperature, Today, highest first");
    // Alta has the higher gust and Skyway the higher temperature.
    await sortBy("Wind Today");
    expect(names()).toEqual(["Alta", "Skyway"]);
    expect(caption()).toBe("Your areas, sorted by Peak gust, Today, highest first");
    expect(localStorage.getItem("medi.areasSort")).toBe(
      '{"key":"gustToday","direction":"descending"}',
    );
  });

  it("GivenASavedSort_WhenThePageLoads_ThenTheGroupWithItsColumnShows", async () => {
    for (const [key, group, name] of [
      ["gustToday", "wind", "Wind"],
      ["highDayAfter", "weather", "Weather"],
      ["freezingToday", "weather", "Weather"],
      ["danger", "safety", "Safety"],
      ["recentSlides", "safety", "Safety"],
      ["snowpack", "snowpack", "Snowpack"],
      ["next7d", "snow", "Snow"],
      ["area", "snow", "Snow"],
    ]) {
      await act(async () => page.root.unmount());
      const saved = JSON.stringify({ key, direction: "descending" });
      vi.stubGlobal("localStorage", fakeStorage({ "medi.areasSort": saved }));
      await open();
      const [table] = page.container.all((n) => n.nodeName === "table");
      expect(table!.attributes.get("data-group"), key).toBe(group);
      const pressed = page.container.all((n) => n.attributes.get("aria-pressed") === "true");
      expect(pressed.map((n) => n.textContent)).toEqual([name]);
      const [sorted] = page.container.all((n) => n.attributes.has("aria-sort"));
      expect(className(sorted!)?.split(" ")[0]).toBe(key === "area" ? "col-area" : `col-${group}`);
    }
  });

  it("GivenAnAreaOpenedInThisTab_WhenThePageLoadsAgain_ThenItIsStillOpen", async () => {
    await page.press(more("Alta"));
    await act(async () => page.root.unmount());
    await open();
    expect(shown()).toEqual(ALTA_OPEN);
    expect(expanded("Alta")).toBe("true");
  });

  it("GivenAnAreaIdSavedInTheTab_WhenThePageLoads_ThenThatAreaIsOpen", async () => {
    await act(async () => page.root.unmount());
    vi.stubGlobal("sessionStorage", fakeStorage({ "medi.areasOpen": '["a2"]' }));
    await open();
    expect(shown()).toEqual(["Alta", "Skyway", "Skyway, 11,500 ft"]);
  });

  it("GivenStorageIsBlocked_WhenTheButtonIsPressed_ThenTheRowsStillOpenAndSurviveASort", async () => {
    await act(async () => page.root.unmount());
    const blocked = () => {
      throw new Error("blocked");
    };
    vi.stubGlobal("sessionStorage", { getItem: blocked, setItem: blocked });
    await open();
    await page.press(more("Alta"));
    await sortBy("7 days");
    expect(shown()).toEqual(["Skyway", "Alta", "Alta, 11,000 ft", "Alta, 12,000 ft"]);
  });
});

describe("the sort in both units (MEDI-899)", () => {
  // Values that read the same in inches and differ in centimetres, and the other way round.
  const close = {
    a1: { ok: true, glance: glance(6.1, []) },
    a2: { ok: true, glance: glance(6.4, []) },
    a3: { ok: true, glance: glance(6.45, []) },
  } as const;
  const three = [...areas, area("a3", "Bell")];

  it("GivenEachUnits_WhenEveryColumnIsPressedTwice_ThenTheRowsAreInTheSameOrder", async () => {
    const orders = async (units: "imperial" | "metric") => {
      vi.stubGlobal("localStorage", fakeStorage());
      page = await mountOnFakeDom();
      await act(async () =>
        page.root.render(
          <AccountUnits units={units}>
            <AreasTable areas={three} glances={close} />
          </AccountUnits>,
        ),
      );
      const columns = page.container.all((n) => className(n) === "sort-button");
      const seen: string[][] = [];
      for (const column of [...columns, ...columns]) {
        await page.press(column);
        seen.push(shown());
      }
      expect(page.container.textContent).toContain(units === "metric" ? "16 cm" : "6″");
      await act(async () => page.root.unmount());
      return seen;
    };
    const inches = await orders("imperial");
    expect(inches).toContainEqual(["Bell", "Skyway", "Alta"]);
    expect(await orders("metric")).toEqual(inches);
  });
});
