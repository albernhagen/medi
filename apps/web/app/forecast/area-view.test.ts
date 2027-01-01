import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { areaTabs, openView, type AreaTab, type Forecasters } from "./area-tabs";
import {
  centred,
  chooseDay,
  cutEdges,
  forecastHref,
  placeBar,
  queryText,
  viewForSection,
  viewHref,
} from "./area-view";
import type { ForecastState } from "./forecast";
import { AREA_VIEWS, PAGE_SECTIONS, showsSection } from "./page-sections";
import { sampleForecast } from "./sample";
import { hasOfficeWords, type ApiTownForecast } from "./town-forecast";

const input = { latitude: "39.1", longitude: "-107.6" };
const at = (countryCode: string): ForecastState => {
  const f = sampleForecast();
  return { status: "ready", input, forecast: { ...f, point: { ...f.point, countryCode } } };
};

const EVERY_TAB: AreaTab[] = AREA_VIEWS.map((view) => ({ view, has: true }));
const NONE: Forecasters = { discussion: null, savedArea: false };
const named = (tabs: AreaTab[]) => tabs.map((tab) => tab.view);

describe("which view an address opens (MEDI-706)", () => {
  it("GivenNoViewOrAnUnknownOne_ThenOverview", async () => {
    for (const asked of [null, "", "nope", "Charts"]) {
      expect(await openView(asked, EVERY_TAB)).toEqual({ shown: "overview", tabs: EVERY_TAB });
    }
    for (const view of AREA_VIEWS) expect((await openView(view, EVERY_TAB)).shown).toBe(view);
  });

  it("GivenTheOldNameWeather_ThenChartsOpens_AndLinksWriteItsNameNow (MEDI-757)", async () => {
    expect((await openView("weather", EVERY_TAB)).shown).toBe("charts");
    expect(forecastHref("latitude=1&view=weather", { day: "2026-02-21" })).toBe(
      "/forecast?latitude=1&view=charts&day=2026-02-21",
    );
    expect(forecastHref("view=nope", {})).toBe("/forecast?view=nope");
  });

  it("GivenAViewThisPointDoesntHave_ThenOverviewWithoutItsTab", async () => {
    const overview: AreaTab = { view: "overview", has: true };
    expect((await openView("history", [overview])).shown).toBe("overview");
    const late = [overview, { view: "discussion", has: Promise.resolve(false) } as const];
    expect(await openView("discussion", late)).toEqual({ shown: "overview", tabs: [overview] });
  });

  it("GivenAViewThatWaitsForAnAnswer_ThenOnlyAnAddressThatNamesItWaits", async () => {
    const never = new Promise<boolean>(() => {});
    const tabs: AreaTab[] = [
      { view: "overview", has: true },
      { view: "discussion", has: Promise.resolve(true) },
      { view: "history", has: never },
    ];
    expect((await openView(null, tabs)).shown).toBe("overview");
    const opened = await openView("discussion", tabs);
    expect(opened.shown).toBe("discussion");
    // Its own tab is settled, so it shows with the page's first paint.
    expect(opened.tabs.map((tab) => tab.has)).toEqual([true, true, never]);
  });

  it("GivenADay_ThenOnlyOneTheForecastHasCounts", () => {
    expect(chooseDay("2026-02-21", ["2026-02-20", "2026-02-21"])).toBe("2026-02-21");
    expect(chooseDay("2026-01-01", ["2026-02-20"])).toBeNull();
    expect(chooseDay(null, ["2026-02-20"])).toBeNull();
  });
});

describe("the views a point has", () => {
  const yes = () => Promise.resolve(true);

  it("GivenAForecast_ThenHistoryShowsOnlyWithASection_AndTomerOnlyForASavedArea", () => {
    const saved = { discussion: null, savedArea: true };
    expect(named(areaTabs(at("US"), true, saved))).toEqual([...AREA_VIEWS]);
    expect(named(areaTabs(at("US"), false, NONE))).toEqual([
      "overview",
      "charts",
      "avalanche",
      "discussion",
      "snowpack",
      "maps",
    ]);
  });

  it("GivenASavedArea_ThenItsHistoryTabShowsWhateverTheAccuracyHas (MEDI-429)", () => {
    // The accuracy is switched off, or Medi has no stations to score against, as in Quebec.
    for (const [state, on] of [
      [at("US"), false],
      [at("CA"), true],
    ] as const) {
      const tab = { view: "history", has: true };
      expect(areaTabs(state, on, { discussion: null, savedArea: true })).toContainEqual(tab);
      expect(areaTabs(state, on, NONE)).not.toContainEqual(tab);
    }
  });

  it("GivenAUsPoint_ThenItsDiscussionTabWaitsForNothing_AndACanadianOnesForTheAnswer", async () => {
    const discussion = (state: ForecastState, slow: Forecasters) =>
      areaTabs(state, false, slow).find((tab) => tab.view === "discussion")?.has;
    expect(discussion(at("US"), NONE)).toBe(true);
    expect(discussion(at("CA"), NONE)).toBeUndefined();
    const has = discussion(at("CA"), { discussion: yes(), savedArea: false });
    expect(has).toBeInstanceOf(Promise);
    expect(await has).toBe(true);
  });

  it("GivenAnAnswerThatFails_ThenItsTabDoesntShowAndNothingIsThrown", async () => {
    const failed = { discussion: Promise.reject(new Error("signed out")), savedArea: false };
    const discussion = areaTabs(at("CA"), false, failed).find((tab) => tab.view === "discussion");
    expect(await discussion?.has).toBe(false);
  });

  it("GivenASavedArea_ThenItsTomerTabWaitsForNoAnswer (MEDI-907)", () => {
    for (const country of ["US", "CA"]) {
      const tabs = areaTabs(at(country), false, { discussion: null, savedArea: true });
      expect(tabs).toContainEqual({ view: "tomer", has: true });
    }
  });

  it("GivenNoForecast_ThenOnlyTheViewsThatStillHaveSomething", () => {
    const failing = (failure: "unavailable" | "not_covered", slow: Forecasters) =>
      named(areaTabs({ status: "failed", input, failure }, true, slow));
    expect(failing("unavailable", { discussion: yes(), savedArea: true })).toEqual([
      "overview",
      "avalanche",
      "discussion",
      "tomer",
      "maps",
      "history",
    ]);
    expect(failing("not_covered", { discussion: null, savedArea: true })).toEqual(["overview"]);
    expect(areaTabs({ status: "form", input, errors: {} }, true, NONE)).toEqual([]);
  });

  it("GivenATownForecastAnswer_ThenTheDiscussionViewShowsUnlessThereIsNone (MEDI-757)", async () => {
    const answer = (town: ApiTownForecast["town"]) =>
      Promise.resolve({
        ok: true as const,
        townForecast: {
          town,
          alerts: { status: "failed" },
          mountainWeatherForecast: null,
        } as const,
      });
    const nws = Promise.resolve(null);
    const none = Promise.resolve(null);
    const town = { name: "x", region: "", distanceKm: 1, issuedAt: "", url: "", periods: [] };
    expect(await hasOfficeWords(at("CA"), nws, answer({ status: "ok", town }))).toBe(true);
    expect(await hasOfficeWords(at("CA"), nws, answer({ status: "none" }))).toBe(false);
    // It didn't load, which the view says: that isn't an answer of none.
    expect(await hasOfficeWords(at("CA"), nws, answer({ status: "failed" }))).toBe(true);
    expect(await hasOfficeWords(at(""), nws, none)).toBe(false);
  });
});

describe("links between views", () => {
  const params = {
    latitude: "39.1",
    longitude: ["-107.6", "9"],
    area: "a1",
    elevation: "12500",
    name: "Red & White",
    day: "2026-02-21",
    empty: undefined,
  };

  it("GivenTheAddress_WhenAnotherViewIsLinked_ThenEverythingElseStays", () => {
    const href = viewHref(queryText({ ...params, view: "charts" }), "snowpack");
    expect(Object.fromEntries(new URL(href, "http://x").searchParams)).toEqual({
      latitude: "39.1",
      longitude: "-107.6",
      area: "a1",
      elevation: "12500",
      name: "Red & White",
      day: "2026-02-21",
      view: "snowpack",
    });
    expect(viewHref("latitude=1", "snowpack", "season-snowpack")).toBe(
      "/forecast?latitude=1&view=snowpack#season-snowpack",
    );
    expect(forecastHref("latitude=1&elevation=2", { elevation: null })).toBe(
      "/forecast?latitude=1",
    );
  });
});

describe("old links to a section", () => {
  it.each([
    ["#avalanche", "avalanche"],
    ["#discussion", "discussion"],
    ["#video-summary", "tomer"],
    ["#hourly", "charts"],
    ["#nearby", "snowpack"],
    ["#nearby-map", "maps"],
    ["#maps", "maps"],
    ["#season-snowpack", "snowpack"],
    ["#forecast-accuracy", "history"],
    ["#model-notes", "history"],
  ])("GivenAnAddressEndingIn%s_WhenItNamesNoView_ThenItOpens_%s", (hash, view) => {
    expect(viewForSection(hash, null, "overview", AREA_VIEWS)).toBe(view);
    // Once there, the page stays.
    expect(viewForSection(hash, view, view as "charts", AREA_VIEWS)).toBeNull();
  });

  it("GivenSnowSourcesOrNoSection_ThenThePageStaysOnOverview", () => {
    for (const hash of ["#snow", "#sources", "", "#content", "#toString"]) {
      expect(viewForSection(hash, null, "overview", AREA_VIEWS)).toBeNull();
    }
  });

  it("GivenAViewThatShowsTheSectionToo_ThenItStays_AndAnyOtherViewMoves", () => {
    expect(viewForSection("#avalanche", "overview", "overview", AREA_VIEWS)).toBeNull();
    expect(viewForSection("#avalanche", "charts", "charts", AREA_VIEWS)).toBe("avalanche");
    expect(viewForSection("#snow", "history", "history", AREA_VIEWS)).toBe("overview");
  });

  it("GivenThePointHasNoSuchView_ThenThePageStaysSoItNeverLoops", () => {
    const tabs = ["overview", "charts"] as const;
    expect(viewForSection("#forecast-accuracy", "history", "overview", tabs)).toBeNull();
    // Its tab may still be waiting for an answer: the server showed Overview for that address.
    expect(viewForSection("#video-summary", "tomer", "overview", AREA_VIEWS)).toBeNull();
  });

  it("GivenTheDailyEmailAndTheSignInReturn_ThenEverySectionTheyNameHasAView", () => {
    const repo = join(__dirname, "../../../..");
    const email = readFileSync(join(repo, "apps/api/internal/digest/template.go"), "utf8");
    const back = readFileSync(join(__dirname, "../sign-in/return-section.ts"), "utf8");
    const named = [
      ...email.matchAll(/PortalURL \+ "#([\w-]+)"/g),
      ...back.matchAll(/"#([\w-]+)"/g),
    ].map((m) => m[1]);
    expect(new Set(named)).toEqual(new Set(["avalanche", "discussion"]));
    for (const id of named) expect(PAGE_SECTIONS.map((s) => s.id)).toContain(id);
  });
});

describe("the list of sections", () => {
  it("GivenASectionInTheCode_ThenItIsInTheListWithAView", () => {
    const listed = new Set<string>(PAGE_SECTIONS.map((s) => s.id));
    const written = readdirSync(__dirname)
      .filter((file) => file.endsWith(".tsx") && !file.includes(".test."))
      .flatMap((file) => [
        ...readFileSync(join(__dirname, file), "utf8").matchAll(
          /<(?:section|ZoneMap)\s+id="([^"]+)"/g,
        ),
      ])
      .map((m) => m[1]!);
    expect(new Set(written)).toEqual(listed);
  });

  it("GivenTheDangerSection_ThenOverviewAndAvalancheBothShowIt_AndOthersOnlyTheirHome", () => {
    const views = (id: "avalanche" | "hourly") => AREA_VIEWS.filter((v) => showsSection(v, id));
    expect(views("avalanche")).toEqual(["overview", "avalanche"]);
    expect(views("hourly")).toEqual(["charts"]);
  });
});

describe("the docs that name the views and the request limit (MEDI-757)", () => {
  const repo = join(__dirname, "../../../..");
  const read = (path: string) => readFileSync(join(repo, path), "utf8");

  it("GivenTheApisDefaultLimit_ThenTheConstraintsAndFeatureListSayTheSame", () => {
    const config = read("apps/api/internal/config/config.go");
    const limit = /defaultRateLimitPerMinute = (\d+)/.exec(config)![1];
    expect(read("docs/architecture/constraints.md")).toContain(
      `\`MEDI_RATELIMIT_PERMINUTE\` (${limit}) requests a minute`,
    );
    expect(read("docs/product/features.md")).toContain(`${limit} API requests a minute`);
  });

  it.each([
    "docs/architecture/components/weather-forecast.md",
    "docs/features/live-forecast.md",
    "docs/features/day-strip.md",
  ])("Given_%s_ThenItDoesNotNameTheOldWeatherView", (path) => {
    expect(read(path)).not.toMatch(/\b(?:in|to|such as) Weather\b/);
  });
});

describe("one pinned bar at a time", () => {
  const bar = { mark: -100, height: 48, stick: 0, row: null };

  it("GivenTheTopOfThePage_ThenTheBarIsInItsPlace_AndPinnedOnceScrolledPast", () => {
    expect(placeBar({ ...bar, mark: 200 })).toEqual({ pinned: false, shift: 0 });
    expect(placeBar(bar)).toEqual({ pinned: true, shift: 0 });
  });

  it("GivenTheStakeRowArrives_ThenItPushesTheBarOut_AndTheBarIsNotPinnedWhileItIs", () => {
    expect(placeBar({ ...bar, row: { top: 300, bottom: 420 } })).toEqual({
      pinned: true,
      shift: 0,
    });
    expect(placeBar({ ...bar, row: { top: 30, bottom: 150 } })).toEqual({
      pinned: true,
      shift: -18,
    });
    expect(placeBar({ ...bar, row: { top: 0, bottom: 120 } })).toEqual({
      pinned: false,
      shift: 0,
    });
    // The charts' end carries the row up: the bar waits until it is gone.
    expect(placeBar({ ...bar, row: { top: -80, bottom: 40 } }).pinned).toBe(false);
    expect(placeBar({ ...bar, row: { top: -121, bottom: -1 } })).toEqual({
      pinned: true,
      shift: 0,
    });
  });

  it("GivenANotch_ThenBothBarsStickUnderIt", () => {
    const notch = { ...bar, stick: 47 };
    expect(placeBar({ ...notch, mark: 46 }).pinned).toBe(true);
    expect(placeBar({ ...notch, row: { top: 47, bottom: 167 } }).pinned).toBe(false);
  });
});

describe("the row on a narrow screen", () => {
  it("GivenMoreThanFits_ThenOnlyTheCutEdgesFade", () => {
    expect(cutEdges({ scrollLeft: 0, clientWidth: 328, scrollWidth: 480 })).toEqual({
      start: false,
      end: true,
    });
    expect(cutEdges({ scrollLeft: 60, clientWidth: 328, scrollWidth: 480 })).toEqual({
      start: true,
      end: true,
    });
    expect(cutEdges({ scrollLeft: 152, clientWidth: 328, scrollWidth: 480 })).toEqual({
      start: true,
      end: false,
    });
    expect(cutEdges({ scrollLeft: 0, clientWidth: 900, scrollWidth: 900 })).toEqual({
      start: false,
      end: false,
    });
  });

  it("GivenTheCurrentLink_ThenItIsCentredWhenItCanBe", () => {
    expect(centred({ left: 0, width: 70 }, 328)).toBe(0);
    expect(centred({ left: 400, width: 80 }, 328)).toBe(276);
  });
});

describe("the sub nav's styles", () => {
  const css = readFileSync(join(__dirname, "area-nav.css"), "utf8");
  const globals = readFileSync(join(__dirname, "../globals.css"), "utf8");

  it("GivenAnyWidth_ThenItPinsAt48PxInOneRowThatScrollsInsideItself", () => {
    expect(css).toMatch(/\.area-nav \{\s*position: sticky;\s*top: env\(safe-area-inset-top\);/);
    expect(css).toMatch(/\.area-nav\.away \{\s*position: static;/);
    expect(css).toMatch(/\.area-nav-row \{[^}]*min-width: 0;[^}]*overflow-x: auto;/);
    expect(css).toMatch(
      /\.area-nav a,\s*\.area-nav-held::before \{[^}]*min-width: 44px;[^}]*min-height: 48px;/,
    );
    expect(css).toMatch(/\.area-nav a,\s*\.area-nav-held::before \{[^}]*white-space: nowrap;/);
    expect(css).toMatch(/\[aria-current="page"\] \{\s*border-bottom-color: var\(--ink\);/);
    // The danger's place is as wide as one chip, whatever the rating (MEDI-757, MEDI-850).
    expect(css).toMatch(
      /\.area-nav-danger::before \{\s*min-width: 1\.5em;\s*visibility: hidden;\s*content: "0";/,
    );
    // Tokens only.
    expect(css).not.toMatch(/#[0-9a-f]{3,8}\b|rgb\(|box-shadow/i);
  });

  it("GivenTheOldRow_ThenItsStylesAreGone", () => {
    expect(globals).not.toContain("on-this-page");
    expect(css).toMatch(/\.forecast section\[id\],[^{]*\{\s*scroll-margin-top:/);
  });
});
