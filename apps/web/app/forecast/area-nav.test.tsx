import { act, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { FakeNode, mountOnFakeDom, type FakePage } from "../areas/fake-dom";
import { AreaNav } from "./area-nav";
import { AREA_VIEWS, type AreaView } from "./page-sections";
import { SourcesDisclosure } from "./sources-disclosure";
import { DayStrip } from "./day-strip-view";
import { StakeLinkProvider } from "./stake-link";
import { buildForecastView } from "./view";
import { sampleForecast } from "./sample";
import { ViewLink } from "./view-link";

// What the sub nav does in a browser (MEDI-706), on the stand-in for the DOM in fake-dom.ts: old
// links, the pin, and the day a card puts in the address. The rules have their own tests.

const router = vi.hoisted(() => ({ replace: vi.fn() }));
vi.mock("next/navigation", () => ({
  useRouter: () => router,
  useSearchParams: () => new URLSearchParams(window.location.search),
}));
vi.mock("next/link", () => ({
  default: ({
    children,
    href,
    onClick,
    "aria-current": current,
  }: {
    children: ReactNode;
    href: string;
    onClick?: () => void;
    "aria-current"?: "page";
  }) => (
    <a href={href} onClick={onClick} aria-current={current}>
      {children}
    </a>
  ),
  useLinkStatus: () => ({ pending: false }),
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
const show = (current: AreaView, more: ReactNode = null) =>
  act(async () =>
    page.root.render(
      <>
        <AreaNav tabs={AREA_VIEWS} current={current} query="latitude=39.1" name="Mesa Lakes" />
        {more}
      </>,
    ),
  );
const nav = () => page.container.all((n) => n.nodeName === "nav")[0]!;

describe("an address that ends in a section", () => {
  it.each([
    // The daily email's two links, which sign-in also returns to.
    ["#avalanche", "avalanche"],
    ["#discussion", "weather"],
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
    at(`${POINT}&view=weather`);
    await show("weather");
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
    at(`${POINT}&view=weather`);
    await show("weather");
    const link = () => page.container.all((n) => n.nodeName === "a")[3]!;
    await page.press(link());
    await show("snowpack");
    expect(scrollTo).not.toHaveBeenCalled();

    places.mark = -50;
    vi.stubGlobal("scrollY", 350);
    await page.sendWindow("scroll");
    await page.press(link());
    await show("history");
    expect(scrollTo).toHaveBeenCalledExactlyOnceWith(0, 301);
  });
});

describe("the chosen day", () => {
  it("GivenACardIsPressedOnOverview_ThenItsDayGoesInTheAddressAndTheRestStays", async () => {
    vi.useFakeTimers();
    const replaceState = vi.fn();
    vi.stubGlobal("history", { replaceState });
    at(`${POINT}&view=overview`);
    const view = buildForecastView(sampleForecast(), new Date("2026-02-20T00:30:00Z"));
    await act(async () =>
      page.root.render(
        <StakeLinkProvider initialDate="2026-02-20">
          <DayStrip cards={view.dayCards} note="" />
        </StakeLinkProvider>,
      ),
    );
    const cards = () => page.container.all((n) => n.attributes.get("class") === "day-card-press");
    const pressed = () => cards().map((c) => c.attributes.get("aria-pressed"));
    expect(pressed().indexOf("true")).toBe(1);
    // The day the page opened on isn't a choice.
    act(() => void vi.advanceTimersByTime(1000));
    expect(replaceState).not.toHaveBeenCalled();

    await page.press(cards()[3]!);
    expect(pressed().indexOf("true")).toBe(3);
    act(() => void vi.advanceTimersByTime(1000));
    expect(replaceState).toHaveBeenCalledExactlyOnceWith(
      null,
      "",
      `/forecast${POINT}&view=overview&day=2026-02-22`,
    );
    // A link to a section in another view takes the day along.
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
    vi.useRealTimers();
  });
});
