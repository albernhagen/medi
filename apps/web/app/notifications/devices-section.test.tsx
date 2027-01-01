import { createHash } from "node:crypto";
import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import { STANDALONE_QUERY } from "../shell/install";
import { SignOutForm } from "../sign-in/sign-out-form";
import { KeepDevice } from "./keep-device";
import NotificationsPage from "./page";
import { DEVICE_KEY } from "./this-device";
import {
  addDeviceAction,
  loadDevicesAction,
  removeDeviceAction,
  testDeviceAction,
} from "./device-actions";

// Turning on notifications (MEDI-588), from the Alerts page and the layout's check through the
// server actions to a fake API, on a stand-in for the browser's permission, service worker and push.

const session = vi.hoisted(() => ({ token: null as string | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));

const KEY = "A".repeat(87);
const OTHER_KEY = "B".repeat(86) + "A";
const IPHONE =
  "Mozilla/5.0 (iPhone; CPU iPhone OS 18_5 like Mac OS X) Version/18.5 Mobile/15E148 Safari/604.1";
const ANDROID = "Mozilla/5.0 (Linux; Android 10; K) Chrome/141.0.0.0 Mobile Safari/537.36";

const idOf = (endpoint: string) => createHash("sha256").update(endpoint).digest("hex");
const signIn = (user: string) => {
  const payload = Buffer.from(JSON.stringify({ sub: user })).toString("base64url");
  session.token = `x.${payload}.x`;
};
const userOf = (init?: RequestInit) => {
  const { authorization } = init!.headers as Record<string, string>;
  const payload = Buffer.from(authorization!.split(".")[1]!, "base64url").toString();
  return (JSON.parse(payload) as { sub: string }).sub;
};

/** The fake API: each person's devices, what it was asked, and a failure to give instead. */
type Stored = { id: string; label: string; createdAt: string };
let stored: Map<string, Stored[]>;
let requests: string[];
let key: string;
let fail: { on: string; status: number; code: string } | null;
const mine = (user = "ann") => stored.get(user) ?? [];
const reply = (body: unknown, status = 200) =>
  new Response(status === 204 ? null : JSON.stringify(body), { status });
const api = async (url: string, init?: RequestInit): Promise<Response> => {
  const { pathname } = new URL(url);
  const request = `${init?.method ?? "GET"} ${pathname}`;
  const user = userOf(init);
  if (!pathname.startsWith("/push/")) {
    const area = { id: "a1", name: "Mesa Lakes", latitude: 39, longitude: -107, placeName: "" };
    const off = { email: false, phone: false };
    const choices = {
      daily: off,
      danger: { ...off, level: 4 },
      avalancheWarning: off,
      newForecast: off,
      snow: { ...off, inches: 6 },
      weatherWarning: off,
      newVideo: { email: true, phone: false },
      forecastAfterEmail: { email: true, phone: false },
    };
    return pathname === "/areas"
      ? reply({ areas: [{ ...area, createdAt: "2026-12-26T09:00:00Z" }] })
      : reply({ areas: [{ areaId: "a1", choices }] });
  }
  requests.push(request);
  if (fail && request.startsWith(fail.on)) return reply({ code: fail.code }, fail.status);
  if (request === "GET /push/key") return reply({ publicKey: key });
  if (request === "GET /push/devices") return reply({ devices: mine(user) });
  if (request === "POST /push/devices") {
    const { endpoint, label } = JSON.parse(String(init?.body)) as Record<string, string>;
    const device = { id: idOf(endpoint!), label: label!, createdAt: "2026-12-31T18:00:00Z" };
    stored.set(user, [...mine(user).filter(({ id }) => id !== device.id), device]);
    return reply(device, 201);
  }
  const id = pathname.split("/")[3]!;
  if (!mine(user).some((device) => device.id === id)) return reply({ code: "not_found" }, 404);
  if (init?.method === "DELETE") {
    stored.set(
      user,
      mine(user).filter((device) => device.id !== id),
    );
  }
  return reply(null, 204);
};

/** The fake browser: one push subscription at a time, each with a new address. */
interface FakeSubscription {
  endpoint: string;
  options: { applicationServerKey: ArrayBuffer };
  toJSON: () => object;
  unsubscribe: () => Promise<boolean>;
}
const browser = {
  subscription: null as FakeSubscription | null,
  permission: "default" as "default" | "denied" | "granted",
  /** What the person answers when asked. */
  answer: "granted" as "default" | "denied" | "granted",
  asked: 0,
  made: 0,
  registered: [] as string[],
  subscribeFails: false,
  registerFails: false,
};
const pushManager = {
  getSubscription: async () => browser.subscription,
  subscribe: async (options: { userVisibleOnly: boolean; applicationServerKey: string }) => {
    expect(options.userVisibleOnly).toBe(true);
    if (browser.subscribeFails) throw new DOMException("push service error", "AbortError");
    browser.made += 1;
    const endpoint = `https://web.push.apple.com/Q${browser.made}`;
    const bytes = new Uint8Array(Buffer.from(options.applicationServerKey, "base64url"));
    browser.subscription = {
      endpoint,
      options: { applicationServerKey: bytes.buffer },
      toJSON: () => ({ endpoint, expirationTime: null, keys: { p256dh: "p", auth: "a" } }),
      unsubscribe: async () => {
        browser.subscription = null;
        return true;
      },
    };
    return browser.subscription;
  },
};
const registration = { pushManager };
const serviceWorker = {
  register: async (script: string) => {
    if (browser.registerFails) throw new TypeError("the script didn't load");
    browser.registered.push(script);
    return registration;
  },
  getRegistration: async () => (browser.made ? registration : undefined),
  ready: Promise.resolve(registration),
};

let page: FakePage;
let storage: Map<string, string>;
let standalone: boolean;

/** Puts Medi on a device. An iPhone's Safari has no push outside the home screen. */
function device(userAgent: string, supported = true) {
  vi.stubGlobal("navigator", {
    userAgent,
    maxTouchPoints: 5,
    ...(supported ? { serviceWorker } : {}),
  });
  if (!supported) return;
  vi.stubGlobal("PushManager", class {});
  vi.stubGlobal("Notification", {
    get permission() {
      return browser.permission;
    },
    requestPermission: async () => {
      browser.asked += 1;
      browser.permission = browser.answer;
      return browser.answer;
    },
  });
}

beforeEach(async () => {
  stored = new Map();
  requests = [];
  key = KEY;
  fail = null;
  Object.assign(browser, {
    subscription: null,
    permission: "default",
    answer: "granted",
    asked: 0,
    made: 0,
    registered: [],
    subscribeFails: false,
    registerFails: false,
  });
  signIn("ann");
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
  await startBrowser();
  device(ANDROID);
});
afterEach(async () => {
  await act(async () => page.root.unmount());
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

async function startBrowser() {
  page = await mountOnFakeDom();
  storage = new Map();
  standalone = false;
  vi.stubGlobal("fetch", api);
  vi.stubGlobal("localStorage", {
    getItem: (name: string) => storage.get(name) ?? null,
    setItem: (name: string, value: string) => storage.set(name, value),
    removeItem: (name: string) => storage.delete(name),
  });
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: query === STANDALONE_QUERY && standalone,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
}

const actions = {
  load: loadDevicesAction,
  add: addDeviceAction,
  remove: removeDeviceAction,
  test: testDeviceAction,
};
/** Hashing an endpoint takes the browser a moment outside React's own queue. */
const settle = () => act(() => new Promise((resolve) => setTimeout(resolve, 20)));
const openAlerts = async () => {
  const view = await NotificationsPage({ searchParams: Promise.resolve({ area: "a1" }) });
  await act(async () => page.root.render(view));
  await settle();
};
/** Any other page: only the layout's check runs. */
const openMedi = async () => {
  await act(async () => page.root.render(<KeepDevice key={Math.random()} actions={actions} />));
  await settle();
};
const text = () => page.container.textContent;
const buttons = (label: string) =>
  page.container.all((n) => n.nodeName === "button" && n.textContent === label);
const press = async (label: string, at = 0) => {
  const found = buttons(label)[at];
  if (!found) throw new Error(`no button ${label} in: ${text()}`);
  await page.press(found);
  await settle();
};
const said = (role: "status" | "alert") =>
  page.container
    .all((n) => n.attributes.get("class") === "devices-note")[0]!
    .all((n) => n.attributes.get("role") === role)
    .map((n) => n.textContent)
    .join("");
const rows = () =>
  (
    page.container.all((n) => n.attributes.get("class") === "devices-list")[0]?.childNodes ?? []
  ).map((row) => row.all((n) => n.attributes.get("class") === "devices-name")[0]!.textContent);
const TURN_ON = "Turn on notifications";
const turnOnHere = async () => {
  await openAlerts();
  await press(TURN_ON);
};
const HINT = "turn on notifications on a phone first.";

describe("turning on notifications", () => {
  it("GivenADevice_WhenThePersonTurnsThemOnAndAllowsIt_ThenItIsListedAndATestIsSent", async () => {
    await openAlerts();
    // Nothing is asked of the browser until the tap.
    expect([browser.asked, browser.made, browser.registered]).toEqual([0, 0, []]);
    expect(text()).toContain(HINT);

    await press(TURN_ON);
    expect(browser.registered).toEqual(["/sw.js"]);
    expect(mine().map(({ label }) => label)).toEqual(["Chrome on Android"]);
    expect(rows()).toEqual(["Chrome on Android (this device)"]);
    expect(text()).toContain("Added Dec 31, 2026");
    expect(said("status")).toBe("Notifications are on. Send a test to see one.");
    expect(text()).not.toContain(HINT);

    await press("Send a test");
    expect(requests.at(-1)).toBe(`POST /push/devices/${mine()[0]!.id}/test`);
    expect(said("status")).toContain("Sent.");
  });

  it("GivenThePersonSaysNo_ThenSaysWhereToChangeItAndSignsNothingUp", async () => {
    browser.answer = "denied";
    await turnOnHere();
    expect(text()).toContain("Notifications from Medi are blocked on this device");
    expect(text()).toContain("Permissions, then Notifications");
    expect(buttons(TURN_ON)).toHaveLength(0);
    expect(browser.made).toBe(0);

    // They change it in the settings and come back.
    browser.permission = "granted";
    await page.sendWindow("focus");
    expect(buttons(TURN_ON)).toHaveLength(1);
  });

  it("GivenThePersonClosesTheQuestion_ThenTheButtonStaysAndSaysWhatToChoose", async () => {
    browser.answer = "default";
    await turnOnHere();
    expect(said("alert")).toContain("choose Allow");
    expect(buttons(TURN_ON)).toHaveLength(1);
  });

  it("GivenTheBrowserOrTheApiFails_ThenSaysSoAndItIsStillOff", async () => {
    browser.subscribeFails = true;
    await turnOnHere();
    expect(said("alert")).toContain("This browser couldn't turn on notifications.");
    browser.subscribeFails = false;
    fail = { on: "POST /push/devices", status: 409, code: "device_limit" };
    await press(TURN_ON);
    expect(said("alert")).toContain("You have 10 devices, the most allowed.");
    expect(storage.has(DEVICE_KEY)).toBe(false);
    expect(buttons(TURN_ON)).toHaveLength(1);
  });

  it("GivenAnEarlierSubscription_WhenTurnedOn_ThenANewOneIsMade", async () => {
    // Someone else's, say: sharing it would send their notifications here too.
    await pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: KEY });
    const { endpoint } = browser.subscription!;
    await turnOnHere();
    expect(browser.subscription!.endpoint).not.toBe(endpoint);
    expect(mine().map(({ id }) => id)).toEqual([idOf(browser.subscription!.endpoint)]);
  });
});

describe("turning on again", () => {
  it("GivenTheBrowserForgotThePermission_WhenTurnedOnAgain_ThenTheOldEntryIsReplaced", async () => {
    await turnOnHere();
    const [before] = mine();
    Object.assign(browser, { subscription: null, permission: "default" });
    await openMedi();
    await turnOnHere();
    expect(rows()).toEqual(["Chrome on Android (this device)"]);
    expect(mine()).toHaveLength(1);
    expect(mine()[0]!.id).not.toBe(before!.id);
  });
});

describe("a device that can't have them", () => {
  it("GivenSafariOnAnIPhone_ThenShowsTheStepsAndNoButton", async () => {
    device(IPHONE, false);
    await openAlerts();
    expect(text()).toContain("Press Share , then Add to Home Screen.");
    expect(text()).toContain("Open Medi from its new icon and sign in.");
    expect(buttons(TURN_ON)).toHaveLength(0);
  });

  it("GivenMediFromTheHomeScreenOfAnIPhone_ThenShowsTheButton", async () => {
    device(IPHONE);
    standalone = true;
    await openAlerts();
    expect(text()).not.toContain("Add to Home Screen");
    await press(TURN_ON);
    expect(rows()).toEqual(["iPhone (this device)"]);
  });

  it.each([
    [IPHONE.replace("18_5", "16_3"), "Notifications need iOS 16.4 or later."],
    [ANDROID, "This browser can't show notifications."],
  ])("GivenNoSupport (%s)_ThenSaysWhatToDo", async (userAgent, words) => {
    device(userAgent, false);
    await openAlerts();
    expect(text()).toContain(words);
    expect(buttons(TURN_ON)).toHaveLength(0);
  });

  it.each([
    ["not_configured", "Phone notifications aren't set up on this server yet."],
    ["push_unavailable", "Medi couldn't reach your notification settings."],
  ])("GivenTheApiAnswers503 %s_ThenSaysSoWithNoButtonAndNoHint", async (code, words) => {
    fail = { on: "GET /push/", status: 503, code };
    await openAlerts();
    expect(text()).toContain(words);
    expect(buttons(TURN_ON)).toHaveLength(0);
    expect(text()).not.toContain(HINT);
    // The person's alerts are still there.
    expect(text()).toContain("Mesa Lakes");
  });
});

describe("the list of devices", () => {
  const laptop = { id: "f".repeat(64), label: "Safari on Mac", createdAt: "2026-12-30T18:00:00Z" };

  it("GivenThisDevice_WhenRemoved_ThenTheApiAndTheBrowserBothLetGo", async () => {
    stored.set("ann", [laptop]);
    await turnOnHere();
    await press("Remove Chrome on Android (this device)");
    // It asks first.
    expect(mine()).toHaveLength(2);
    await press("Remove");
    expect(mine()).toEqual([laptop]);
    expect(browser.subscription).toBeNull();
    expect(storage.has(DEVICE_KEY)).toBe(false);
    expect(rows()).toEqual(["Safari on Mac"]);
    expect(buttons(TURN_ON)).toHaveLength(1);
  });

  it("GivenAnotherDevice_WhenRemoved_ThenThisOneStaysOn", async () => {
    stored.set("ann", [laptop]);
    await turnOnHere();
    await press("Remove Safari on Mac");
    await press("Cancel");
    expect(mine()).toHaveLength(2);
    await press("Remove Safari on Mac");
    await press("Remove");
    expect(rows()).toEqual(["Chrome on Android (this device)"]);
    expect(browser.subscription).not.toBeNull();
  });

  it("GivenARemovalThatFails_ThenTheDeviceStaysAndSaysSo", async () => {
    await turnOnHere();
    fail = { on: "DELETE", status: 503, code: "push_unavailable" };
    await press("Remove Chrome on Android (this device)");
    await press("Remove");
    expect(rows()).toHaveLength(1);
    expect(said("alert")).toContain("Medi couldn't reach your notification settings.");
    expect(browser.subscription).not.toBeNull();
  });

  it("GivenThePushServerLetGoOfThisDevice_WhenTested_ThenItIsOffAndCanBeTurnedOnAgain", async () => {
    await turnOnHere();
    fail = { on: "POST /push/devices/", status: 410, code: "device_gone" };
    await press("Send a test");
    expect(said("alert")).toBe("This device had stopped taking notifications. Turn them on again.");
    expect(rows()).toEqual([]);
    await press(TURN_ON);
    expect(rows()).toEqual(["Chrome on Android (this device)"]);
  });
});

describe("keeping the sign-up fresh", () => {
  it("GivenNotificationsWereNeverTurnedOnHere_WhenAPageOpens_ThenNothingIsAsked", async () => {
    browser.permission = "granted";
    await openMedi();
    expect(requests).toEqual([]);
  });

  it("GivenNothingChanged_WhenAPageOpens_ThenNothingIsSentAgain", async () => {
    await turnOnHere();
    requests = [];
    await openMedi();
    expect(requests.sort()).toEqual(["GET /push/devices", "GET /push/key"]);
    expect(browser.made).toBe(1);
  });

  it.each([
    ["dropped it", () => (browser.subscription = null)],
    [
      "changed it",
      () => pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: KEY }),
    ],
    ["has it for a key Medi replaced", () => (key = OTHER_KEY)],
  ])("GivenTheBrowser %s_WhenAPageOpens_ThenTheApiGetsANewOneForTheOld", async (_name, change) => {
    await turnOnHere();
    const [before] = mine();
    await change();
    await openMedi();
    const [after, ...others] = mine();
    expect(others).toEqual([]);
    expect(after!.id).not.toBe(before!.id);
    expect(after!.id).toBe(idOf(browser.subscription!.endpoint));
    // And only once.
    const { made } = browser;
    await openMedi();
    expect(browser.made).toBe(made);
  });

  it("GivenTheApiAlsoDeletedTheDroppedOne_WhenAPageOpens_ThenItSignsUpAgain", async () => {
    await turnOnHere();
    browser.subscription = null;
    stored.clear();
    await openMedi();
    expect(mine()).toHaveLength(1);
  });

  it("GivenTheNewSignUpFails_WhenAPageOpensLater_ThenItTriesAgain", async () => {
    await turnOnHere();
    browser.subscription = null;
    fail = { on: "POST /push/devices", status: 503, code: "push_unavailable" };
    await openMedi();
    expect(mine()).toEqual([]);
    fail = null;
    await openMedi();
    expect(mine()).toHaveLength(1);
  });

  it.each([
    [
      "ending the old one",
      () => {
        const { unsubscribe } = browser.subscription!;
        browser.subscription!.unsubscribe = async () => {
          browser.subscription!.unsubscribe = unsubscribe;
          throw new DOMException("storage error", "AbortError");
        };
      },
    ],
    ["loading the worker", () => (browser.registerFails = true)],
    ["making the new one", () => (browser.subscribeFails = true)],
  ])(
    "GivenAReplacedKeyAndAFailure %s_WhenAPageOpensLater_ThenItTriesAgain",
    async (_name, stop) => {
      await turnOnHere();
      const [before] = mine();
      key = OTHER_KEY;
      stop();
      await openMedi();
      expect(browser.made).toBe(1);
      Object.assign(browser, { registerFails: false, subscribeFails: false });
      await openMedi();
      expect(mine().map(({ id }) => id)).toEqual([idOf(browser.subscription!.endpoint)]);
      expect(mine()[0]!.id).not.toBe(before!.id);
    },
  );

  it("GivenAReplacedKey_WhenTheOldEntryIsRemoved_ThenTheBrowserHasAlreadyEndedItsOwn", async () => {
    // The page can close while the API answers. What the browser still has then decides whether the
    // next page load tries again.
    await turnOnHere();
    key = OTHER_KEY;
    const during: unknown[] = [];
    vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
      if (init?.method === "DELETE") during.push(browser.subscription);
      return api(url, init);
    });
    await openMedi();
    expect(during).toEqual([null]);
  });

  it("GivenPermissionWasTakenBack_WhenAPageOpens_ThenItNeitherAsksNorSignsUp", async () => {
    await turnOnHere();
    Object.assign(browser, { subscription: null, permission: "denied", asked: 0 });
    await openMedi();
    expect([browser.asked, browser.made]).toEqual([0, 1]);
  });

  it("GivenItWasRemovedFromAnotherDevice_WhenAPageOpens_ThenItStaysOff", async () => {
    await turnOnHere();
    stored.clear();
    await openMedi();
    await openAlerts();
    expect(mine()).toEqual([]);
    expect(buttons(TURN_ON)).toHaveLength(1);
  });

  it("GivenTheListCantBeRead_WhenAPageOpens_ThenNothingChanges", async () => {
    await turnOnHere();
    fail = { on: "GET /push/", status: 503, code: "push_unavailable" };
    await openMedi();
    expect(browser.subscription).not.toBeNull();
    expect(storage.has(DEVICE_KEY)).toBe(true);
  });

  it("GivenAnotherPersonSignsIn_WhenAPageOpens_ThenTheFirstPersonsAreEndedAndTheirsStayOff", async () => {
    await turnOnHere();
    signIn("ben");
    await openMedi();
    // The push server refuses the ended address, whatever the API still has.
    expect(browser.subscription).toBeNull();
    expect(mine("ben")).toEqual([]);
    expect(storage.has(DEVICE_KEY)).toBe(false);
  });
});

describe("signing out", () => {
  const signOutHere = async (signOut: (form: FormData) => void) => {
    // The browser gives the form's fields as they are when it is sent.
    vi.stubGlobal(
      "FormData",
      class {
        value: string;
        constructor(form: FakeNode) {
          const input = form.all((n) => n.nodeName === "input")[0] as FakeNode & { value: string };
          this.value = input.value;
        }
        get(name: string) {
          return name === "device" ? this.value : null;
        }
      },
    );
    await act(async () => page.root.render(<SignOutForm signOut={signOut} />));
    await page.submit(page.container.all((n) => n.nodeName === "form")[0]!);
    await settle();
  };

  it("GivenNotificationsAreOn_ThenTheActionGetsTheDeviceAndTheBrowserEndsItsSubscription", async () => {
    await turnOnHere();
    const sent: unknown[] = [];
    await signOutHere((form) => void sent.push(form.get("device")));
    expect(sent).toEqual([mine()[0]!.id]);
    expect(browser.subscription).toBeNull();
    expect(storage.has(DEVICE_KEY)).toBe(false);
  });

  it("GivenNotificationsAreOff_ThenTheActionGetsNoDevice", async () => {
    const sent: unknown[] = [];
    await signOutHere((form) => void sent.push(form.get("device")));
    expect(sent).toEqual([""]);
  });
});
