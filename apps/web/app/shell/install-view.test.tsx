import { readFileSync } from "node:fs";
import { act } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { AreasResult } from "../areas/areas";
import { AreasView } from "../areas/areas-view";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import { AppShell } from "./app-shell";
import { DISMISSED_KEY, INSTALL_EVENT, PHONE_QUERY, STANDALONE_QUERY } from "./install";
import { InstallEntry } from "./install-entry";
import { InstallNote } from "./install-note";

vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {}, push: () => {} }),
}));

// The install note and the footer entry (MEDI-648) on the stand-in for the DOM in fake-dom.ts,
// with a phone's media queries, navigator and storage.

const SAFARI =
  "Mozilla/5.0 (iPhone; CPU iPhone OS 18_5 like Mac OS X) Version/18.5 Mobile/15E148 Safari/604.1";
const CHROME_IOS =
  "Mozilla/5.0 (iPhone; CPU iPhone OS 18_5 like Mac OS X) CriOS/141.0 Mobile/15E148 Safari/604.1";
const ANDROID = "Mozilla/5.0 (Linux; Android 10; K) Chrome/141.0.0.0 Mobile Safari/537.36";

let page = {} as FakePage;
let matching: Set<string>;
let mediaListeners: (() => void)[];
let stored: Map<string, string>;
const global = globalThis as unknown as { mediInstall?: unknown };

beforeEach(async () => {
  page = await mountOnFakeDom();
  matching = new Set([PHONE_QUERY]);
  mediaListeners = [];
  stored = new Map();
  vi.stubGlobal("matchMedia", (query: string) => ({
    get matches() {
      return matching.has(query);
    },
    addEventListener: (_: string, listener: () => void) => mediaListeners.push(listener),
    removeEventListener: () => {},
  }));
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => stored.get(key) ?? null,
    setItem: (key: string, value: string) => stored.set(key, value),
  });
  browser(SAFARI);
});

afterEach(async () => {
  await act(async () => page.root.unmount());
  delete global.mediInstall;
  vi.unstubAllGlobals();
});

const browser = (userAgent: string, more: object = {}) =>
  vi.stubGlobal("navigator", { userAgent, maxTouchPoints: 5, ...more });

const open = () =>
  act(async () =>
    page.root.render(
      <>
        <InstallNote focusId="areas-heading" />
        <h1 id="areas-heading">Areas</h1>
        <InstallEntry />
      </>,
    ),
  );

const find = (name: string): FakeNode | undefined =>
  page.container.all((n) => n.attributes.get("class") === name)[0];
const note = () => find("install-note");
const entry = () => find("install-entry");
const buttons = (within: FakeNode | undefined, text: string) =>
  within?.all((n) => n.nodeName === "button" && n.textContent === text) ?? [];
const press = async (within: FakeNode | undefined, text: string) => {
  const [button] = buttons(within, text);
  expect(button).toBeDefined();
  await page.press(button!);
};

/** What installScript does when the browser offers its prompt. */
function offer(outcome: "accepted" | "dismissed", prompt = vi.fn(async () => {})) {
  global.mediInstall = {
    prompt: { prompt, userChoice: Promise.resolve({ outcome }) },
    installed: false,
    dismissed: false,
  };
  return prompt;
}

const MENU_WORDS = "Open your browser's menu, then press Install app or Add to Home screen.";

describe("InstallNote and InstallEntry", () => {
  it("GivenTheServer_WhenRendered_ThenShowsNothing", () => {
    expect(
      renderToStaticMarkup(
        <>
          <InstallNote focusId="x" />
          <InstallEntry />
        </>,
      ),
    ).toBe("");
  });

  it("GivenIphoneSafari_WhenOpened_ThenGivesTheShareStepsWithTheIconInline", async () => {
    await open();
    expect(note()?.textContent).toContain("Press Share , then Add to Home Screen.");
    expect(note()?.all((n) => n.nodeName === "svg")).toHaveLength(1);
    expect(entry()?.textContent).toContain("Install Medi on this phone");
    expect(entry()?.textContent).toContain("Add to Home Screen");
    expect(buttons(note(), "Install Medi")).toHaveLength(0);
  });

  it("GivenChromeOnIphone_WhenOpened_ThenSaysToUseTheBrowsersShareMenu", async () => {
    browser(CHROME_IOS);
    await open();
    expect(note()?.textContent).toContain(
      "Use your browser's Share menu, then Add to Home Screen.",
    );
  });

  it.each([
    ["the installed app by display mode", () => matching.add(STANDALONE_QUERY)],
    ["the installed app on iOS", () => browser(SAFARI, { standalone: true })],
    ["a desktop width", () => matching.delete(PHONE_QUERY)],
  ])("Given %s, when opened, then shows neither", async (_, arrange) => {
    arrange();
    await open();
    expect(note()).toBeUndefined();
    expect(entry()).toBeUndefined();
  });

  it("GivenAPhoneScreen_WhenItGrowsToDesktopWidth_ThenTheNoteGoes", async () => {
    await open();
    matching.delete(PHONE_QUERY);
    await act(async () => mediaListeners.forEach((listener) => listener()));
    expect(note()).toBeUndefined();
  });

  it("GivenTheNote_WhenDismissed_ThenStoresItKeepsTheEntryAndFocusesTheHeading", async () => {
    await open();
    const focus = vi.spyOn(page.container.constructor.prototype as FakeNode, "focus");
    await press(note(), "Dismiss");
    expect(note()).toBeUndefined();
    expect(entry()).toBeDefined();
    expect(stored.get(DISMISSED_KEY)).toBe("1");
    // The note is at the foot of the page: the heading takes focus where the page is.
    expect(focus).toHaveBeenCalledExactlyOnceWith({ preventScroll: true });
    focus.mockRestore();
    expect((document.activeElement as unknown as FakeNode).textContent).toBe("Areas");
  });

  it("GivenAnEarlierDismissal_WhenOpenedAgain_ThenOnlyTheEntryShows", async () => {
    stored.set(DISMISSED_KEY, "1");
    await open();
    expect(note()).toBeUndefined();
    expect(entry()).toBeDefined();
  });

  it("GivenBlockedStorage_WhenDismissed_ThenItStaysDismissedUntilAReload", async () => {
    vi.stubGlobal("localStorage", {
      getItem: () => {
        throw new Error("blocked");
      },
      setItem: () => {
        throw new Error("blocked");
      },
    });
    await open();
    await press(note(), "Dismiss");
    expect(note()).toBeUndefined();
    // Another page of the app, with no reload: the components mount again.
    await act(async () => page.root.render(<p />));
    await open();
    expect(note()).toBeUndefined();
    expect(entry()).toBeDefined();
  });

  it("GivenNoOffer_WhenOneComesLater_ThenTheButtonAppears", async () => {
    browser(ANDROID);
    await open();
    expect(buttons(note(), "Install Medi")).toHaveLength(0);
    expect(note()?.textContent).toContain(MENU_WORDS);
    offer("accepted");
    await page.sendWindow(INSTALL_EVENT);
    expect(buttons(note(), "Install Medi")).toHaveLength(1);
    expect(buttons(entry(), "Install Medi")).toHaveLength(1);
  });

  it("GivenAnOfferFromBeforeTheScriptsLoaded_WhenDeclined_ThenTheButtonGivesWayToWords", async () => {
    browser(ANDROID);
    const prompt = offer("dismissed");
    await open();
    await press(note(), "Install Medi");
    expect(prompt).toHaveBeenCalledTimes(1);
    expect(buttons(note(), "Install Medi")).toHaveLength(0);
    expect(note()?.textContent).toContain(MENU_WORDS);
    expect(stored.has(DISMISSED_KEY)).toBe(false);
  });

  it("GivenAnOffer_WhenAccepted_ThenTheNoteAndEntryGo", async () => {
    browser(ANDROID);
    offer("accepted");
    await open();
    await press(entry(), "Install Medi");
    expect(note()).toBeUndefined();
    expect(entry()).toBeUndefined();
  });

  it("GivenAPromptThatFails_WhenPressed_ThenTheButtonGivesWayToWords", async () => {
    browser(ANDROID);
    offer(
      "accepted",
      vi.fn(async () => {
        throw new Error("InvalidStateError");
      }),
    );
    await open();
    await press(note(), "Install Medi");
    expect(note()?.textContent).toContain(MENU_WORDS);
  });
});

describe("where they show", () => {
  const mesa = {
    id: "grand-mesa",
    name: "Grand Mesa",
    placeName: "Grand Mesa",
    latitude: 39.05,
    longitude: -108,
    timeZone: "America/Denver",
    createdAt: "2026-12-26T18:00:00Z",
    elevations: [],
    avalancheZoneId: null,
  };
  const areasPage = async (result: AreasResult) => {
    await act(async () =>
      page.root.render(
        <AreasView result={result} fetchedAt="2026-12-31T14:00:00Z" map={<p>the map</p>} />,
      ),
    );
    const [main] = page.container.all((n) => n.nodeName === "main");
    return () => main!.childNodes.map((n) => n.attributes.get("class") ?? n.nodeName.toLowerCase());
  };

  it.each<[string, AreasResult, string[]]>([
    ["saved areas", { ok: true, areas: [mesa] }, ["areas-views"]],
    ["no saved areas", { ok: true, areas: [] }, ["first-area", "div"]],
    ["a list that didn't load", { ok: false }, ["areas-views"]],
  ])("Given %s, when Areas is opened, then the note is last", async (_, result, content) => {
    const order = await areasPage(result);
    expect(order()).toEqual(["h1", "data-age", ...content, "install-note"]);
  });

  it("GivenMapChosen_WhenShown_ThenTheNoteIsStillLast", async () => {
    const order = await areasPage({ ok: true, areas: [mesa] });
    const [views] = page.container.all((n) => n.attributes.get("class") === "areas-views");
    await press(views, "Map");
    expect(views!.attributes.get("data-view")).toBe("map");
    expect(order().at(-1)).toBe("install-note");
  });

  it("GivenTheShell_WhenGivenAnEntry_ThenPutsItInTheFooterAfterTheSwitches", () => {
    const html = renderToStaticMarkup(
      <AppShell
        nav={null}
        themeSwitch={<i>theme</i>}
        unitsSwitch={<i>units</i>}
        installEntry={<i>entry</i>}
      >
        <main />
      </AppShell>,
    );
    expect(html).toContain(
      '<div class="shell-foot-inner"><i>theme</i><i>units</i><i>entry</i><a class="foot-link"',
    );
  });
});

describe("install styles", () => {
  const css = readFileSync(new URL("./install.css", import.meta.url), "utf8");

  it("GivenTheNote_WhenStyled_ThenARuleSeparatesItFromWhatIsAbove", () => {
    expect(css).toMatch(/\.install-note \{[^}]*border-top: 1px solid var\(--rule\);/);
  });

  it("GivenTheNoteAndEntry_WhenStyled_ThenNothingFloatsOverContentAndTheSummaryIsTallEnough", () => {
    expect(css).not.toMatch(/position:\s*(fixed|absolute|sticky)/);
    expect(css).not.toMatch(/white-space:\s*nowrap/);
    expect(css).toMatch(/\.install-entry summary \{[^}]*min-height: 44px;/);
  });
});
