// Pinning a time on the hourly charts (MEDI-622), run on the stand-in for the DOM in fake-dom.ts,
// and where the charts' edge labels sit as the time moves.
import { readFileSync } from "node:fs";
import { act, type ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AddPlaceSheet } from "../areas/add-place-sheet";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import { ZoneMap } from "../areas/zone-map";
import { SnowField } from "./charts";
import { CHART_IDS } from "./hour-by-hour";
import { sampleForecast } from "./sample";
import { SnowTypeWord } from "./snow-type-word";
import { StakeLinkProvider } from "./stake-link";
import { CARD_WIDTH, edgeRoom, hourWords, xAt } from "./stake";
import { buildForecastView } from "./view";

vi.mock("../areas/actions", () => ({
  sharedPlacesAction: async () => ({ ok: true, places: [] }),
  officialNearAction: vi.fn(),
  lookupPlaceAction: async () => ({ ok: false, failure: "unavailable" }),
  addPlaceAction: vi.fn(),
}));
// The plain map stays: the base map never loads here.
vi.mock("../areas/base-map", () => ({
  keepBaseMap: () => ({
    attach: () => {},
    setAreas: () => {},
    setSnow: () => {},
    setPicked: () => {},
    setAvalanches: () => {},
    centre: () => {},
    zoom: () => false,
    detach: () => {},
  }),
}));

const view = buildForecastView(sampleForecast(), new Date("2026-02-20T00:30:00Z"));
const { hourly } = view;
const HOURS = 72;
const WIDTH = 936;
/** Where the chart starts on the page. */
const LEFT = 100;

let page = {} as FakePage;
/** `beside` is another part of the page, next to the charts. */
type Show = {
  phone?: boolean;
  elevation?: number;
  from?: number;
  day?: string | null;
  beside?: ReactNode;
};
const show = ({ phone = false, elevation = 11122, from = 0, day = null, beside }: Show = {}) =>
  act(async () => {
    const cut = <T,>(values: T[]) => values.slice(from);
    const shown = {
      ...Object.fromEntries(
        Object.entries(hourly).map(([key, v]) => [key, key === "models" ? v : cut(v)]),
      ),
      models: hourly.models.map((m) => ({
        ...m,
        hours: cut(m.hours),
        snowTotal: cut(m.snowTotal),
      })),
    } as typeof hourly;
    page.root.render(
      <StakeLinkProvider initialDate={null}>
        <SnowField
          hourly={shown}
          days={view.fieldDays.slice(from / 24)}
          start={20}
          startDay={day}
          startDays={3}
          startAsPhone={phone}
          elevation={elevation}
        />
        {beside}
      </StakeLinkProvider>,
    );
  });

const withClass = (name: string) =>
  page.container.all((n) => (n.attributes.get("class") ?? "").split(" ").includes(name));
const plot = (width = WIDTH) =>
  Object.assign(withClass("interactive")[2]!, {
    getBoundingClientRect: () => ({ left: LEFT, width }),
  });
const pointer = (type: string, x: number, fields: object = {}) =>
  page.send(type, plot(), {
    clientX: LEFT + x,
    clientY: 10,
    pointerType: "mouse",
    pointerId: 1,
    button: 0,
    ...fields,
  });
const X = (hour: number) => xAt(hour, WIDTH, HOURS);
const hover = (hour: number) => pointer("pointermove", X(hour), { button: -1 });
const click = async (x: number, fields: object = {}) => {
  await pointer("pointerdown", x, fields);
  await pointer("pointerup", x, fields);
};
const touch = { pointerType: "touch" };
const slider = () => withClass("stake-slider")[0]!;
const key = (target: FakeNode, name: string, fields: object = {}) =>
  page.send("keydown", target, { key: name, ...fields });
/** The time shown, in the slider's words. */
const shown = () => slider().attributes.get("aria-valuetext");
const at = (hour: number) => hourWords(hourly.times[hour]!);
const isPinned = () => {
  const label = withClass("stake-pin")[0]!.attributes.get("class") === "stake-pin";
  // The label, every chart's line and the words for screen readers always agree.
  const lines = withClass("stake-line");
  expect(lines.length).toBeGreaterThanOrEqual(7);
  for (const line of lines) {
    expect(line.attributes.get("class")).toBe(label ? "stake-line pinned" : "stake-line");
  }
  expect(page.container.textContent.includes("Time pinned")).toBe(label);
  return label;
};
const release = () => withClass("stake-pin")[0]!.all((n) => n.nodeName === "button")[0]!;

beforeEach(async () => {
  page = await mountOnFakeDom();
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

describe("pinning a time with a mouse", () => {
  it("GivenNoPin_WhenTheMouseMoves_ThenTheTimeFollowsAndNothingIsPinned", async () => {
    await show();
    await hover(30);
    expect(shown()).toBe(at(30));
    expect(isPinned()).toBe(false);
  });

  it("GivenAClick_WhenTheMouseMovesOrPressesAway_ThenEveryReadingStaysAtThatTime", async () => {
    await show();
    await click(X(30));
    expect(isPinned()).toBe(true);
    const before = page.container.textContent;
    await hover(50);
    await pointer("pointerdown", X(10));
    await pointer("pointermove", X(60));
    await pointer("pointerup", X(60));
    await click(X(60), { button: 2 });
    expect(shown()).toBe(at(30));
    expect(page.container.textContent).toBe(before);
    expect(isPinned()).toBe(true);
  });

  it("GivenAPin_WhenAnotherTimeIsClicked_ThenThePinMovesThere", async () => {
    await show();
    await click(X(30));
    await click(X(50));
    expect(shown()).toBe(at(50));
    expect(isPinned()).toBe(true);
  });

  it("GivenAPin_WhenItsMarkerIsClicked_ThenTheTimeFollowsTheMouseAgain", async () => {
    await show();
    await click(X(30));
    await click(X(30) + 3);
    expect(isPinned()).toBe(false);
    expect(shown()).toBe(at(30));
    await hover(40);
    expect(shown()).toBe(at(40));
  });

  it("GivenAPin_WhenEscapeIsPressedAnywhere_ThenTheTimeFollowsTheMouseAgain", async () => {
    await show();
    await click(X(30));
    await key(page.container, "Escape");
    expect(isPinned()).toBe(false);
    await hover(40);
    expect(shown()).toBe(at(40));
  });

  it("GivenAnOpenAboutCard_WhenEscapeClosesIt_ThenThePinStaysUntilTheNextEscape", async () => {
    await show();
    await click(X(30));
    const about = withClass("key-about")[0]!;
    await page.press(about);
    expect(withClass("model-card")).toHaveLength(1);
    await key(about, "Escape");
    expect(withClass("model-card")).toHaveLength(0);
    expect(isPinned()).toBe(true);
    await key(about, "Escape");
    expect(isPinned()).toBe(false);
  });

  it("GivenAnOpenSnowTypeLine_WhenEscapeClosesIt_ThenThePinStaysUntilTheNextEscape", async () => {
    await show({ beside: <SnowTypeWord type={{ word: "Average", line: "14 to 1" }} /> });
    await click(X(30));
    const word = withClass("snow-type-word")[0]!;
    await page.press(word);
    expect(withClass("snow-type-line")).toHaveLength(1);
    await key(word, "Escape");
    expect(withClass("snow-type-line")).toHaveLength(0);
    expect(isPinned()).toBe(true);
    await key(word, "Escape");
    expect(isPinned()).toBe(false);
  });

  describe("with a place's card open on the map", () => {
    const failed = { ok: false, failure: "unavailable" } as const;
    const card = () => withClass("map-card");
    const button = (name: string) =>
      card()[0]!.all((n) => n.nodeName === "button" && n.textContent === name)[0]!;
    const named = (name: string) =>
      page.container.all((n) => n.attributes.get("aria-label") === name)[0]!;
    /** Pins a time, then opens the card for the plain map's centre. */
    const openCard = async () => {
      await show({
        beside: (
          <ZoneMap
            id="near"
            heading={<h2 id="near-heading">Nearby</h2>}
            shows="places nearby"
            help="Help"
            pins={[]}
            zones={{ ok: false }}
            onPin={() => {}}
            lookup={async () => failed}
            save={async (state) => state}
          />
        ),
      });
      await click(X(30));
      await key(named("Map of places nearby"), "Enter");
      expect(card()).toHaveLength(1);
    };

    it.each([
      ["the plain map", () => named("Map of places nearby")],
      ["the base map", () => named("Map of places nearby, with towns, roads and terrain")],
      ["the card's Close button", () => button("Close")],
    ])(
      "GivenTheFocusOn_%s_WhenEscapeClosesTheCard_ThenThePinStaysUntilTheNextEscape",
      async (_, target) => {
        await openCard();
        await key(target(), "Escape");
        expect(card()).toHaveLength(0);
        expect(isPinned()).toBe(true);
        await key(named("Map of places nearby"), "Escape");
        expect(isPinned()).toBe(false);
      },
    );

    it("GivenItsSaveSheetIsOpen_WhenEscapeIsPressedInIt_ThenTheCardAndThePinStayAndTheKeyIsTheBrowsers", async () => {
      await openCard();
      await page.submit(card()[0]!.all((n) => n.nodeName === "form")[0]!);
      const sheet = card()[0]!.all((n) => n.nodeName === "dialog")[0]!;
      const stopped: boolean[] = [];
      window.addEventListener("keydown", (e) => stopped.push(e.defaultPrevented));
      await key(sheet, "Escape");
      expect(stopped).toEqual([false]);
      expect(card()).toHaveLength(1);
      expect(isPinned()).toBe(true);
    });
  });

  it("GivenTheOpenSaveSheet_WhenEscapeIsPressed_ThenThePinStaysAndTheBrowserMayCloseIt", async () => {
    const fields = { name: "Grand Mesa", latitude: "39.2", longitude: "-107.6" };
    await show();
    await click(X(30));
    await show({ beside: <AddPlaceSheet fields={fields} picked={false} onClose={() => {}} /> });
    const stopped: boolean[] = [];
    window.addEventListener("keydown", (e) => stopped.push(e.defaultPrevented));
    const sheet = page.container.all((n) => n.nodeName === "dialog")[0]!;
    // The key lands on the page itself when nothing in the sheet has the focus.
    for (const target of [sheet, page.container]) {
      await key(target, "Escape");
      expect(isPinned()).toBe(true);
    }
    // A stopped key would keep the browser from closing the sheet.
    expect(stopped).toEqual([false, false]);
    await show();
    await key(page.container, "Escape");
    expect(isPinned()).toBe(false);
  });
});

describe("the Release button", () => {
  const active = () => (document as unknown as { activeElement: unknown }).activeElement;

  it("GivenThePin_WhenPressedWithTheKeyboardOnIt_ThenThePinGoesAndTheFocusIsOnTheSlider", async () => {
    await show();
    await click(X(30));
    release().focus();
    await page.press(release());
    expect(isPinned()).toBe(false);
    expect(active()).toBe(slider());
  });

  it("GivenTheFocusElsewhere_WhenThePinGoes_ThenTheFocusStays", async () => {
    await show();
    await click(X(30));
    const about = withClass("key-about")[0]!;
    about.focus();
    await key(page.container, "Escape");
    expect(isPinned()).toBe(false);
    expect(active()).toBe(about);
  });

  it("GivenPinnedOrNot_WhenDrawn_ThenItsRoomIsAlwaysThereAndIsATouchTargetTall", async () => {
    await show();
    const block = () => withClass("stake-when")[0]!.all((n) => n.nodeType === 1);
    const names = () => block().map((n) => n.nodeName);
    const free = names();
    expect(release().textContent).toBe("Release");
    await click(X(30));
    expect(names()).toEqual(free);
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    expect(css).toMatch(/\.stake-pin\.off \{\s*visibility: hidden;\s*\}/);
    expect(css).toMatch(/\.stake-pin button \{\s*min-height: 44px;/);
    expect(css).toMatch(/\.stake-line \{[^}]*stroke-dasharray: 6 4;/);
    expect(css).toMatch(/\.stake-line\.pinned \{\s*stroke-dasharray: none;/);
  });
});

describe("pinning a time with a finger", () => {
  it("GivenATap_WhenThePageIsScrolled_ThenThePinnedTimeStays", async () => {
    await show({ phone: true });
    await click(X(30), touch);
    expect(isPinned()).toBe(true);
    await pointer("pointerdown", X(50), touch);
    await pointer("pointermove", X(50) + 2, { ...touch, clientY: 60 });
    await pointer("pointercancel", X(50) + 2, { ...touch, clientY: 60 });
    expect(shown()).toBe(at(30));
    expect(isPinned()).toBe(true);
  });

  it("GivenASidewaysDrag_WhenPinnedOrNot_ThenItMovesTheTimeAndLeavesThePinAsItWas", async () => {
    await show({ phone: true });
    const drag = async (from: number, to: number) => {
      await pointer("pointerdown", X(from), touch);
      await pointer("pointermove", X(to), touch);
      await pointer("pointerup", X(to), touch);
    };
    await drag(10, 40);
    expect(shown()).toBe(at(40));
    expect(isPinned()).toBe(false);
    await click(X(30), touch);
    await drag(30, 45);
    expect(shown()).toBe(at(45));
    expect(isPinned()).toBe(true);
  });
});

describe("the slider, the day cards and what clears a pin", () => {
  const slide = (hour: number) =>
    page.send("input", Object.assign(slider(), { value: String(hour) }));

  it("GivenTheSlider_WhenEnterIsPressed_ThenItPinsAndReleasesAndArrowsMoveThePin", async () => {
    await show();
    await key(slider(), "Enter");
    expect(isPinned()).toBe(true);
    expect(shown()).toBe(at(20));
    await slide(21);
    expect(shown()).toBe(at(21));
    expect(isPinned()).toBe(true);
    // A held key repeats: it must not flicker.
    await key(slider(), "Enter", { repeat: true });
    expect(isPinned()).toBe(true);
    await key(slider(), "Enter");
    expect(isPinned()).toBe(false);
    expect(shown()).toBe(at(21));
  });

  // A slow test run outlasts the wait before the day is written, so the stand-in needs an address.
  it("GivenTheStakeRestsOnAnotherDay_WhenTheDaySettles_ThenItGoesInTheForecastsAddressOnly", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      const replaceState = vi.fn();
      vi.stubGlobal("history", { replaceState });
      await show();
      await click(X(30));
      act(() => void vi.advanceTimersByTime(1000));
      // The stand-in's own address is not a forecast's.
      expect(replaceState).not.toHaveBeenCalled();

      vi.stubGlobal("location", { pathname: "/forecast", search: "?view=weather", hash: "" });
      await click(X(60));
      act(() => void vi.advanceTimersByTime(1000));
      const day = hourly.times[60]!.slice(0, 10);
      expect(replaceState).toHaveBeenCalledExactlyOnceWith(
        null,
        "",
        `/forecast?view=charts&day=${day}`,
      );
    } finally {
      vi.useRealTimers();
    }
  });

  it("GivenAPin_WhenTheRangeOrTheElevationChanges_ThenItIsCleared", async () => {
    await show();
    await click(X(30));
    const seven = page.container.all(
      (n) => n.nodeName === "input" && (n as unknown as { value: string }).value === "7",
    )[0]!;
    await page.press(seven);
    expect(isPinned()).toBe(false);
    expect(shown()).toBe(at(30));
    await key(slider(), "Enter");
    expect(isPinned()).toBe(true);
    await show({ elevation: 9000 });
    expect(isPinned()).toBe(false);
    expect(shown()).toBe(at(30));
  });

  it("GivenAPin_WhenTheDataIsLoadedAgain_ThenItStaysWhileItsHourIsThere", async () => {
    await show();
    await click(X(30));
    await show({ from: 24 });
    expect(shown()).toBe(at(30));
    expect(isPinned()).toBe(true);
    await show({ from: 48 });
    expect(isPinned()).toBe(false);
  });
});

describe("when the stake is drawn (MEDI-819)", () => {
  /** globals.css fades every line, pole, dot and card out while this says hidden. */
  const drawn = () => withClass("field-hours")[0]!.attributes.get("data-stake") === "shown";
  // React reads a pointer that left from the "out" event, as the browser sends it.
  const leave = (fields: object = {}) =>
    page.send("pointerout", plot(), { pointerType: "mouse", relatedTarget: null, ...fields });
  const pressOn = async (target: FakeNode, fields: object) => {
    for (const type of ["pointerdown", "pointerup"]) await page.send(type, target, fields);
  };
  const reading = () => withClass("group-body")[0]!;
  const focusVisible = (node: FakeNode, visible: boolean) =>
    Object.assign(node, { matches: () => visible });

  it("GivenThePageLoads_ThenItIsHiddenAndEveryReadingAndTheSliderStillGiveTheHour", async () => {
    await show();
    expect(drawn()).toBe(false);
    expect(shown()).toBe(at(20));
    expect(withClass("stake-time")[0]!.textContent).toMatch(/\d (AM|PM)$/);
    expect(withClass("model-readings")[0]!.textContent).toMatch(/\d″/);
  });

  it("GivenADayInTheAddress_ThenItIsShownUntilTheMouseFirstLeavesAChart", async () => {
    await show({ day: hourly.times[20]!.slice(0, 10) });
    expect(drawn()).toBe(true);
    await hover(30);
    await leave();
    expect(drawn()).toBe(false);
  });

  it("GivenADayTheForecastNoLongerHas_ThenItIsHidden", async () => {
    await show({ day: "2020-01-01" });
    expect(drawn()).toBe(false);
  });

  it("GivenAMouse_WhenItLeavesAndComesBack_ThenItHidesAndShowsAndTheReadingsStay", async () => {
    await show();
    await hover(30);
    expect(drawn()).toBe(true);
    const before = page.container.textContent;
    await leave();
    expect(drawn()).toBe(false);
    expect(shown()).toBe(at(30));
    expect(page.container.textContent).toBe(before);
    await hover(40);
    expect(drawn()).toBe(true);
    expect(shown()).toBe(at(40));
  });

  it("GivenAPin_WhenTheMouseIsElsewhere_ThenItStaysUntilTheRelease", async () => {
    await show();
    await click(X(30));
    await leave();
    await pressOn(page.container, { pointerType: "mouse" });
    expect(drawn()).toBe(true);
    await page.press(release());
    expect(drawn()).toBe(false);
  });

  it("GivenAFinger_WhenItDragsAndLifts_ThenItStaysUntilATapOutsideTheCharts", async () => {
    await show({ phone: true });
    await pointer("pointerdown", X(10), touch);
    await pointer("pointermove", X(40), touch);
    await pointer("pointerup", X(40), touch);
    await leave(touch);
    expect(drawn()).toBe(true);
    // A press on the stake row or a chart's header is still on the charts.
    await pressOn(slider(), touch);
    await pressOn(withClass("group-toggle")[0]!, touch);
    expect(drawn()).toBe(true);
    // A finger that scrolls the page is no tap.
    await page.send("pointerdown", reading(), touch);
    await page.send("pointercancel", reading(), touch);
    expect(drawn()).toBe(true);
    await pressOn(reading(), touch);
    expect(drawn()).toBe(false);
    expect(shown()).toBe(at(40));
  });

  it("GivenATap_WhenReleasedOrTappedOutside_ThenItHidesAndThePinGoes", async () => {
    await show({ phone: true });
    for (const away of [() => page.press(release()), () => pressOn(reading(), touch)]) {
      await click(X(30), touch);
      expect([drawn(), isPinned()]).toEqual([true, true]);
      await away();
      expect([drawn(), isPinned()]).toEqual([false, false]);
      expect(shown()).toBe(at(30));
    }
  });

  it("GivenTheKeyboard_WhenItsFocusComesAndGoes_ThenItShowsAndHides", async () => {
    await show();
    const header = withClass("group-toggle")[0]!;
    // A mouse that presses a header focuses it too, and is reading something else.
    await page.send("focusin", focusVisible(header, false));
    expect(drawn()).toBe(false);
    for (const target of [slider(), header]) {
      await page.send("focusin", focusVisible(target, true));
      expect(drawn()).toBe(true);
      await page.send("focusout", target, { relatedTarget: header });
      expect(drawn()).toBe(true);
      await page.send("focusout", target, { relatedTarget: null });
      expect(drawn()).toBe(false);
    }
    await key(slider(), "Enter");
    await page.send("focusout", slider(), { relatedTarget: null });
    expect([drawn(), isPinned()]).toEqual([true, true]);
  });

  it("GivenTheSlider_WhenDragged_ThenItShowsUntilAPressElsewhere", async () => {
    await show();
    await page.send("input", Object.assign(slider(), { value: "25" }));
    expect(drawn()).toBe(true);
    await pressOn(page.container, { pointerType: "mouse" });
    expect(drawn()).toBe(false);
    expect(shown()).toBe(at(25));
  });

  it("GivenTheStyles_ThenEveryPartFadesIn150MsAndNotWithReducedMotion", () => {
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    for (const part of ["stake-line", "pole", "dot", "stake-card"]) {
      expect(css).toMatch(
        new RegExp(`\\.field-hours \\.${part},[^{}]*\\{\\s*transition:\\s*opacity 150ms`),
      );
      expect(css).toMatch(
        new RegExp(`\\.field-hours\\[data-stake="hidden"\\] \\.${part},[^{}]*\\{[^}]*opacity: 0;`),
      );
    }
    expect(css).toMatch(
      /@media \(prefers-reduced-motion: reduce\) \{\s*\* \{\s*transition: none !important;/,
    );
  });
});

// The charts at 360 and 1280 px screens.
describe.each([
  ["360 px", 328, true],
  ["1280 px", WIDTH, false],
])("the edge labels at %s", (_, width, phone) => {
  /** Each chart's part of the page at one hour, in order. */
  const charts = (hour: number) => {
    const html = renderToStaticMarkup(
      <SnowField
        hourly={hourly}
        days={view.fieldDays}
        start={hour}
        startDays={3}
        startAsPhone={phone}
        startWidth={width}
        startClosed={[]}
        elevation={view.elevation}
      />,
    );
    const parts = html.split('<div class="field-row chart-group').slice(1);
    expect(parts).toHaveLength(CHART_IDS.length);
    return parts.map((part) => part.slice(part.indexOf('<div class="plot')));
  };
  const labels = (chart: string) =>
    [...chart.matchAll(/<text class="(?:tick|solid-label)[^>]*>[^<]*<\/text>/g)].map((m) => m[0]);
  const hours = [0, 1, 8, 16, 24, 36, 48, 56, 64, 70, HOURS - 1];

  it("GivenTheTimeMovesAcrossTheRange_WhenDrawn_ThenNoLabelMovesAndEachIsOverTheStake", () => {
    const first = charts(0).map(labels);
    expect(first.flat().join()).toContain("Freezing, 32°F");
    expect(first.flat().join()).toMatch(/Every model has/);
    for (const chart of first) expect(chart.length).toBeGreaterThan(0);
    for (const hour of hours) {
      const now = charts(hour);
      expect(now.map(labels)).toEqual(first);
      for (const chart of now) {
        const label = chart.search(/<text class="(tick|solid-label)/);
        for (const mark of ['class="stake-line"', 'class="pole"', 'class="dot ']) {
          expect(chart.lastIndexOf(mark)).toBeLessThan(label);
        }
      }
    }
  });

  it("GivenAnyHour_WhenTheCardIsDrawn_ThenItIsClearOfTheLabelsAtBothEdges", () => {
    for (const hour of hours) {
      charts(hour).forEach((chart, i) => {
        const card = /class="stake-card"[^>]*style="(left|right):([\d.]+)px/.exec(chart);
        expect(card !== null).toBe(!phone);
        if (!card) return;
        const room = edgeRoom()[CHART_IDS[i]!];
        const near = card[1] === "left" ? room.left : room.right;
        const far = card[1] === "left" ? room.right : room.left;
        expect(Number(card[2])).toBeGreaterThanOrEqual(near);
        expect(Number(card[2]) + CARD_WIDTH).toBeLessThanOrEqual(width - far);
      });
    }
  });
});
