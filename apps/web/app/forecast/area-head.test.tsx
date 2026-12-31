import { act, startTransition, use, useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import { AreaHead } from "./area-head";

// The note about old data in the area page's header, and the Refresh it tells the reader to press
// (MEDI-706), on the stand-in for the DOM in fake-dom.ts. When a page loads its data again is tested
// in reload/data-age.test.tsx.

const router = vi.hoisted(() => ({ refresh: vi.fn() }));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => router,
}));

const NOW = Date.parse("2026-12-31T14:00:00Z");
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
      manage={saved ? <p>Controls</p> : null}
      save={saved ? null : <p>Save this area</p>}
    />
  );
}

beforeEach(async () => {
  vi.useFakeTimers({ now: NOW, toFake: ["Date", "setInterval", "setTimeout", "clearTimeout"] });
  page = await mountOnFakeDom();
  online = true;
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
