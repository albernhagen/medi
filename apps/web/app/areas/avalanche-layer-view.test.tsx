import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { toAvalancheMap } from "../../lib/medi-api-client";
import { formatTime } from "../forecast/time-text";
import { AreasMap } from "./areas-map-view";
import {
  LAYER_UNAVAILABLE,
  NEEDS_BASE_MAP,
  NONE_REPORTED,
  TOO_WIDE,
  type AreaInView,
} from "./avalanche-layer";
import type { AvalancheMarks } from "./avalanche-layer-style";
import { STILL_MS } from "./avalanche-layer-view";
import { avalanche, groupedBody, mapBody, MAP_SOURCES } from "./avalanche-sample";
import { mountOnFakeDom, type FakeNode, type FakePage } from "./fake-dom";

// The Avalanches layer on the real Areas map (MEDI-695), mounted on the stand-in for the DOM in
// fake-dom.ts. The base map is a recorder, whose own test is base-map-drawing.test.ts.

const base = vi.hoisted(() => ({
  drawn: [] as unknown[],
  on: {} as {
    onAvalanche: (id: string) => void;
    onArea: (area: unknown) => void;
    onPick: (point: { latitude: number; longitude: number }) => void;
    bounds?: unknown;
  },
  onState: (() => {}) as (state: "ready" | "failed") => void,
}));
vi.mock("./base-map", () => ({
  keepBaseMap: ({ onState }: { onState: typeof base.onState }) => {
    base.onState = onState;
    return {
      attach: (_container: unknown, on: typeof base.on) => (base.on = on),
      setAreas: () => {},
      setSnow: () => {},
      setPicked: () => {},
      setAvalanches: (marks: unknown) => base.drawn.push(marks),
      centre: () => {},
      zoom: () => false,
      detach: () => {},
    };
  },
}));

const AREA: AreaInView = { west: -109, south: 37, east: -102, north: 41, widthPx: 420 };
const MESA = { latitude: 39.05, longitude: -108.06 };

type Call = {
  query: URLSearchParams;
  signal: AbortSignal;
  answer: (body: unknown) => Promise<void>;
};
let calls: Call[] = [];
let page: FakePage;

const text = () => page.container.textContent;
/** "… reports read Thu, Dec 31, 10:50 AM MST", in this browser's time zone. */
const lastRead = (i: number) => {
  const { name, collectedAt } = MAP_SOURCES[i]!;
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  return `${name} reports read ${formatTime(collectedAt, zone)}`;
};
const byTag = (tag: string, test: (node: FakeNode) => boolean = () => true) =>
  page.container.all((n) => n.nodeName === tag && test(n));
const button = (name: string) => byTag("button", (n) => n.textContent.startsWith(name))[0]!;
const select = (label: string) =>
  byTag("select", (n) => n.attributes.get("aria-label") === label)[0] ??
  byTag("label", (n) => n.textContent.startsWith(label))[0]!.all(
    (n) => n.nodeName === "select",
  )[0]!;
const choose = (label: string, value: string) => {
  const field = select(label);
  for (const option of field.options) {
    (option as unknown as { selected: boolean }).selected =
      option.attributes.get("value") === value;
  }
  return page.send("change", Object.assign(field, { value }));
};
const toggle = async () => {
  const box = byTag("input")[0]! as FakeNode & { checked: boolean };
  await page.press(Object.assign(box, { checked: !box.checked }));
};
const wait = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
const moves = () => act(async () => base.on.onArea(null));
const stops = async (area: AreaInView | null = AREA) => {
  await act(async () => base.on.onArea(area));
  await wait(STILL_MS);
};
const marks = () => base.drawn.at(-1) as AvalancheMarks | null;
const found = (body: unknown) => ({ ok: true, map: toAvalancheMap(body) });
const last = () => calls.at(-1)!;

async function open(around?: typeof MESA) {
  await act(async () =>
    page.root.render(
      <AreasMap
        pins={[{ id: "a1", name: "Mesa Lakes", ...MESA }]}
        zones={{ ok: false }}
        around={around}
        lookup={async () => ({ ok: false, failure: "unavailable" })}
        save={async (state) => state}
      />,
    ),
  );
}
/** The layer on, the map still and this answer in. */
async function openWith(body: unknown) {
  await open();
  await toggle();
  await stops();
  await last().answer(found(body));
}

beforeEach(async () => {
  page = await mountOnFakeDom();
  vi.useFakeTimers({ now: new Date("2026-12-31T20:00:00Z") });
  calls = [];
  base.drawn = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string, init: RequestInit) => {
      const signal = init.signal!;
      return new Promise((resolve, reject) => {
        signal.addEventListener("abort", () => reject(new DOMException("a", "AbortError")));
        calls.push({
          query: new URL(url, "http://medi").searchParams,
          signal,
          answer: (body) =>
            act(async () => {
              resolve(new Response(JSON.stringify(body)));
              await vi.advanceTimersByTimeAsync(0);
            }),
        });
      });
    }),
  );
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("when the layer asks", () => {
  it("GivenTheMapOpens_ThenTheLayerIsOff_AndMovingTheMapAsksForNothing", async () => {
    await open();
    await stops();
    await moves();
    await stops({ ...AREA, west: -110 });
    expect(calls).toEqual([]);
    expect(text()).toContain("Avalanches");
    expect(text()).not.toContain("Natural");
    expect(marks()).toBeNull();
  });

  it("GivenItIsTurnedOn_ThenItAsksOnceForTheViewAndTheLast7Days", async () => {
    await open();
    await stops();
    await toggle();
    expect(calls).toHaveLength(1);
    expect(Object.fromEntries(last().query)).toEqual({
      west: "-109",
      south: "37",
      east: "-102",
      north: "41",
      from: "2026-12-24",
      to: "2026-12-31",
    });
    expect(text()).toContain("Loading avalanches.");
  });

  it("GivenTheMapKeepsMoving_ThenItAsksOnlyOnceItHasStoodStill", async () => {
    await open();
    await toggle();
    for (const west of [-110, -111, -112]) {
      await moves();
      await act(async () => base.on.onArea({ ...AREA, west }));
      await wait(STILL_MS - 1);
    }
    expect(calls).toEqual([]);
    await wait(1);
    expect(calls.map(({ query }) => query.get("west"))).toEqual(["-112"]);
  });

  it("GivenAnotherRequestTakesItsPlace_ThenTheFirstIsCancelledAndNeverShown", async () => {
    await open();
    await toggle();
    await stops();
    const first = last();
    await choose("Time range", "30");
    expect(first.signal.aborted).toBe(true);
    await first.answer(found(mapBody()));
    expect(marks()).toBeNull();
    await last().answer(found(mapBody([avalanche({ id: "second.1" })])));
    expect(marks()!.avalanches.map((a) => a.id)).toEqual(["second.1"]);
    expect(calls).toHaveLength(2);

    await moves();
    await stops({ ...AREA, west: -110 });
    const third = last();
    await moves();
    expect(third.signal.aborted).toBe(true);
  });

  it("GivenTheMapStopsWhereItWas_ThenItDoesNotAskAgain", async () => {
    await openWith(mapBody());
    await moves();
    expect(marks()!.avalanches).toHaveLength(1);
    await stops();
    expect(calls).toHaveLength(1);
    expect(text()).toContain("1 avalanche reported in this view");
  });

  it("GivenItIsTurnedOff_ThenTheDotsGoAndNothingMoreIsAsked", async () => {
    await openWith(mapBody());
    await toggle();
    expect(marks()).toBeNull();
    await moves();
    await stops({ ...AREA, west: -110 });
    expect(calls).toHaveLength(1);
    expect(text()).not.toContain("reported in this view");
  });

  it("GivenAViewTooLargeForOneRequest_ThenItSaysToZoomIn", async () => {
    await open();
    await toggle();
    await stops({ ...AREA, west: -179, east: -20 });
    expect(calls).toEqual([]);
    expect(text()).toContain(TOO_WIDE);
  });

  it("GivenAnAddressWithAPoint_ThenTheMapOpensThereWithTheLayerOn", async () => {
    await open(MESA);
    await stops();
    expect(calls).toHaveLength(1);
    const [[west, south], [east, north]] = base.on.bounds as [[number, number], [number, number]];
    expect((west + east) / 2).toBeCloseTo(MESA.longitude, 3);
    expect(south).toBeLessThan(MESA.latitude);
    expect(north).toBeGreaterThan(MESA.latitude);
  });
});

describe("what the layer shows", () => {
  it("GivenAvalanches_ThenTheDotsTheKeyThePatternAndTheCredits", async () => {
    await openWith(
      mapBody([avalanche(), avalanche({ id: "r2.1", trigger: "natural", latitude: 39.5 })]),
    );
    expect(marks()).toMatchObject({ circles: [], chosen: null });
    expect(marks()!.avalanches.map((a) => a.id)).toEqual(["r1.1", "r2.1"]);
    for (const words of ["Natural", "Person", "Explosives", "Other or not reported", "Size 3"]) {
      expect(text()).toContain(words);
    }
    expect(text()).toContain("2 avalanches reported in this view in the last 7 days.");
    expect(text()).toContain("Near treeline: north 2.");
    expect(text()).toContain("Pattern of these 2 avalanches");
    expect(text()).toContain("December2");
    for (const { name, url } of MAP_SOURCES) {
      expect(byTag("a", (n) => n.textContent === name)[0]!.attributes.get("href")).toBe(url);
    }
  });

  it("GivenARangeOrAFilterChanges_ThenTheDotsAndThePatternChangeTogether", async () => {
    await openWith(mapBody());
    await choose("Time range", "2019");
    expect(last().query.get("from")).toBe("2019-10-01");
    expect(last().query.get("to")).toBe("2020-09-30");
    // The old dots stay with the old pattern until the new answer is in.
    expect(text()).toContain("Loading avalanches.");
    expect(text()).toContain("December1");
    expect(marks()!.avalanches).toHaveLength(1);
    const three = [1, 2, 3].map((n) => avalanche({ id: `r${n}.1` }));
    await last().answer(found(mapBody(three)));
    expect(marks()!.avalanches).toHaveLength(3);
    expect(text()).toContain("3 avalanches reported in this view in the 2019–20 season.");
    expect(text()).toContain("December3");

    for (const [label, name, value] of [
      ["Smallest size", "size", "2"],
      ["Trigger", "trigger", "person"],
      ["Aspect", "aspect", "NE"],
      ["Elevation", "elevation", "nearTreeline"],
      ["Month", "month", "12"],
    ] as const) {
      await choose(label, value);
      expect(last().query.get(name)).toBe(value);
    }
    expect(text()).toContain("Filters (5)");
    await last().answer(found(mapBody([avalanche()])));
    await page.press(button("Clear"));
    expect([...last().query.keys()]).toEqual(["west", "south", "east", "north", "from", "to"]);
  });

  it("GivenAGroupedAnswer_ThenCircles_AndZoomingInAsksAgain", async () => {
    await openWith(groupedBody());
    expect(marks()!.avalanches).toEqual([]);
    expect(marks()!.circles.map((c) => c.count)).toEqual([1204, 32]);
    expect(text()).toContain("1,236 avalanches reported in this view");
    expect(text()).toContain("Zoom in, or press a circle");
    expect(text()).not.toContain("List of these avalanches");
    await moves();
    await stops({ ...AREA, west: -107, east: -105 });
    expect(calls).toHaveLength(2);
    await last().answer(found(mapBody()));
    expect(marks()).toMatchObject({ circles: [], avalanches: [{ id: "r1.1" }] });
  });

  it("GivenNoneReported_ThenItSaysWhatThatMeans", async () => {
    await openWith(mapBody([]));
    expect(text()).toContain(NONE_REPORTED);
    expect(text()).not.toContain("By month");
  });

  it("GivenNoSourceWasEverRead_ThenItFailed_AndAStaleOneSaysSo", async () => {
    const failed = MAP_SOURCES.map((s) => ({ ...s, status: "failed" }));
    await openWith(mapBody([], { sources: failed }));
    expect(text()).toContain(LAYER_UNAVAILABLE);
    expect(text()).not.toContain(NONE_REPORTED);
    await page.press(button("Try again"));
    await last().answer(
      found(mapBody([avalanche()], { sources: [{ ...MAP_SOURCES[0], status: "stale" }] })),
    );
    expect(text()).toContain(`Some reports may be missing. ${lastRead(0)}`);
  });

  it("GivenSourcesReadToday_ThenItSaysWhenEachWas", async () => {
    await openWith(mapBody());
    expect(text()).toContain(lastRead(0));
    expect(text()).toContain(lastRead(1));
    expect(text()).not.toContain("may be missing");
  });

  it("GivenAFailureOrTheLimit_ThenItSaysSoWithNoDots_AndTriesAgainOnAPress", async () => {
    await openWith(mapBody());
    await choose("Time range", "all");
    await last().answer({ ok: false });
    expect(text()).toContain(LAYER_UNAVAILABLE);
    expect(marks()).toBeNull();
    expect(calls).toHaveLength(2);
    await page.press(button("Try again"));
    await last().answer({ ok: false, failure: "rate_limited", retryAfterSeconds: 40 });
    expect(text()).toContain("Try again in 40 seconds");
    expect(calls).toHaveLength(3);
  });

  it("GivenTheBackgroundMapCannotLoad_ThenTheLayerSaysItNeedsIt", async () => {
    await open(MESA);
    await act(async () => base.onState("failed"));
    expect(text()).toContain(NEEDS_BASE_MAP);
    expect(calls).toEqual([]);
  });
});

describe("the detail card and the filters' sheet", () => {
  const card = () =>
    byTag("section", (n) => n.attributes.get("aria-label") === "Selected avalanche")[0];
  const sheetOpen = () =>
    byTag("section", (n) => n.attributes.has("data-open"))[0]!.attributes.get("data-open");
  const tap = (id: string) => act(async () => base.on.onAvalanche(id));

  it("GivenADotIsPressed_ThenItsCardHasTheFactsTheTextAsTextAndTheOriginalReport", async () => {
    const words = "<b>Loud</b> crack\nTwo of us";
    await openWith(mapBody([avalanche({ text: words })]));
    await tap("r1.1");
    expect(marks()!.chosen).toBe("r1.1");
    for (const fact of [
      "Avalanche on Thu, Dec 24, 2026",
      "Size2.5 of 5",
      "TriggerPerson",
      "AspectNorth, northeast",
      "ElevationNear treeline",
      "ProblemStorm slab",
      "Location as reported39.120, -106.340",
      words,
    ]) {
      expect(card()!.textContent).toContain(fact);
    }
    expect(card()!.all((n) => n.nodeName === "b")).toEqual([]);
    const [link] = card()!.all((n) => n.nodeName === "a");
    expect(link!.textContent).toBe("Original report");
    expect(link!.attributes.get("href")).toBe("https://avalanche.state.co.us/invented/1");
    await page.press(card()!.all((n) => n.textContent === "Close")[0]!);
    expect(card()).toBeUndefined();
    expect(marks()!.chosen).toBeNull();
  });

  it("GivenAReportWithNoAddressOfItsOwn_ThenTheLinkSaysSo", async () => {
    const { id: source, url } = MAP_SOURCES[0]!;
    await openWith(mapBody([avalanche({ source, url })]));
    await tap("r1.1");
    expect(card()!.textContent).toContain("Source's reports page");
  });

  it("GivenTwoAvalanchesAtOnePoint_ThenTheCardStepsThroughThem", async () => {
    await openWith(mapBody([avalanche(), avalanche({ id: "r1.2", size: 4 })]));
    await tap("r1.1");
    await page.press(button("Next here (1 of 2)"));
    expect(card()!.textContent).toContain("4 of 5");
    await page.press(button("Next here (2 of 2)"));
    expect(card()!.textContent).toContain("2.5 of 5");
  });

  it("GivenTheSheetIsOpen_WhenADotIsPressed_ThenTheCardTakesItsPlace_AndClosingBringsItBack", async () => {
    await openWith(mapBody());
    expect(sheetOpen()).toBe("false");
    await page.press(button("Filters"));
    expect(sheetOpen()).toBe("true");
    await tap("r1.1");
    expect(sheetOpen()).toBe("false");
    expect(card()).toBeDefined();
    await page.press(card()!.all((n) => n.textContent === "Close")[0]!);
    expect(sheetOpen()).toBe("true");
  });

  it("GivenACardIsOpen_WhenAnotherPlaceIsPressedOrEscape_ThenOnlyOneCardShowsOrNone", async () => {
    await openWith(mapBody());
    await tap("r1.1");
    await act(async () => base.on.onPick({ latitude: 38, longitude: -105 }));
    expect(card()).toBeUndefined();
    expect(
      byTag("section", (n) => n.attributes.get("aria-label") === "Selected place"),
    ).toHaveLength(1);
    await tap("r1.1");
    expect(byTag("section", (n) => n.attributes.get("aria-label") === "Selected place")).toEqual(
      [],
    );
    await page.send("keydown", card()!, { key: "Escape" });
    expect(card()).toBeUndefined();
  });

  it("GivenACardsAvalancheLeavesTheAnswer_WhenItComesBack_ThenNoCardOpensByItself", async () => {
    await openWith(mapBody());
    await tap("r1.1");
    await moves();
    await stops({ ...AREA, west: -110 });
    await last().answer(found(mapBody([])));
    expect(card()).toBeUndefined();
    await moves();
    await stops({ ...AREA, west: -111 });
    await last().answer(found(mapBody()));
    expect(card()).toBeUndefined();
    expect(marks()!.chosen).toBeNull();
  });

  it("GivenAPlaceCard_WhenAvalanchesIsToggled_ThenTheCardStaysAndIsNotMadeAgain", async () => {
    await open();
    await act(async () => base.on.onPick({ latitude: 38, longitude: -105 }));
    const place = () =>
      byTag("section", (n) => n.attributes.get("aria-label") === "Selected place")[0];
    const before = place();
    expect(before).toBeDefined();
    await toggle();
    expect(place()).toBe(before);
    await toggle();
    expect(place()).toBe(before);
  });

  it("GivenTheFiltersSheet_WhenEscapeIsPressed_ThenItClosesAndTheFiltersButtonHasTheFocus", async () => {
    await openWith(mapBody());
    await page.press(button("Filters"));
    await page.send("keydown", byTag("h3", (n) => n.textContent === "Filter avalanches")[0]!, {
      key: "Escape",
    });
    expect(sheetOpen()).toBe("false");
    expect((document as unknown as { activeElement: FakeNode }).activeElement).toBe(
      button("Filters"),
    );
  });

  it("GivenTheList_WhenOneIsPressed_ThenItsCardOpensWithTheFocus_AndCloseOrEscapeGivesItBack", async () => {
    await openWith(mapBody());
    const row = button("Thu, Dec 24, 2026 Size 2.5, triggered by a person");
    row.focus();
    await page.press(row);
    const focused = () => (document as unknown as { activeElement: FakeNode }).activeElement;
    expect(focused()).toBe(card());
    await page.press(card()!.all((n) => n.textContent === "Close")[0]!);
    expect(focused()).toBe(row);
    await page.press(row);
    await page.send("keydown", card()!, { key: "Escape" });
    expect(card()).toBeUndefined();
    expect(focused()).toBe(row);
  });
});
