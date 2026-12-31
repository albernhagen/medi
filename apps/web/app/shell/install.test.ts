import { describe, expect, it } from "vitest";
import {
  INSTALL_EVENT,
  installScript,
  installView,
  PHONE_QUERY,
  type InstallFacts,
} from "./install";

const IPHONE = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_5 like Mac OS X) AppleWebKit/605.1.15";
const SAFARI = `${IPHONE} (KHTML, like Gecko) Version/18.5 Mobile/15E148 Safari/604.1`;
const IPAD =
  "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.5 Safari/605.1.15";
const ANDROID =
  "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Mobile Safari/537.36";

const facts = (over: Partial<InstallFacts> = {}): InstallFacts => ({
  userAgent: SAFARI,
  maxTouchPoints: 5,
  phone: true,
  standalone: false,
  installed: false,
  dismissed: false,
  hasPrompt: false,
  ...over,
});

describe("installView", () => {
  it("GivenAPhoneBrowser_WhenAsked_ThenShowsTheNoteAndTheEntry", () => {
    expect(installView(facts())).toEqual({ note: true, entry: true, steps: "safari" });
  });

  it.each([
    ["a desktop width or no touch", { phone: false }],
    ["the installed app", { standalone: true }],
    ["just installed", { installed: true }],
  ])("Given %s, when asked, then shows neither", (_, over) => {
    expect(installView(facts(over))).toMatchObject({ note: false, entry: false });
  });

  it("GivenADismissedNote_WhenAsked_ThenOnlyTheEntryStays", () => {
    expect(installView(facts({ dismissed: true }))).toMatchObject({ note: false, entry: true });
  });

  it.each([
    ["iPhone Safari", SAFARI, 5, "safari"],
    ["iPad Safari, which calls itself a Mac", IPAD, 5, "safari"],
    ["a Mac with no touch screen", IPAD, 0, "menu"],
    ["Chrome on iPhone", `${IPHONE} CriOS/141.0 Mobile/15E148 Safari/604.1`, 5, "ios-other"],
    ["Firefox on iPhone", `${IPHONE} FxiOS/143.0 Mobile/15E148 Safari/605.1.15`, 5, "ios-other"],
    ["Edge on iPhone", `${IPHONE} Version/18.0 EdgiOS/141 Mobile Safari/604.1`, 5, "ios-other"],
    ["an in-app page on iPhone", `${IPHONE} Mobile/15E148`, 5, "ios-other"],
    ["Android Chrome with no offer", ANDROID, 5, "menu"],
  ])("Given %s, when asked, then gives its steps", (_, userAgent, maxTouchPoints, steps) => {
    expect(installView(facts({ userAgent, maxTouchPoints })).steps).toBe(steps);
  });

  it("GivenTheBrowsersOffer_WhenAsked_ThenTheStepsAreItsPrompt", () => {
    expect(installView(facts({ userAgent: ANDROID, hasPrompt: true })).steps).toBe("prompt");
  });
});

describe("installScript", () => {
  /** The head script run on a window of its own. */
  function run(phone: boolean, { signedIn = true, pathname = "/areas" } = {}) {
    const target = new EventTarget();
    const window = Object.assign(target, {
      mediInstall: undefined as
        { prompt: unknown; installed: boolean; dismissed: boolean } | undefined,
      matchMedia: (query: string) => ({ matches: phone && query === PHONE_QUERY }),
      location: { pathname },
    });
    let told = 0;
    target.addEventListener(INSTALL_EVENT, () => told++);
    new Function("window", installScript(signedIn))(window);
    const offer = () => {
      const event = new Event("beforeinstallprompt", { cancelable: true });
      window.dispatchEvent(event);
      return event;
    };
    return { window, offer, told: () => told };
  }

  it("GivenAnOfferOnAPhone_WhenItComes_ThenKeepsItStopsTheBannerAndSaysSo", () => {
    const { window, offer, told } = run(true);
    expect(window.mediInstall).toEqual({ prompt: null, installed: false, dismissed: false });
    const event = offer();
    expect(window.mediInstall?.prompt).toBe(event);
    expect(event.defaultPrevented).toBe(true);
    expect(told()).toBe(1);
  });

  it("GivenAnOfferOnADesktop_WhenItComes_ThenTheBrowsersOwnBannerStays", () => {
    expect(run(false).offer().defaultPrevented).toBe(false);
  });

  it.each([
    ["signed out", { signedIn: false, pathname: "/sign-in" }],
    ["on /welcome, which hides the footer", { pathname: "/welcome" }],
  ])("Given a phone %s, when the offer comes, then keeps it and the banner stays", (_, where) => {
    const { window, offer } = run(true, where);
    const event = offer();
    expect(event.defaultPrevented).toBe(false);
    expect(window.mediInstall?.prompt).toBe(event);
  });

  it("GivenAnInstall_WhenTheBrowserSaysSo_ThenDropsTheOfferAndANewOfferUndoesIt", () => {
    const { window, offer, told } = run(true);
    offer();
    window.dispatchEvent(new Event("appinstalled"));
    expect(window.mediInstall).toMatchObject({ prompt: null, installed: true });
    expect(told()).toBe(2);
    offer();
    expect(window.mediInstall?.installed).toBe(false);
  });
});
