import { act, startTransition, use, useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import { AreaHead } from "./area-head";
import { dated } from "./freshness";

// The note about old data in the area page's header, and the Refresh it tells the reader to press
// (MEDI-706), on the stand-in for the DOM in fake-dom.ts. When a page loads its data again is tested
// in reload/data-age.test.tsx.

const router = vi.hoisted(() => ({ refresh: vi.fn() }));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => router,
}));

const NOW = Date.parse("2026-12-31T14:00:00Z");
/** When the forecast on the page is from; a refresh brings the one made since. */
let forecastFrom = "";
let page = {} as FakePage;
let online = true;
/** Lets the running refresh finish. */
let answer: () => void = () => {};

function Head({ saved }: { saved: boolean }) {
  const [data, setData] = useState<Promise<string> | string>(new Date(NOW).toISOString());
  router.refresh.mockImplementation(() =>
    startTransition(() =>
      setData(new Promise((done) => (answer = () => done(new Date(NOW).toISOString())))),
    ),
  );
  return (
    <AreaHead
      name="Mesa Lakes"
      facts={["10,536 ft"]}
      address="Mesa County"
      loadedAt={typeof data === "string" ? data : use(data)}
      forecastAt={dated("weather", forecastFrom, "America/Denver")}
      manage={saved ? <p>Controls</p> : null}
      save={saved ? null : <p>Save this area</p>}
    />
  );
}

beforeEach(async () => {
  vi.useFakeTimers({ now: NOW, toFake: ["Date", "setInterval", "setTimeout", "clearTimeout"] });
  page = await mountOnFakeDom();
  online = true;
  forecastFrom = "2026-12-31T09:17:00Z";
  router.refresh.mockReset();
  vi.stubGlobal("navigator", {
    get onLine() {
      return online;
    },
  });
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response()),
  );
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const show = (saved: boolean) => act(async () => page.root.render(<Head saved={saved} />));
const hidden = (node: FakeNode | null): boolean =>
  node !== null && (node.attributes.has("hidden") || hidden(node.parentNode));
/** The Refresh buttons a reader can see. */
const refreshes = () =>
  page.container.all(
    (n) => n.nodeName === "button" && n.textContent.startsWith("Refresh") && !hidden(n),
  );
const manage = () => page.container.all((n) => n.textContent === "Manage")[0]!;
/** The page is shown again, with old data and no connection. */
const comeBackOffline = async () => {
  online = false;
  vi.setSystemTime(NOW + 20 * 60_000);
  await page.sendWindow("pageshow");
  expect(page.container.textContent).toContain("or press Refresh.");
};

describe("the note about old data", () => {
  it("GivenASavedArea_WhenTheNoteSaysToPressRefresh_ThenRefreshIsBesideItAndWorks", async () => {
    await show(true);
    expect(refreshes()).toHaveLength(0);
    await comeBackOffline();
    expect(refreshes()).toHaveLength(1);

    // Still offline: the note and its button stay.
    await page.press(refreshes()[0]!);
    expect(refreshes()).toHaveLength(1);

    online = true;
    await page.press(refreshes()[0]!);
    expect(router.refresh).toHaveBeenCalledOnce();
    expect(refreshes().map((b) => b.textContent)).toEqual(["Refreshing…"]);
    await act(async () => answer());
    expect(refreshes()).toHaveLength(0);
  });

  it("GivenManageIsOpen_ThenOnlyItsOwnRefreshShows", async () => {
    await show(true);
    await comeBackOffline();
    await page.press(manage());
    expect(refreshes()).toHaveLength(1);
    expect(refreshes()[0]!.closest(".area-manage")).not.toBeNull();
  });

  it("GivenAPlaceThatIsntSaved_ThenTheOneRefreshInTheHeaderIsEnough", async () => {
    await show(false);
    await comeBackOffline();
    expect(refreshes()).toHaveLength(1);
  });
});

describe("the weather forecast's time", () => {
  const facts = () =>
    page.container.all((n) => n.attributes.get("class") === "quiet head-facts")[0]!;

  it("GivenAForecast_WhenTheReaderRefreshes_ThenTheLineHasTheNewForecastsTime", async () => {
    await show(false);
    expect(facts().textContent).toBe(
      "10,536 ft · Weather forecast from Thu, Dec 31, 2:17 AM MST (4 hours ago)",
    );
    await page.press(refreshes()[0]!);
    forecastFrom = "2026-12-31T13:48:00Z";
    await act(async () => answer());
    expect(facts().textContent).toBe(
      "10,536 ft · Weather forecast from Thu, Dec 31, 6:48 AM MST (12 minutes ago)",
    );
  });

  it("GivenThePageStaysOpen_ThenTheAgeGrowsAndTheLineSaysOldPastSixHours", async () => {
    await show(false);
    const later = async (iso: string) => {
      vi.setSystemTime(Date.parse(iso));
      await act(async () => vi.advanceTimersByTime(60_000));
    };
    await later("2026-12-31T15:16:00Z");
    expect(facts().textContent).toContain("2:17 AM MST (6 hours ago)");
    expect(facts().textContent).not.toContain("Old:");
    await later("2026-12-31T15:17:00Z");
    expect(facts().textContent).toContain("Old: Weather forecast from Thu, Dec 31, 2:17 AM MST");
  });
});
