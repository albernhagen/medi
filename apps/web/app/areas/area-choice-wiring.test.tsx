import { readFileSync } from "node:fs";
import { act, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Coordinates } from "../../lib/coordinates";
import type { ApiArea, SaveAreaState } from "./areas";
import { MAP_ID, initialView, project, viewBox } from "./areas-map";
import { AreasMap } from "./areas-map-view";
import { AreasView } from "./areas-view";
import { mountOnFakeDom, type FakeNode, type FakePage } from "./fake-dom";
import { BASE_MAP_UNAVAILABLE } from "./map-style";
import type { OfficialPlace } from "./official-places";
import { MAP_TAB_ID, PHONE_QUERY, VIEW_STORAGE_KEY } from "./phone-view";

// Runs the effects and presses that tie the map's pins to the table's rows (MEDI-322). The
// browser tests press nothing, so React mounts the real page view on the stand-in for the DOM in
// fake-dom.ts.
// The base map is replaced by a recorder; its own test is base-map-drawing.test.ts.

const base = vi.hoisted(() => ({
  centred: [] as unknown[],
  onPin: (() => {}) as (id: string) => void,
  onPick: (() => {}) as (point: { latitude: number; longitude: number }) => void,
  onState: (() => {}) as (state: "ready" | "failed") => void,
  attached: 0,
}));
// The line with the data's age reads the app router, which only Next.js mounts (MEDI-647).
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: () => {} }) }));

// The add-place sheet's server actions. The look-ups never answer: Save area mustn't need them.
const server = vi.hoisted(() => ({
  add: vi.fn(async () => ({ status: "failed", message: "Refused." })),
  shared: vi.fn(() => new Promise<never>(() => {})),
}));
vi.mock("./actions", () => ({
  addPlaceAction: server.add,
  sharedPlacesAction: server.shared,
  lookupPlaceAction: () => new Promise<never>(() => {}),
  officialNearAction: async () => [],
  addNearbyAction: vi.fn(),
}));

vi.mock("./base-map", () => ({
  keepBaseMap: (on: { onState: typeof base.onState }) => {
    base.onState = on.onState;
    return {
      attach: (_container: unknown, on: Pick<typeof base, "onPin" | "onPick">) => {
        base.attached++;
        base.onPin = on.onPin;
        base.onPick = on.onPick;
      },
      setAreas: () => {},
      setSnow: () => {},
      setPicked: () => {},
      setAvalanches: () => {},
      centre: (point: unknown) => base.centred.push(point),
      zoom: () => false,
      detach: () => {},
    };
  },
}));

const area = (id: string, name: string, at: Coordinates): ApiArea => ({
  id,
  name,
  ...at,
  placeName: "",
  createdAt: "2026-12-26T09:00:00Z",
});
const MESA = { latitude: 39.05, longitude: -108.06 };
const ROGERS = { latitude: 51.3, longitude: -117.5 };
const areas = [area("a1", "Mesa Lakes", MESA), area("a2", "Rogers Pass", ROGERS)];

const asked = vi.fn(async () => ({ ok: false, failure: "unavailable" }) as const);
const page = (
  saved: readonly ApiArea[],
  around?: Coordinates,
  official: readonly OfficialPlace[] = [],
): ReactNode => (
  <AreasView
    result={{ ok: true, areas: [...saved] }}
    glances={{}}
    fetchedAt="2026-12-30T16:05:00Z"
    map={
      <AreasMap
        pins={saved.map(({ id, name, latitude, longitude }) => ({ id, name, latitude, longitude }))}
        official={official}
        zones={{ ok: false }}
        around={around}
        lookup={asked}
        save={async (state: SaveAreaState) => state}
      />
    }
  />
);

let { container, root, scrolls, press, submit } = {} as FakePage;

const find = (what: string, test: (node: FakeNode) => boolean): FakeNode => {
  const [found] = container.all(test);
  if (!found) throw new Error(`no ${what} on the page`);
  return found;
};
const row = (name: string) =>
  find(`row for ${name}`, (n) => n.nodeName === "tr" && n.textContent.startsWith(name));
const inRow = (name: string, tag: string) => row(name).all((n) => n.nodeName === tag)[0]!;
const pin = (name: string) =>
  find(`pin for ${name}`, (n) => n.attributes.get("aria-label") === `${name}: mark its row`);
const NAMES = areas.map((a) => a.name);
/** The areas marked now, in the table and on the plain map. */
const marked = () => ({
  rows: NAMES.filter((name) => row(name).attributes.get("aria-current") === "true"),
  pins: NAMES.filter((name) => pin(name).attributes.get("aria-pressed") === "true"),
});
const shownView = () => find("plain map", (n) => n.nodeName === "svg").attributes.get("viewBox");
const centredOn = (at: Coordinates) => viewBox({ ...initialView(areas), ...project(at) });

beforeEach(async () => {
  base.centred = [];
  ({ container, root, scrolls, press, submit } = await mountOnFakeDom());
  await act(async () => root.render(page(areas)));
});

afterEach(async () => {
  await act(async () => root.unmount());
  vi.unstubAllGlobals();
});

describe("the official places on the Areas map (MEDI-847)", () => {
  const PASS: OfficialPlace = {
    id: "red-mountain-pass-co",
    name: "Red Mountain Pass",
    alsoCalled: [],
    kind: "pass",
    latitude: 37.898,
    longitude: -107.713,
    elevationFeet: 11_018,
    region: "San Juans",
    state: "Colorado",
  };
  const ABOUT = "Red Mountain Pass, Pass, 11,018 ft: see this place";
  const dot = () => find("the open dot", (n) => n.attributes.get("aria-label") === ABOUT);
  const card = () =>
    find("the card", (n) => n.attributes.get("aria-label") === "Selected place").textContent;
  beforeEach(async () => {
    asked.mockClear();
    await act(async () => root.render(page(areas, undefined, [PASS])));
  });

  it("GivenAPlaceThatIsntSaved_ThenAnOpenDotWithNoNameThatTabPassesBy_AndTheViewIsTheAreas", () => {
    const [circle] = dot().all((n) => n.nodeName === "circle");
    expect(circle!.attributes.get("class")).toBe("map-pin map-pin-place map-pin-official");
    expect(dot().all((n) => n.nodeName === "text")).toEqual([]);
    expect(dot().attributes.get("tabindex")).toBe("-1");
    expect(shownView()).toBe(viewBox(initialView(areas)));
    expect(container.textContent).toContain(
      "Small open dots are official places you haven't saved.",
    );
  });

  it.each([
    ["the plain map", async () => press(dot())],
    ["the base map", async () => act(async () => base.onPin(PASS.id))],
  ])("GivenADotOn %s_WhenPressed_ThenItsCardOpensWithNoLookup", async (_map, pressDot) => {
    await pressDot();
    expect(card()).toContain("Red Mountain Pass");
    expect(card()).toContain("11,018 ft");
    expect(card()).toContain("Open forecast");
    expect(card()).toContain("Save");
    const link = find("the link", (n) => n.attributes.get("class") === "map-open");
    // The link carries the name, so the forecast is headed with it (MEDI-488).
    expect(link.attributes.get("href")).toBe(
      "/forecast?latitude=37.898&longitude=-107.713&name=Red+Mountain+Pass",
    );
    expect(asked).not.toHaveBeenCalled();
    expect(marked()).toEqual({ rows: [], pins: [] });
  });

  it("GivenADotsCard_WhenSaveThenSaveAreaArePressedAtOnce_ThenItSavesOnTheOfficialPlace", async () => {
    await press(dot());
    // The stand-in doesn't send a form at a press on its button, so each form is sent.
    await submit(find("Save", (n) => n.attributes.get("class") === "map-save"));
    const sheet = find("the sheet", (n) => n.nodeName === "dialog");
    await submit(sheet.all((n) => n.nodeName === "form")[0]!);
    expect(server.add).toHaveBeenCalledWith({
      name: "Red Mountain Pass",
      latitude: 37.898,
      longitude: -107.713,
      placeId: "red-mountain-pass-co",
      elevations: expect.objectContaining({ ownFeet: 11_018 }),
    });
    // The card knows the place, so nothing is looked up for the sheet.
    expect(server.shared).not.toHaveBeenCalled();
  });

  it("GivenNoPlaces_ThenTheHelpSaysNothingOfDots", async () => {
    await act(async () => root.render(page(areas)));
    expect(container.textContent).not.toContain("open dots");
  });
});

describe("the Areas map and table together (MEDI-322)", () => {
  it("GivenThePageOpens_WhenNothingIsChosen_ThenNothingIsMarkedAndNothingMoves", () => {
    expect(marked()).toEqual({ rows: [], pins: [] });
    expect(shownView()).toBe(viewBox(initialView(areas)));
    expect(base.centred).toEqual([]);
    expect(scrolls).toEqual([]);
  });

  it("GivenARowIsPressed_ThenItsPinIsMarkedAndBothMapsCentreOnItWithoutScrolling", async () => {
    await press(inRow("Rogers Pass", "td"));
    expect(marked()).toEqual({ rows: ["Rogers Pass"], pins: ["Rogers Pass"] });
    expect(base.centred).toEqual([expect.objectContaining(ROGERS)]);
    expect(shownView()).toBe(centredOn(ROGERS));
    expect(scrolls).toEqual([]);
  });

  it("GivenTheSameRowIsPressedAgain_ThenTheMapCentresAgain", async () => {
    await press(inRow("Rogers Pass", "td"));
    await press(inRow("Rogers Pass", "td"));
    expect(base.centred).toHaveLength(2);
  });

  it("GivenARowsLinkIsPressed_ThenTheRowIsNotChosen", async () => {
    await press(inRow("Rogers Pass", "a"));
    expect(marked()).toEqual({ rows: [], pins: [] });
    expect(base.centred).toEqual([]);
  });

  it.each([
    ["the plain map", () => press(pin("Rogers Pass"))],
    ["the base map", () => act(async () => base.onPin("a2"))],
  ])("GivenAPinIsPressedOn %s_ThenItsRowIsMarkedAndScrolledToAndTheMapStays", async (_map, go) => {
    await go();
    expect(marked()).toEqual({ rows: ["Rogers Pass"], pins: ["Rogers Pass"] });
    expect(scrolls).toEqual([
      { on: row("Rogers Pass").textContent, options: { block: "center", behavior: "smooth" } },
    ]);
    expect(base.centred).toEqual([]);
    expect(shownView()).toBe(viewBox(initialView(areas)));
  });

  it("GivenShowOnMapIsPressed_ThenTheMapCentresOnTheAreaAndScrollsIntoView", async () => {
    await press(inRow("Rogers Pass", "button"));
    expect(marked()).toEqual({ rows: ["Rogers Pass"], pins: ["Rogers Pass"] });
    expect(base.centred).toEqual([expect.objectContaining(ROGERS)]);
    expect(scrolls).toEqual([{ on: MAP_ID, options: { block: "nearest" } }]);
  });

  it("GivenAChosenRow_WhenTheListReloadsAfterASave_ThenTheMapStaysWhereItIs", async () => {
    await press(inRow("Rogers Pass", "td"));
    await act(async () => root.render(page([...areas, area("a3", "Alta", MESA)])));
    expect(row("Alta")).toBeDefined();
    expect(base.centred).toHaveLength(1);
    expect(marked().rows).toEqual(["Rogers Pass"]);
  });
});

describe("an address with a point, from a forecast's See on the map (MEDI-693)", () => {
  const POINT = { latitude: 39.8, longitude: -105.78 };
  const openAt = async (around?: Coordinates) => {
    await act(async () => root.render(null));
    await act(async () => root.render(page(areas, around)));
  };

  it("GivenThePoint_WhenThePageOpens_ThenTheMapIsCentredOnItAndNotOnTheAreas", async () => {
    await openAt(POINT);
    expect(shownView()).toBe(viewBox(initialView([POINT])));
    await openAt();
    expect(shownView()).toBe(viewBox(initialView(areas)));
  });

  it("GivenAPhone_WhenThePageOpens_ThenItShowsTheMapAndListStillWorks", async () => {
    const view = () =>
      find("views", (n) => n.attributes.has("data-view")).attributes.get("data-view");
    await openAt(POINT);
    expect(view()).toBe("map");
    await press(find("List", (n) => n.nodeName === "button" && n.textContent === "List"));
    expect(view()).toBe("list");
    await openAt();
    expect(view()).toBe("list");
  });
});

describe("the Areas page on a phone (MEDI-649)", () => {
  let stored: Map<string, string>;
  /** Tells the map it has come onto the screen, as the browser does once the page shows it. */
  let showOnScreen: () => void;

  const button = (name: string) =>
    find(`${name} button`, (n) => n.nodeName === "button" && n.textContent === name);
  const shows = () =>
    find("view", (n) => n.attributes.has("data-view")).attributes.get("data-view");
  const pressedSwitch = () =>
    ["List", "Map"].filter((name) => button(name).attributes.get("aria-pressed") === "true");
  const cards = () =>
    container
      .all((n) => n.nodeName === "section")
      .map((n) => n.attributes.get("aria-label"))
      .filter((label) => label === "Marked area" || label === "Selected place");

  /** Opens the page again, as a later visit on the same phone does. */
  async function open(saved: readonly ApiArea[] = areas, node: ReactNode = page(saved)) {
    await act(async () => root.unmount());
    base.attached = 0;
    ({ container, root, scrolls, press } = await mountOnFakeDom());
    vi.stubGlobal("matchMedia", (query: string) => ({
      matches: query === PHONE_QUERY,
      addEventListener: () => {},
      removeEventListener: () => {},
    }));
    vi.stubGlobal("localStorage", {
      getItem: (key: string) => stored.get(key) ?? null,
      setItem: (key: string, value: string) => void stored.set(key, value),
    });
    vi.stubGlobal(
      "IntersectionObserver",
      class {
        constructor(seen: (entries: { isIntersecting: boolean }[]) => void) {
          showOnScreen = () => seen([{ isIntersecting: true }]);
        }
        observe() {}
        disconnect() {}
      },
    );
    await act(async () => root.render(node));
  }

  beforeEach(async () => {
    stored = new Map();
    await open();
  });

  it("GivenNoChoice_WhenThePageOpens_ThenTheListShows", () => {
    expect(shows()).toBe("list");
    expect(pressedSwitch()).toEqual(["List"]);
  });

  it("GivenMapIsChosen_WhenThePageOpensAgain_ThenItOpensOnTheMap", async () => {
    await press(button("Map"));
    expect(shows()).toBe("map");
    expect(stored.get(VIEW_STORAGE_KEY)).toBe("map");
    await open();
    expect(shows()).toBe("map");
    expect(pressedSwitch()).toEqual(["Map"]);
    await press(button("List"));
    expect(stored.get(VIEW_STORAGE_KEY)).toBe("list");
  });

  it("GivenAnUnknownStoredValue_WhenThePageOpens_ThenTheListShows", async () => {
    stored.set(VIEW_STORAGE_KEY, "sideways");
    await open();
    expect(shows()).toBe("list");
  });

  it("GivenBlockedStorage_WhenTheSwitchIsPressed_ThenItStillWorks", async () => {
    const blocked = () => {
      throw new Error("blocked");
    };
    vi.stubGlobal("localStorage", { getItem: blocked, setItem: blocked });
    await press(button("Map"));
    expect(shows()).toBe("map");
    await press(button("List"));
    expect(shows()).toBe("list");
  });

  it("GivenTheListShows_ThenTheMapHasNotStartedUntilItIsOnTheScreen", async () => {
    expect(base.attached).toBe(0);
    await press(button("Map"));
    await act(async () => showOnScreen());
    expect(base.attached).toBe(1);
  });

  it("GivenShowOnMapIsPressed_ThenTheMapShowsWithThePinMarkedAndTheChoiceIsNotKept", async () => {
    await press(inRow("Rogers Pass", "button"));
    expect(shows()).toBe("map");
    expect(marked().pins).toEqual(["Rogers Pass"]);
    expect(base.centred).toEqual([expect.objectContaining(ROGERS)]);
    expect(scrolls.at(-1)).toEqual({ on: MAP_TAB_ID, options: { block: "start" } });
    expect(document.activeElement).toBe(button("Map"));
    expect(stored.has(VIEW_STORAGE_KEY)).toBe(false);
  });

  it("GivenAPinIsPressed_ThenItsCardLeadsBackToItsRow", async () => {
    await press(button("Map"));
    await press(pin("Rogers Pass"));
    expect(cards()).toEqual(["Marked area"]);
    scrolls.length = 0;
    await press(button("Show in list"));
    expect(shows()).toBe("list");
    expect(marked().rows).toEqual(["Rogers Pass"]);
    expect(scrolls).toEqual([
      { on: row("Rogers Pass").textContent, options: { block: "center", behavior: "smooth" } },
    ]);
    expect(document.activeElement).toBe(inRow("Rogers Pass", "a"));
  });

  it("GivenAPlacesCardIsOpen_WhenAPinIsPressed_ThenOnlyTheAreasCardShows", async () => {
    await act(async () => showOnScreen());
    await act(async () => base.onPick(MESA));
    expect(cards()).toEqual(["Selected place"]);
    await act(async () => base.onPin("a2"));
    expect(cards()).toEqual(["Marked area"]);
  });

  it("GivenTheBaseMapCantLoad_ThenThePlainMapKeepsItsPinsAndSaysSo", async () => {
    await press(button("Map"));
    await act(async () => showOnScreen());
    await act(async () => base.onState("failed"));
    expect(container.textContent).toContain(BASE_MAP_UNAVAILABLE);
    expect(pin("Rogers Pass")).toBeDefined();
  });

  it("GivenNoAreas_ThenThereIsNoSwitch_AndTheFirstOneSavedKeepsTheMapOnScreen", async () => {
    await open([]);
    expect(container.all((n) => n.attributes.get("aria-label") === "View")).toEqual([]);
    expect(container.all((n) => n.attributes.has("data-view"))).toEqual([]);
    await act(async () => root.render(page(areas)));
    expect(shows()).toBe("map");
  });

  it("GivenNoAreas_WhenARefreshDoesNotLoadTheList_ThenTheListShowsSayingSo", async () => {
    await open([]);
    await act(async () =>
      root.render(
        <AreasView result={{ ok: false }} fetchedAt="2026-12-30T16:05:00Z" map={<p>the map</p>} />,
      ),
    );
    expect(shows()).toBe("list");
  });

  it.each([
    ["didn't load", { ok: false } as const, "Your areas didn"],
    [
      "was rate limited",
      { ok: false, failure: "rate_limited", retryAfterSeconds: 30 } as const,
      "Try again",
    ],
  ])(
    "GivenMapIsRemembered_WhenTheList %s_ThenTheListShowsSayingSo",
    async (_case, result, says) => {
      stored.set(VIEW_STORAGE_KEY, "map");
      await open(
        areas,
        <AreasView result={result} fetchedAt="2026-12-30T16:05:00Z" map={<p>the map</p>} />,
      );
      expect(shows()).toBe("list");
      expect(container.textContent).toContain(says);
      expect(stored.get(VIEW_STORAGE_KEY)).toBe("map");
      await press(button("Map"));
      expect(shows()).toBe("map");
    },
  );

  it("GivenMapIsRemembered_WhenADeleteNoticeWaits_ThenTheListShowsIt", async () => {
    stored.set(VIEW_STORAGE_KEY, "map");
    const left = JSON.stringify({ text: "Deleted Alta.", at: Date.now() });
    const tab = new Map([["medi:areas-notice", left]]);
    vi.stubGlobal("sessionStorage", {
      getItem: (key: string) => tab.get(key) ?? null,
      setItem: (key: string, value: string) => void tab.set(key, value),
      removeItem: (key: string) => void tab.delete(key),
    });
    await open();
    expect(shows()).toBe("list");
    expect(container.textContent).toContain("Deleted Alta.");
    expect(stored.get(VIEW_STORAGE_KEY)).toBe("map");
  });

  it("GivenAPlacesCardIsOpen_WhenShowOnMapIsPressed_ThenTheAreasCardShows", async () => {
    await press(button("Map"));
    await act(async () => showOnScreen());
    await act(async () => base.onPick(MESA));
    expect(cards()).toEqual(["Selected place"]);
    await press(button("List"));
    await press(inRow("Rogers Pass", "button"));
    expect(cards()).toEqual(["Marked area"]);
  });

  it("GivenAPhonesWidth_WhenStyled_ThenNothingPositionsTheAreaCellOfAStackedRow", () => {
    // The stacked row is what the danger band runs down: its area cell has to stay unpositioned.
    const css = readFileSync(new URL("./areas-phone.css", import.meta.url), "utf8");
    const rules = [...css.replace(/\/\*[\s\S]*?\*\//g, "").matchAll(/([^{}]+)\{([^{}]*)\}/g)];
    const onTheCell = rules.filter(([, selectors]) =>
      selectors!.split(",").some((selector) => selector.trim().endsWith(".col-area")),
    );
    expect(onTheCell.filter(([, , body]) => body!.includes("position:"))).toEqual([]);
    const globals = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(globals).toMatch(/\.areas-table th\.col-area \{\s*position: static;/);
  });

  it("GivenAPhonesWidth_WhenStyled_ThenOneViewIsHiddenAndTheMapFitsTheScreen", () => {
    const css = readFileSync(new URL("./areas-phone.css", import.meta.url), "utf8");
    const [wide, phone] = css.split(`@media ${PHONE_QUERY} {`);
    expect(wide).toMatch(/\.areas-view-switch,[^{]*\{\s*display: none;/);
    expect(phone).toMatch(
      /\[data-view="list"\] \.areas-map-column:not\(:has\(dialog\[open\]\)\),\s*\.areas-views\[data-view="map"\] \.areas-list \{\s*display: none;/,
    );
    expect(phone).toMatch(/\.map-frame-loading \{\s*height: min\(\s*320px,\s*calc\(100dvh - /);
  });
});
