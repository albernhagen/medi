import { readFileSync } from "node:fs";
import { act, startTransition, use, useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AddPlaceSheet } from "../areas/add-place-sheet";
import { AreaControls } from "../areas/area-controls";
import type { ApiArea } from "../areas/areas";
import { ElevationsEditor } from "../areas/elevations-editor";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import { DataAge } from "./data-age";
import { formIsOpen } from "./open-forms";

// The page loading its data again (MEDI-647), on the stand-in for the DOM in fake-dom.ts. The app
// router is a stand-in too: as in Next.js, a refresh is a transition that waits for the server's
// answer and then puts a new load time on the page.

const router = vi.hoisted(() => ({ refresh: vi.fn(), push: vi.fn() }));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => router,
}));
vi.mock("../areas/actions", () => ({
  sharedPlacesAction: vi.fn(async () => ({ ok: true, places: [] })),
  lookupPlaceAction: async () => ({ ok: false, failure: "unavailable" }),
  addPlaceAction: vi.fn(),
  officialNearAction: vi.fn(),
  addNearbyAction: vi.fn(),
}));

const NOW = Date.parse("2026-12-31T14:00:00Z");
const minutesAgo = (n: number) => new Date(NOW - n * 60_000).toISOString();
const FRESH = minutesAgo(15);
const OLD = minutesAgo(16);

const area: ApiArea = {
  id: "a1",
  name: "Mesa Lakes",
  latitude: 39.1,
  longitude: -107.6,
  placeName: "",
  createdAt: "2026-12-26T09:00:00Z",
  elevations: [{ label: "Trailhead", feet: 10_300 }],
};

let page = {} as FakePage;
let online = true;
/** Lets the running refresh finish, with the page's new answer. */
let answer: (data: { loadedAt: string; failed?: boolean }) => void = () => {};
const reach = vi.fn(async () => new Response());

type Data = { loadedAt: string; failed?: boolean };
function Page({ first, forms }: { first: Data; forms?: React.ReactNode }) {
  const [data, setData] = useState<Data | Promise<Data>>(first);
  router.refresh.mockImplementation(() =>
    startTransition(() => setData(new Promise<Data>((resolve) => (answer = resolve)))),
  );
  const shown = "then" in data ? use(data) : data;
  return (
    <main>
      <DataAge loadedAt={shown.loadedAt} failed={shown.failed ?? false} />
      {forms}
    </main>
  );
}

const open = (loadedAt: string, forms?: React.ReactNode) =>
  act(async () => page.root.render(<Page first={{ loadedAt }} forms={forms} />));
const finish = (data: Data) => act(async () => answer(data));
/** The next check that Medi can be reached waits; the call returned answers it. */
const holdReach = () => {
  let reached: (response: Response) => void = () => {};
  reach.mockReturnValueOnce(new Promise((resolve) => (reached = resolve)));
  return (response: Response) => reached(response);
};
const pass = (ms: number) => act(async () => vi.advanceTimersByTimeAsync(ms));
const setVisible = async (visibilityState: "hidden" | "visible") => {
  Object.assign(page.container.ownerDocument!, { visibilityState });
  await page.send("visibilitychange", page.container);
};
/** The page goes to the back and comes to the front, with both events a browser may send. */
const comeBack = async () => {
  await setVisible("hidden");
  await setVisible("visible");
  await page.sendWindow("pageshow");
};
const button = (label: string) => {
  const found = page.container.all(
    (n) => n.nodeName === "button" && n.textContent.startsWith(label),
  )[0];
  if (!found) throw new Error(`no ${label} button`);
  return found;
};
const text = () => page.container.textContent;
const field = () =>
  page.container.all((n) => n.nodeName === "input")[0] as FakeNode & {
    value: string;
  };

beforeEach(async () => {
  vi.useFakeTimers({
    now: NOW,
    toFake: ["Date", "setInterval", "clearInterval", "setTimeout", "clearTimeout"],
  });
  page = await mountOnFakeDom();
  online = true;
  vi.stubGlobal("navigator", {
    get onLine() {
      return online;
    },
  });
  vi.stubGlobal("fetch", reach);
  vi.clearAllMocks();
  reach.mockResolvedValue(new Response());
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  expect(formIsOpen()).toBe(false);
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("coming back to the page", () => {
  it("GivenDataOver15MinutesOld_WhenBothEventsFire_ThenOneReloadAndTheNewTime", async () => {
    await open(OLD);
    await comeBack();
    expect(router.refresh).toHaveBeenCalledOnce();
    // Coming back again before the data is in starts no other.
    await comeBack();
    expect(router.refresh).toHaveBeenCalledOnce();
    await finish({ loadedAt: minutesAgo(0) });
    await page.sendWindow("pageshow");
    expect(router.refresh).toHaveBeenCalledOnce();
    expect(page.container.all((n) => n.nodeName === "time")[0]!.attributes.get("dateTime")).toBe(
      minutesAgo(0),
    );
  });

  it("GivenDataOldAgain_WhenThePageReturnsLater_ThenItReloadsAgain", async () => {
    await open(OLD);
    await comeBack();
    await finish({ loadedAt: minutesAgo(0) });
    vi.setSystemTime(NOW + 20 * 60_000);
    await comeBack();
    expect(router.refresh).toHaveBeenCalledTimes(2);
  });

  it("GivenDataOf15MinutesOrLess_ThenNoReload", async () => {
    await open(FRESH);
    await comeBack();
    expect(router.refresh).not.toHaveBeenCalled();
    expect(reach).not.toHaveBeenCalled();
  });

  it("GivenThePageLeaves_ThenItListensNoMore", async () => {
    await open(OLD);
    await act(async () => page.root.render(null));
    await comeBack();
    expect(router.refresh).not.toHaveBeenCalled();
  });
});

describe("the Refresh button", () => {
  it("GivenFreshData_WhenPressedTwice_ThenOneReloadAndTheButtonSaysItIsBusy", async () => {
    await open(FRESH);
    await page.press(button("Refresh"));
    const busy = button("Refreshing…");
    expect(busy.attributes.get("aria-disabled")).toBe("true");
    expect(busy.attributes.get("aria-busy")).toBe("true");
    await page.press(busy);
    expect(router.refresh).toHaveBeenCalledOnce();
    await finish({ loadedAt: minutesAgo(0) });
    expect(button("Refresh").textContent).toBe("Refresh");
    expect(button("Refresh").attributes.has("aria-disabled")).toBe(false);
    await page.press(button("Refresh"));
    expect(router.refresh).toHaveBeenCalledTimes(2);
  });

  it("GivenAReloadThatFailed_ThenTheLineSaysTriedWithRefreshAndNothingTriesAgain", async () => {
    await open(OLD);
    await comeBack();
    await finish({ loadedAt: minutesAgo(0), failed: true });
    expect(text()).toMatch(/^Tried /);
    expect(button("Refresh").textContent).toBe("Refresh");
    await page.sendWindow("online");
    await act(async () => vi.advanceTimersByTime(10 * 60_000));
    expect(router.refresh).toHaveBeenCalledOnce();
  });
});

describe("while a form is open", () => {
  const forms = {
    rename: {
      form: (
        <AreaControls
          area={area}
          actions={{ rename: async () => "done", remove: async () => "done" }}
        />
      ),
      opens: "Rename",
      closes: "Cancel",
    },
    elevations: {
      form: (
        <ElevationsEditor
          area={area}
          ownFeet={10_300}
          save={async () => ({ status: "gone" }) as const}
        />
      ),
      opens: "Edit elevations",
      closes: "Cancel",
    },
  };

  it.each(["rename", "elevations"] as const)(
    "GivenThe_%s_FormIsOpen_ThenNoReloadAndTheTextStays_AndRefreshWorksOnceItCloses",
    async (name) => {
      const { form, opens, closes } = forms[name];
      await open(OLD, form);
      await page.press(button(opens));
      await page.type(field(), "Half a na");
      await comeBack();
      await page.press(button("Refresh"));
      expect(router.refresh).not.toHaveBeenCalled();
      expect(field().value).toBe("Half a na");
      expect(text()).toContain("Save or cancel the open form first.");
      await page.press(button(closes));
      expect(text()).not.toContain("Save or cancel the open form first.");
      await page.press(button("Refresh"));
      expect(router.refresh).toHaveBeenCalledOnce();
    },
  );

  it("GivenTheAddPlaceSheetIsOpen_ThenNoReloadAndTheTextStays", async () => {
    const fields = { name: "Grand Mesa", latitude: "39.2", longitude: "-107.6" };
    await open(OLD, <AddPlaceSheet fields={fields} onClose={() => {}} />);
    await page.type(field(), "Half a na");
    await comeBack();
    expect(router.refresh).not.toHaveBeenCalled();
    expect(field().value).toBe("Half a na");
  });

  it("GivenAFormOpensWhileTheServerIsAskedIfItIsThere_ThenNoReload", async () => {
    const reached = holdReach();
    await open(OLD, forms.rename.form);
    await comeBack();
    await page.press(button("Rename"));
    await act(async () => reached(new Response()));
    expect(router.refresh).not.toHaveBeenCalled();
  });
});

describe("with no connection", () => {
  it("GivenOffline_WhenThePageReturns_ThenItStaysAndReloadsOnceWhenTheConnectionIsBack", async () => {
    await open(OLD);
    online = false;
    await comeBack();
    expect(router.refresh).not.toHaveBeenCalled();
    expect(reach).not.toHaveBeenCalled();
    expect(text()).toContain("No connection.");
    online = true;
    await page.sendWindow("online");
    await page.sendWindow("online");
    expect(router.refresh).toHaveBeenCalledOnce();
    await finish({ loadedAt: minutesAgo(0) });
    await page.sendWindow("online");
    expect(router.refresh).toHaveBeenCalledOnce();
    expect(text()).not.toContain("No connection.");
  });

  it("GivenThePageIsHiddenWhenTheConnectionIsBack_ThenNoReloadUntilItReturns", async () => {
    await open(OLD);
    online = false;
    await comeBack();
    await setVisible("hidden");
    online = true;
    await page.sendWindow("online");
    expect(router.refresh).not.toHaveBeenCalled();
    await setVisible("visible");
    expect(router.refresh).toHaveBeenCalledOnce();
  });

  // The router would leave for an error page if its refresh failed or got a server error.
  const DOWN = [
    ["no answer", () => reach.mockRejectedValue(new TypeError("Failed to fetch"))],
    ["a 503", () => reach.mockResolvedValue(new Response(null, { status: 503 }))],
  ] as const;

  it.each(DOWN)(
    "GivenOnlineBut_%s_WhenTheServerIsBackWithNoOnlineEvent_ThenOneReload",
    async (_name, goDown) => {
      goDown();
      await open(OLD);
      await comeBack();
      expect(router.refresh).not.toHaveBeenCalled();
      expect(text()).toContain("This page tries a few more times");
      expect(button("Refresh").textContent).toBe("Refresh");
      await pass(2_000);
      expect(router.refresh).not.toHaveBeenCalled();
      reach.mockImplementation(async () => new Response());
      await pass(5_000);
      expect(router.refresh).toHaveBeenCalledOnce();
      expect(text()).not.toContain("Medi can't be reached");
      await finish({ loadedAt: minutesAgo(0) });
      await pass(10 * 60_000);
      expect(router.refresh).toHaveBeenCalledOnce();
    },
  );

  it("GivenTheServerStaysAway_ThenTheTriesEndAndTheNoteSaysToPressRefresh", async () => {
    DOWN[0][1]();
    await open(OLD);
    await comeBack();
    reach.mockClear();
    for (const seconds of [2, 5, 10, 20, 30, 3_600]) await pass(seconds * 1_000);
    expect(reach).toHaveBeenCalledTimes(5);
    expect(text()).toContain("Medi can't be reached. Press Refresh to try again.");
    reach.mockImplementation(async () => new Response());
    await page.press(button("Refresh"));
    expect(router.refresh).toHaveBeenCalledOnce();
  });

  it("GivenThePageIsHiddenOrAFormOpensBetweenTries_ThenTheTriesEnd", async () => {
    DOWN[0][1]();
    await open(
      OLD,
      <AreaControls
        area={area}
        actions={{ rename: async () => "done", remove: async () => "done" }}
      />,
    );
    await comeBack();
    await setVisible("hidden");
    reach.mockClear();
    await pass(60_000);
    expect(reach).not.toHaveBeenCalled();
    await setVisible("visible");
    expect(reach).toHaveBeenCalledOnce();
    await page.press(button("Rename"));
    await pass(60_000);
    expect(reach).toHaveBeenCalledOnce();
    expect(text()).not.toContain("Medi can't be reached");
  });

  it("GivenDeleteIsPressedOnAnArea_ThenTheQuestionSaysItsNotesGoToo (MEDI-429)", async () => {
    await open(
      OLD,
      <AreaControls
        area={area}
        actions={{ rename: async () => "done", remove: async () => "done" }}
      />,
    );
    await page.press(button("Delete"));
    expect(text()).toContain(
      `Delete ${area.name}? Your notes on the models there go too. This can't be undone.`,
    );
  });

  it("GivenThePageIsHiddenWhileTheServerIsAsked_ThenNoReloadUntilItReturns", async () => {
    const reached = holdReach();
    await open(OLD);
    await comeBack();
    await setVisible("hidden");
    await act(async () => reached(new Response()));
    expect(router.refresh).not.toHaveBeenCalled();
    await setVisible("visible");
    expect(router.refresh).toHaveBeenCalledOnce();
  });

  it("GivenTheConnectionGoesWhileTheServerIsAsked_ThenItWaitsForTheConnection", async () => {
    const reached = holdReach();
    await open(OLD);
    await comeBack();
    online = false;
    await act(async () => reached(new Response()));
    expect(router.refresh).not.toHaveBeenCalled();
    expect(text()).toContain("No connection.");
    online = true;
    await page.sendWindow("online");
    expect(router.refresh).toHaveBeenCalledOnce();
  });
});

describe("the page's age", () => {
  it("GivenAnOpenPage_WhenMidnightPasses_ThenTheTimeSaysYesterday", async () => {
    await open(minutesAgo(0));
    expect(text()).toMatch(/^Updated \d/);
    vi.setSystemTime(NOW + 24 * 60 * 60_000);
    await act(async () => vi.advanceTimersByTime(60_000));
    expect(text()).toMatch(/^Updated yesterday \d/);
  });
});

describe("the line's styles", () => {
  it("GivenTheRefreshButton_ThenItIsAtLeast44PxTall", () => {
    const css = readFileSync(new URL("../globals.css", import.meta.url), "utf8");
    // Every button gets it, and nothing on the line takes it away.
    expect(css).toMatch(/\ninput,\nbutton \{[^}]*min-height: 44px;/);
    const mine = css.match(/\.data-age[^{]*\{[^}]*\}/g) ?? [];
    expect(mine.length).toBeGreaterThan(0);
    expect(mine.join("\n")).not.toMatch(/height/);
  });
});
