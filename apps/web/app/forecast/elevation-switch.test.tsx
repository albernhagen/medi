// The elevation switch and the "By elevation" table's buttons (MEDI-653), pressed on the stand-in for
// the DOM in areas/fake-dom.ts. The rules are in areas/elevations.ts and by-elevation.ts.
import { act } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AccountUnits } from "../../components/account-units";
import type { ApiArea } from "../areas/areas";
import { elevationOptions, suggestedFeet, type DefaultOutcome } from "../areas/elevations";
import { ElevationsEditor } from "../areas/elevations-editor";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import type { ByElevationView } from "./by-elevation";
import { ByElevation } from "./by-elevation-view";
import { elevationHref, ElevationProvider } from "./elevation-choice";
import { ElevationSwitch } from "./elevation-switch";
import { LAST_FORECAST_KEY } from "./last-forecast";
import { RememberForecast } from "./remember-forecast";

const router = vi.hoisted(() => ({ replaced: [] as unknown[][] }));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ replace: (...args: unknown[]) => router.replaced.push(args) }),
}));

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
const cells = (feet: number, next24h: string) => ({
  feet,
  loaded: true,
  next24h,
  next3d: "9″",
  next7d: "14″",
  type: "Light, 17 to 1",
  temperatures: "9° / 21°",
  freezing: "Below freezing all week",
});
const view: ByElevationView = {
  rows: [cells(12500, "6″"), cells(11018, "4″")],
  wind: { speed: "12 mph", gusts: "gusts 32 mph at 2 PM" },
};
const NOTE = "Worked out from the forecast at 11,018 ft.";
const POINT = "latitude=37.9&longitude=-107.7&area=red1";

const screen = (area: ApiArea, shown: number, save = vi.fn()) => (
  <ElevationProvider
    areaId={area.id}
    options={elevationOptions(area)}
    shown={shown}
    saveDefault={save}
  >
    <ElevationSwitch label="Charts at" />
    <ByElevation view={view} note={NOTE} />
  </ElevationProvider>
);

describe("elevationHref", () => {
  it("GivenAViewAndAChosenDay_WhenAnElevationIsChosen_ThenBothStay", () => {
    expect(elevationHref(`?${POINT}&elevation=12500&view=charts&day=2026-02-22`, 11018)).toBe(
      `/forecast?${POINT}&elevation=11018&view=charts&day=2026-02-22`,
    );
  });
});

describe("the switch and the table as drawn", () => {
  const html = renderToStaticMarkup(screen(pass, 11018));
  const plain = html.split(/<[^>]*>/).join("");

  it("GivenTwoElevations_ThenAButtonEachHighestFirstWithTheShownOnePressed", () => {
    expect(
      [...html.matchAll(/aria-pressed="(\w+)">(?:<strong>)?([^<]+)/g)].map((m) => [m[2], m[1]]),
    ).toEqual([
      ["12,500 ft", "false"],
      ["11,018 ft", "true"],
      ["12,500 ft", "false"],
      ["11,018 ft", "true"],
    ]);
  });

  it("GivenTheTable_ThenFeetInBoldBeforeTheNameAndWindOnceAcrossBoth", () => {
    expect(html).toContain('<strong>12,500 ft</strong><span class="quiet">Ski line</span>');
    expect(html.match(/ rowspan="2"/gi)).toHaveLength(1);
    expect(plain.split("12 mph, gusts 32 mph at 2 PM (same at all elevations)")).toHaveLength(2);
    expect(html.match(/role="rowheader"/g)).toHaveLength(2);
  });

  it("GivenTheDefault_ThenItIsMarkedAndTheOtherHasTheButton", () => {
    expect(html.match(/Make default/g)).toHaveLength(1);
    expect(plain).toContain("Make default for 12,500 ft");
    expect(plain).toContain(
      "★ 11,018 ft is this area's default. The Areas table and the daily email show its snow, and say when rain or thaw reaches it.".replaceAll(
        "'",
        "&#x27;",
      ),
    );
  });

  it("GivenOneElevation_ThenNeitherSwitchNorTable", () => {
    const one = { ...pass, elevations: pass.elevations!.slice(0, 1) };
    expect(renderToStaticMarkup(screen(one, 11018))).toBe("");
  });

  it("GivenTheForecastsAreOnTheirWay_ThenItSaysSoAndEveryCellIsADash", () => {
    const waiting = renderToStaticMarkup(
      <ElevationProvider
        areaId="red1"
        options={elevationOptions(pass)}
        shown={11018}
        saveDefault={vi.fn()}
      >
        <ByElevation view={{ rows: [], wind: null }} note={NOTE} loading />
      </ElevationProvider>,
    );
    expect(waiting).toContain("Loading each elevation&#x27;s forecast…");
    expect(waiting.match(/no data/g)).toHaveLength(12);
    expect(waiting).not.toContain("didn&#x27;t load");
  });
});

describe("pressing them", () => {
  let page = {} as FakePage;
  const written: string[] = [];
  const at = (search: string) =>
    vi.stubGlobal("location", { pathname: "/forecast", search, hash: "" });
  const show = (node: React.ReactNode) => act(async () => page.root.render(node));
  const buttons = (words: string) =>
    page.container.all((n) => n.nodeName === "button" && n.textContent.startsWith(words));
  const status = () =>
    page.container.all((n) => n.attributes.get("role") === "status")[0]!.textContent;
  const marked = () =>
    page.container
      .all((n) => n.nodeName === "tr" && n.textContent.includes("★ Default"))
      .map((n) => n.textContent.slice(0, 9));

  beforeEach(async () => {
    router.replaced = [];
    written.length = 0;
    page = await mountOnFakeDom();
    at(`?${POINT}&view=charts`);
    vi.stubGlobal("history", {
      replaceState: (_state: unknown, _title: string, url: string) => written.push(url),
    });
  });
  afterEach(async () => {
    await act(async () => page.root.unmount());
    vi.unstubAllGlobals();
  });

  const HIGH_URL = [`/forecast?${POINT}&view=charts&elevation=12500`, { scroll: false }];

  it("GivenTheSwitchOrTheTablesButton_WhenPressed_ThenTheAddressNamesTheElevation", async () => {
    await show(screen(pass, 11018));
    for (const button of buttons("12,500 ft")) await page.press(button);
    expect(router.replaced).toEqual([HIGH_URL, HIGH_URL]);
  });

  it("GivenACellOfAnotherElevation_WhenPressed_ThenItIsChosen_AndTheWindIsNoOnes", async () => {
    await show(screen(pass, 11018));
    const cell = (words: string): FakeNode =>
      page.container.all((n) => n.nodeName === "td" && n.textContent.includes(words))[0]!;
    await page.press(cell("12 mph"));
    expect(router.replaced).toEqual([]);
    await page.press(cell("6″"));
    expect(router.replaced).toEqual([HIGH_URL]);
  });

  it("GivenTheShownElevation_WhenPressedAgain_ThenNothingLoads", async () => {
    await show(screen(pass, 11018));
    for (const button of buttons("11,018 ft")) await page.press(button);
    expect(router.replaced).toEqual([]);
  });

  it("GivenMakeDefault_WhenSaved_ThenTheServersPageMarksItAndTheChartsStay", async () => {
    const save = vi.fn(async () => ({ saved: true, message: "12,500 ft is now the default." }));
    await show(screen(pass, 11018, save));
    await page.press(buttons("Make default")[0]!);
    expect(save.mock.calls).toEqual([["red1", 12500, "imperial"]]);
    // The elevation on screen goes in the address, so the new default doesn't move the page.
    expect(written).toEqual([`/forecast?${POINT}&view=charts&elevation=11018`]);
    expect(status()).toBe("12,500 ft is now the default.");
    await show(screen({ ...pass, defaultElevationFeet: 12500 }, 11018, save));
    expect(marked()).toEqual(["12,500 ft"]);
    expect(status()).toBe("12,500 ft is now the default.");
    expect(router.replaced).toEqual([]);
  });

  it("GivenMakeDefaultsAnswer_WhenThePageChangesToMetric_ThenTheLineInFeetGoes (MEDI-901)", async () => {
    const save = vi.fn(async () => ({ saved: true, message: "12,500 ft is now the default." }));
    const inUnits = (units: "imperial" | "metric") => (
      <AccountUnits units={units}>{screen(pass, 11018, save)}</AccountUnits>
    );
    await show(inUnits("imperial"));
    await page.press(buttons("Make default")[0]!);
    expect(status()).toBe("12,500 ft is now the default.");
    await show(inUnits("metric"));
    expect(status()).toBe("");
  });

  it("GivenAnElevationInTheAddress_WhenMakeDefaultIsPressed_ThenTheAddressStays", async () => {
    at(`?${POINT}&elevation=12500`);
    await show(screen(pass, 12500, vi.fn().mockResolvedValue({ saved: true, message: "ok" })));
    await page.press(buttons("Make default")[0]!);
    expect(written).toEqual([]);
    // One the area doesn't follow doesn't hold the page in place, so it is replaced.
    at(`?${POINT}&elevation=9000`);
    await page.press(buttons("Make default")[0]!);
    expect(written).toEqual([`/forecast?${POINT}&elevation=12500`]);
  });

  it("GivenMakeDefaultPutTheElevationInTheAddress_ThenTheRememberedForecastFollowsTheDefaultUntilOneIsChosen", async () => {
    const kept: unknown[] = [];
    vi.stubGlobal("localStorage", {
      getItem: () => null,
      setItem: (key: string, value: string) => {
        if (key === LAST_FORECAST_KEY) kept.push(JSON.parse(value).elevation);
      },
    });
    const save = vi.fn().mockResolvedValue({ saved: true, message: "ok" });
    const moved = { ...pass, defaultElevationFeet: 12500 };
    /** The page the server draws: `named` is the elevation it read from the address. */
    const drawn = (area: ApiArea, shown: number, named: number | null) => (
      <ElevationProvider
        areaId={area.id}
        options={elevationOptions(area)}
        shown={shown}
        saveDefault={save}
      >
        <ElevationSwitch label="Charts at" />
        <ByElevation view={view} note={NOTE} />
        <RememberForecast latitude={37.9} longitude={-107.7} area={area.id} elevation={named} />
      </ElevationProvider>
    );
    await show(drawn(pass, 11018, null));
    await page.press(buttons("Make default")[0]!);
    expect(written).toEqual([`/forecast?${POINT}&view=charts&elevation=11018`]);
    await show(drawn(moved, 11018, 11018));
    expect(new Set(kept)).toEqual(new Set([null]));
    // Chosen with the switch, each is remembered, the one Make default had put there too.
    at(`?${POINT}&view=charts&elevation=11018`);
    await page.press(buttons("12,500 ft")[0]!);
    await show(drawn(moved, 12500, 12500));
    expect(kept.at(-1)).toBe(12500);
    await page.press(buttons("11,018 ft")[0]!);
    await show(drawn(moved, 11018, 11018));
    expect(kept.at(-1)).toBe(11018);
  });

  it.each([
    ["Refuses", async () => ({ saved: false, message: "Not confirmed." }), "Not confirmed."],
    [
      "NeverAnswers",
      () => Promise.reject(new Error("dropped")),
      "Medi couldn't confirm that 12,500 ft is now the default.",
    ],
  ])("GivenTheSave_%s_ThenTheOldDefaultStaysMarkedAndItSaysSo", async (_name, save, words) => {
    await show(screen(pass, 11018, vi.fn(save)));
    await page.press(buttons("Make default")[0]!);
    expect(status()).toContain(words);
    expect(marked()).toEqual(["11,018 ft"]);
    expect(buttons("Make default")).toHaveLength(1);
  });

  it("GivenASaveIsUnderWay_WhenPressedAgain_ThenItIsSentOnceAndSaysSaving", async () => {
    let finish: (outcome: DefaultOutcome) => void = () => {};
    const save = vi.fn(() => new Promise<DefaultOutcome>((resolve) => (finish = resolve)));
    await show(screen(pass, 11018, save));
    await page.press(buttons("Make default")[0]!);
    await page.press(buttons("Saving…")[0]!);
    expect(save).toHaveBeenCalledTimes(1);
    await act(async () => finish({ saved: true, message: "Saved." }));
    expect(buttons("Saving…")).toEqual([]);
  });
});

describe("ElevationsEditor", () => {
  it("GivenItIsClosed_WhenDrawn_ThenOnlyTheButton", () => {
    const html = renderToStaticMarkup(
      <ElevationsEditor area={pass} ownFeet={11018} save={vi.fn()} />,
    );
    expect(html).toContain("Edit elevations");
    expect(html).not.toContain("<form");
  });

  it("GivenAPlace_WhenANewRowIsAdded_ThenItSuggests1500FeetUpWhenInRange", () => {
    expect(suggestedFeet(11018)).toBe("12518");
    expect(suggestedFeet(20000)).toBe("");
  });
});
