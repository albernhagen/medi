import { act, startTransition, Suspense, use, useEffect, useState, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { FakeNode, mountOnFakeDom, type FakePage } from "../areas/fake-dom";
import { AreaNav, LateDanger } from "./area-nav";
import type { AreaTab } from "./area-tabs";
import { ForecastScreen } from "./forecast-screen";
import { AREA_VIEWS, type AreaView } from "./page-sections";
import { SourcesDisclosure } from "./sources-disclosure";
import { DayStrip } from "./day-strip-view";
import { buildForecastView } from "./view";
import { sampleForecast } from "./sample";
import { ViewBody, ViewChange } from "./view-change";
import { ViewLink } from "./view-link";

// What the sub nav does in a browser (MEDI-706), on the stand-in for the DOM in fake-dom.ts: old
// links, the pin, and where a day on Overview leads. The rules have their own tests.

const router = vi.hoisted(() => ({ replace: vi.fn(), push: vi.fn() }));
vi.mock("next/navigation", () => ({
  useRouter: () => router,
  useSearchParams: () => new URLSearchParams(window.location.search),
}));
vi.mock("next/link", () => ({
  default: ({
    children,
    href,
    onNavigate,
    "aria-current": current,
  }: {
    children: ReactNode;
    href: string;
    onNavigate?: (event: { preventDefault: () => void }) => void;
    "aria-current"?: "page";
  }) => (
    <a href={href} onClick={onNavigate} aria-current={current}>
      {children}
    </a>
  ),
}));

const POINT = "?latitude=39.1&longitude=-107.6";
let page = {} as FakePage;
let observed: (() => void)[] = [];
/** Where things are on the stand-in's screen, in px from its top. */
let places = { mark: 300, row: null as { top: number; bottom: number } | null };
const scrollTo = vi.fn();

beforeEach(async () => {
  page = await mountOnFakeDom();
  observed = [];
  places = { mark: 300, row: null };
  router.replace.mockReset();
  router.push.mockReset();
  scrollTo.mockReset();
  vi.stubGlobal("getComputedStyle", () => ({ top: "0px" }));
  vi.stubGlobal("requestAnimationFrame", (run: () => void) => {
    run();
    return 0;
  });
  vi.stubGlobal("cancelAnimationFrame", () => {});
  vi.stubGlobal("scrollTo", scrollTo);
  vi.stubGlobal("scrollY", 0);
  vi.stubGlobal(
    "MutationObserver",
    class {
      constructor(run: () => void) {
        observed.push(run);
      }
      observe() {}
      disconnect() {
        observed = [];
      }
    },
  );
  Object.assign(FakeNode.prototype, {
    offsetHeight: 48,
    getBoundingClientRect(this: FakeNode) {
      return { top: places.mark, bottom: places.mark + 48, left: 0, width: 60 };
    },
  });
  const { document } = globalThis;
  Object.assign(document, {
    querySelector: (selector: string) =>
      selector === ".field-sticky" && places.row
        ? { getBoundingClientRect: () => places.row }
        : null,
  });
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllGlobals();
});

const at = (search: string, hash = "") =>
  vi.stubGlobal("location", { pathname: "/forecast", search, hash, protocol: "http:" });
const EVERY_TAB: AreaTab[] = AREA_VIEWS.map((view) => ({ view, has: true }));
const show = (
  current: AreaView,
  more: ReactNode = null,
  tabs = EVERY_TAB,
  danger?: Promise<ReactNode>,
) =>
  act(async () => {
    const draw = () =>
      page.root.render(
        <ViewChange current={current}>
          <AreaNav
            tabs={tabs}
            query="latitude=39.1"
            danger={danger && <LateDanger chip={danger} />}
            name="Mesa Lakes"
          />
          <ViewBody>{more}</ViewBody>
        </ViewChange>,
      );
    // Next.js puts a later page in place in a transition.
    if (page.container.childNodes.length > 0) startTransition(draw);
    else draw();
  });
/** Makes the next press wait for the server, as Next.js does in a transition. Returns its end. */
function slowPush(): () => Promise<void> {
  let end = () => {};
  const answer = new Promise<void>((resolve) => (end = resolve));
  router.push.mockImplementationOnce(() => startTransition(() => answer));
  return () => act(async () => end());
}
const nav = () => page.container.all((n) => n.nodeName === "nav")[0]!;

describe("an address that ends in a section", () => {
  it.each([
    // The daily email's two links, which sign-in also returns to.
    ["#avalanche", "avalanche"],
    ["#discussion", "discussion"],
    ["#video-summary", "tomer"],
    ["#season-snowpack", "snowpack"],
  ] as const)("Given%sAndNoView_ThenThePageMovesToItsViewAndScrollsToIt", async (hash, view) => {
    at(POINT, hash);
    await show("overview");
    expect(router.replace).toHaveBeenCalledExactlyOnceWith(
      `/forecast${POINT}&view=${view}${hash}`,
      { scroll: false },
    );
    // Next.js puts the new address and view in place; the section streams in after them.
    at(`${POINT}&view=${view}`, hash);
    await show(view);
    expect(page.scrolls).toEqual([]);
    await show(view, <section id={hash.slice(1)} />);
    act(() => observed[0]?.());
    expect(page.scrolls.map((s) => s.on)).toEqual([hash.slice(1)]);
    expect(router.replace).toHaveBeenCalledTimes(1);
  });

  it("GivenNoSection_ThenThePageStays", async () => {
    at(POINT);
    await show("overview");
    expect(router.replace).not.toHaveBeenCalled();
    expect(page.scrolls).toEqual([]);
  });

  it("GivenSources_ThenTheDisclosureOpens", async () => {
    at(POINT, "#sources");
    await show("overview", <SourcesDisclosure>Links</SourcesDisclosure>);
    expect(router.replace).not.toHaveBeenCalled();
    const details = page.container.all((n) => n.nodeName === "details")[0]!;
    expect(details.open).toBe(true);
  });
});

describe("the pinned bar", () => {
  it("GivenThePageScrolls_ThenItIsPinnedWithTheName_AndNotWhileTheStakeRowIs", async () => {
    at(`${POINT}&view=charts`);
    await show("charts");
    expect(nav().attributes.get("class")).toBe("area-nav");
    expect(nav().textContent).not.toContain("Mesa Lakes");

    places.mark = -50;
    await page.sendWindow("scroll");
    expect(nav().attributes.get("class")).toBe("area-nav pinned");
    expect(nav().textContent).toContain("Mesa Lakes");

    places.row = { top: 0, bottom: 120 };
    await page.sendWindow("scroll");
    expect(nav().attributes.get("class")).toBe("area-nav away");

    places.row = { top: -200, bottom: -80 };
    await page.sendWindow("scroll");
    expect(nav().attributes.get("class")).toBe("area-nav pinned");
  });

  it("GivenAViewIsChosenWhilePinned_ThenItShowsFromItsTop_AndOtherwiseThePageStays", async () => {
    at(`${POINT}&view=charts`);
    await show("charts");
    await page.press(tabNamed("Snowpack"));
    await show("snowpack");
    expect(scrollTo).not.toHaveBeenCalled();

    places.mark = -50;
    vi.stubGlobal("scrollY", 350);
    await page.sendWindow("scroll");
    const end = slowPush();
    await page.press(tabNamed("History"));
    // At once for the loading shapes, and again for the view, whose header may be another height.
    expect(scrollTo).toHaveBeenCalledExactlyOnceWith(0, 301);
    await show("history");
    await end();
    expect(scrollTo).toHaveBeenCalledTimes(2);
  });

  it("GivenTheReaderScrollsWhileTheViewLoads_ThenThePageStaysThere (MEDI-922)", async () => {
    at(`${POINT}&view=charts`);
    await show("charts");
    places.mark = -50;
    vi.stubGlobal("scrollY", 350);
    await page.sendWindow("scroll");
    const end = slowPush();
    await page.press(tabNamed("Snowpack"));
    expect(scrollTo).toHaveBeenCalledTimes(1);
    await page.sendWindow("wheel");
    await show("snowpack");
    await end();
    expect(scrollTo).toHaveBeenCalledTimes(1);
  });
});

const tabNamed = (name: string) =>
  page.container.all((n) => n.nodeName === "a" && n.textContent.startsWith(name))[0]!;

describe("a press on another tab (MEDI-922)", () => {
  const marked = () =>
    page.container
      .all((n) => n.attributes.get("aria-current") === "page")
      .map((n) => n.textContent);
  const shapes = () => page.container.all((n) => n.attributes.get("class") === "skeletons").length;
  const status = () =>
    page.container.all((n) => n.attributes.get("role") === "status").map((n) => n.textContent);
  const overview = <section id="snow">Next storm</section>;

  it("GivenTheServerIsSlow_ThenItsTabIsMarkedAndShapesShowUntilTheViewComes", async () => {
    at(`${POINT}&area=a1&day=2026-02-21`);
    await show("overview", overview);
    const link = tabNamed("Avalanche");
    const end = slowPush();
    await page.press(link);
    expect(router.push).toHaveBeenCalledExactlyOnceWith(
      `/forecast${POINT}&area=a1&day=2026-02-21&view=avalanche`,
      { scroll: false },
    );
    expect(marked()).toEqual(["Avalanche"]);
    expect(shapes()).toBe(1);
    expect(status()).toEqual(["Loading Avalanche"]);
    expect(page.container.shownText).not.toContain("Next storm");
    await show("avalanche", <section id="avalanche">Danger</section>);
    await end();
    expect(marked()).toEqual(["Avalanche"]);
    expect([shapes(), status()]).toEqual([0, [""]]);
    expect(page.container.textContent).toContain("Danger");
    expect(tabNamed("Avalanche")).toBe(link);
  });

  it("GivenThePageDoesntCome_ThenTheOldViewIsBackWithItsOwnTabMarked", async () => {
    at(POINT);
    await show("overview", overview);
    const end = slowPush();
    await page.press(tabNamed("Charts"));
    expect(shapes()).toBe(1);
    await end();
    expect([marked(), shapes(), status()]).toEqual([["Overview"], 0, [""]]);
    expect(page.container.shownText).toContain("Next storm");
  });

  it("GivenAViewTheReaderChanged_WhenTheyPressAwayAndBack_ThenItIsAsTheyLeftItAndWasOffMeanwhile", async () => {
    const effects: string[] = [];
    function Counter() {
      const [count, setCount] = useState(0);
      // As the copy for offline is made (shell/keep-page.tsx): it must stop while the view is hidden.
      useEffect(() => {
        effects.push("on");
        return () => void effects.push("off");
      }, []);
      return <button onClick={() => setCount(count + 1)}>Pressed {count}</button>;
    }
    at(POINT);
    await show("overview", <Counter />);
    await page.press(page.container.all((n) => n.nodeName === "button")[0]!);
    const away = slowPush();
    await page.press(tabNamed("Charts"));
    expect(page.container.shownText).not.toContain("Pressed");
    expect(effects).toEqual(["on", "off"]);
    const back = slowPush();
    await page.press(tabNamed("Overview"));
    expect([marked(), shapes()]).toEqual([["Overview"], 0]);
    expect(page.container.shownText).toContain("Pressed 1");
    expect(effects).toEqual(["on", "off", "on"]);
    await away();
    await back();
    expect(page.container.shownText).toContain("Pressed 1");
  });

  it("GivenNoAnswerIn20Seconds_ThenItSaysSoWithALinkInPlaceOfTheShapes", async () => {
    at(POINT);
    await show("overview", overview);
    const end = slowPush();
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      await page.press(tabNamed("Charts"));
      await act(async () => vi.advanceTimersByTime(19_999));
      expect(shapes()).toBe(1);
      await act(async () => vi.advanceTimersByTime(1));
    } finally {
      vi.useRealTimers();
    }
    expect(shapes()).toBe(0);
    const alert = page.container.all((n) => n.attributes.get("role") === "alert")[0]!;
    expect(alert.textContent).toContain("Charts is slow to load");
    expect(alert.all((n) => n.nodeName === "a")[0]!.attributes.get("href")).toBe(
      `/forecast${POINT}&view=charts`,
    );
    await end();
  });

  it("GivenLateAnswers_ThenTheLastRatingAndTabStayAndThePartsThatAreInShow", async () => {
    at(POINT);
    const never = new Promise<never>(() => {});
    const tabs = (has: AreaTab["has"]): AreaTab[] => [
      { view: "overview", has: true },
      { view: "avalanche", has: true },
      { view: "tomer", has },
    ];
    await show("overview", overview, tabs(Promise.resolve(true)), Promise.resolve("4 High"));
    const names = () => page.container.all((n) => n.nodeName === "a").map((a) => a.textContent);
    expect(names()).toEqual(["Overview", "Avalanche4 High", "Tomer"]);
    const Late = () => use<ReactNode>(never);
    const view = (
      <>
        <section>Danger</section>
        <Suspense fallback="Waiting">
          <Late />
        </Suspense>
      </>
    );
    await show("avalanche", view, tabs(never), never);
    expect(names()).toEqual(["Overview", "Avalanche4 High", "Tomer"]);
    expect(page.container.textContent).toContain("DangerWaiting");
    // A new answer takes the last one's place: here that Tomer has nothing any more.
    await show("avalanche", view, tabs(Promise.resolve(false)), Promise.resolve("2 Moderate"));
    expect(names()).toEqual(["Overview", "Avalanche2 Moderate"]);
  });

  it("GivenATabThatWaitedForItsAnswer_WhenItsOwnViewComes_ThenItIsTheSameLink", async () => {
    at(POINT);
    const tabs = (has: AreaTab["has"]): AreaTab[] => [
      { view: "overview", has: true },
      { view: "tomer", has },
    ];
    await show("overview", overview, tabs(Promise.resolve(true)));
    const link = tabNamed("Tomer");
    await show("tomer", null, tabs(true));
    expect(tabNamed("Tomer")).toBe(link);
    await show("overview", overview, tabs(new Promise(() => {})));
    expect(tabNamed("Tomer")).toBe(link);
  });
});

describe("another place's page (MEDI-922)", () => {
  it("GivenItsAnswersAreLate_ThenTheLastPlacesRatingAndLateTabAreGone", async () => {
    at(POINT);
    const screen = (query: string, has: AreaTab["has"], chip: Promise<ReactNode>) => (
      <ForecastScreen
        state={{
          status: "failed",
          input: { latitude: "39.1", longitude: "-107.6" },
          failure: "unavailable",
        }}
        now={new Date("2026-02-20T00:30:00Z")}
        query={query}
        tabs={[
          { view: "overview", has: true },
          { view: "avalanche", has: true },
          { view: "tomer", has },
        ]}
        danger={<LateDanger chip={chip} />}
      />
    );
    const names = () => page.container.all((n) => n.nodeName === "a" && inNav(n));
    const inNav = (node: FakeNode) => node.closest("nav") !== null;
    const shown = () => names().map((a) => a.shownText);
    await act(async () =>
      page.root.render(
        screen("latitude=39.1&longitude=-107.6", Promise.resolve(true), Promise.resolve("4 High")),
      ),
    );
    expect(shown()).toEqual(["Overview", "Avalanche4 High", "Tomer"]);
    const never = new Promise<never>(() => {});
    await act(async () =>
      startTransition(() =>
        page.root.render(screen("latitude=40.5&longitude=-111.6", never, never)),
      ),
    );
    expect(shown()).toEqual(["Overview", "Avalanche"]);
  });
});

describe("a tab that waits for an answer (MEDI-757)", () => {
  it.each([
    ["there is one", true, ["Overview", "Tomer", "Snowpack"]],
    ["there is none", false, ["Overview", "Snowpack"]],
  ])("Given%s_ThenItsPlaceIsHeldUntilTheAnswer", async (_, answer, after) => {
    at(POINT);
    let answered: (has: boolean) => void = () => {};
    const has = new Promise<boolean>((resolve) => (answered = resolve));
    const tabs: AreaTab[] = [
      { view: "overview", has: true },
      { view: "tomer", has },
      { view: "snowpack", has: true },
    ];
    const names = () => page.container.all((n) => n.nodeName === "a").map((a) => a.textContent);
    const held = () =>
      page.container
        .all((n) => n.attributes.get("class") === "area-nav-held")
        .map((n) => [
          n.attributes.get("data-name"),
          n.attributes.get("aria-hidden"),
          n.textContent,
        ]);
    await show("overview", null, tabs);
    expect(names()).toEqual(["Overview", "Snowpack"]);
    expect(held()).toEqual([["Tomer", "true", ""]]);
    await act(async () => answered(answer));
    expect(names()).toEqual(after);
    expect(held()).toEqual([]);
  });
});

describe("the chosen day", () => {
  it("GivenADayOnOverview_WhenItsLinkIsFollowed_ThenWeatherOpensOnItAndTheRestOfTheAddressStays", async () => {
    const show = async (chosen: string) => {
      const view = buildForecastView(sampleForecast(), new Date("2026-02-20T00:30:00Z"));
      await act(async () =>
        page.root.render(
          <DayStrip cards={view.dayCards} sun={null} chosen={chosen} query="latitude=39.1" />,
        ),
      );
      return page.container.all((n) => n.attributes.get("class") === "day-card-press");
    };
    at(`${POINT}&area=a1&view=overview&day=2026-02-21`);
    const days = await show("2026-02-21");
    expect(days[3]!.attributes.get("href")).toBe(
      `/forecast${POINT}&area=a1&view=charts&day=2026-02-22#hourly`,
    );
    expect(days.map((d) => d.attributes.get("aria-current") ?? null).indexOf("true")).toBe(2);
  });

  it("GivenALinkToASectionInAnotherView_ThenItTakesTheDayAlong", async () => {
    at(`${POINT}&view=overview&day=2026-02-22`);
    await act(async () =>
      page.root.render(
        <ViewLink query="latitude=39.1&longitude=-107.6" view="snowpack" section="season-snowpack">
          Snowpack is 124% of normal
        </ViewLink>,
      ),
    );
    expect(page.container.all((n) => n.nodeName === "a")[0]!.attributes.get("href")).toBe(
      `/forecast${POINT}&view=snowpack&day=2026-02-22#season-snowpack`,
    );
  });
});
