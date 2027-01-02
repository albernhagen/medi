import { act, type ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { UnitSystem } from "../../lib/units";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import { SAVE_MESSAGES, type AlertChoices } from "./alerts";
import { AlertsView } from "./alerts-view";
import AlertsLoading from "./loading";
import NotificationsPage from "./page";

// The Alerts page (MEDI-585) from its entry point to a fake API that keeps what it is sent, on the
// stand-in for the DOM in fake-dom.ts.

const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));

const defaults: AlertChoices = {
  daily: { email: true, phone: false },
  danger: { email: false, phone: true, level: 4 },
  avalancheWarning: { email: false, phone: true },
  newForecast: { email: false, phone: false },
  snow: { email: false, phone: false, inches: 6 },
  weatherWarning: { email: false, phone: false },
  newVideo: { email: true, phone: false },
  forecastAfterEmail: { email: true, phone: false },
};
const DEFAULT_WORDS =
  "Email: morning summary, late avalanche forecasts, new Chris Tomer videos. Phone: danger 4 High or above, avalanche warnings";

const reply = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), { status, headers });

/** The fake API: areas a1, a2, … and their choices. `answer` runs instead of a PUT when set. */
let stored = new Map<string, { name: string; choices: AlertChoices }>();
let requests: string[] = [];
let answer: (() => Promise<Response>) | null = null;
let getFails = false;
let units: UnitSystem = "imperial";
const entry = (id: string) => ({ areaId: id, choices: stored.get(id)!.choices });
const api = async (url: string, init?: RequestInit): Promise<Response> => {
  const { pathname } = new URL(url);
  const method = init?.method ?? "GET";
  // The devices are tested in devices-section.test.tsx.
  if (pathname.startsWith("/push/")) return reply({ code: "not_configured" }, 503);
  requests.push(`${method} ${pathname}`);
  if (pathname === "/me") return reply({ email: "friend@example.com", units });
  if (method === "GET" && pathname === "/areas") {
    const areas = [...stored].map(([id, { name }]) => ({
      id,
      name,
      latitude: 39.1,
      longitude: -107.6,
      placeName: "",
      createdAt: "2026-12-26T09:00:00Z",
    }));
    return reply({ areas });
  }
  if (method === "PUT") {
    if (answer) return answer();
    const { choices } = JSON.parse(String(init?.body)) as { choices: AlertChoices };
    const id = /^\/areas\/([^/]+)\/alert-choices$/.exec(pathname)?.[1];
    for (const key of id ? [id] : stored.keys()) stored.get(key)!.choices = choices;
    return reply(id ? entry(id) : { areas: [...stored.keys()].map(entry) });
  }
  if (getFails) return reply({ code: "areas_unavailable" }, 503);
  return reply({ areas: [...stored.keys()].map(entry) });
};
const save = (...names: string[]) =>
  names.forEach((name, i) => stored.set(`a${i + 1}`, { name, choices: defaults }));

const pageFor = (query: Record<string, string> = {}) =>
  NotificationsPage({ searchParams: Promise.resolve(query) });
const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'");

let page: FakePage;
const mount = async (node: ReactNode) => {
  page = await mountOnFakeDom();
  await act(async () => page.root.render(node));
};
const open = async (query?: Record<string, string>) => mount(await pageFor(query));
type Input = FakeNode & { checked: boolean; value: string };
const within = (id: string) => page.container.all((n) => n.attributes.get("id") === id)[0]!;
const alertRow = (type: string, id = "a1") =>
  within(`alerts-${id}`).all(
    (n) => n.attributes.get("aria-labelledby") === `${type}-${id}-name`,
  )[0]!;
const box = (type: string, channel: "Email" | "Phone", id = "a1") =>
  alertRow(type, id)
    .all((n) => n.nodeName === "label" && n.textContent === channel)[0]!
    .all((n) => n.nodeName === "input")[0] as Input;
const tick = async (type: string, channel: "Email" | "Phone", id?: string) => {
  const target = box(type, channel, id);
  target.checked = !target.checked;
  await page.press(target);
};
const choose = async (type: string, value: string) => {
  const select = alertRow(type).all((n) => n.nodeName === "select")[0] as Input;
  // React reads the chosen option from the select, as the browser sets it.
  Object.defineProperty(select, "value", { value, configurable: true });
  await page.send("change", select);
};
const press = async (label: string) => {
  const found = page.container.all(
    (n) => n.nodeName === "button" && n.textContent.startsWith(label),
  );
  const shown = found.find((n) => {
    for (let at: FakeNode | null = n; at; at = at.parentNode) {
      if ((at as FakeNode & { hidden?: boolean }).hidden || at.attributes.has("hidden"))
        return false;
    }
    return true;
  });
  if (!shown) throw new Error(`no ${label}`);
  await page.press(shown);
};
const words = (id: string) => within(`alerts-words-${id}`).textContent;
const said = (role: "status" | "alert", id = "a1") =>
  within(`alerts-${id}`)
    .all((n) => n.attributes.get("role") === role)
    .map((n) => n.textContent)
    .join("");

beforeEach(() => {
  stored = new Map();
  requests = [];
  answer = null;
  getFails = false;
  units = "imperial";
  session.token = "token-1";
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
  vi.stubGlobal("fetch", vi.fn(api));
});
afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("opening the Alerts page", () => {
  it("GivenSavedAreas_WhenOpened_ThenEachShowsItsChoicesInWordsAndIsClosed", async () => {
    save("Mesa Lakes", "Red Mountain Pass");
    stored.get("a2")!.choices = { ...defaults, snow: { email: true, phone: false, inches: 10 } };
    const html = renderToStaticMarkup(await pageFor());
    const text = plain(html);
    expect(text).toContain(`Mesa Lakes${DEFAULT_WORDS}`);
    // The mark for sighted readers, the word for a screen reader.
    expect(text).toContain(
      "Email: morning summary, late avalanche forecasts, 10″ or more of snow in 24 hours, new Chris Tomer videos. Phone:",
    );
    expect(text).toContain("10 inches or more of snow in 24 hours, new Chris Tomer videos. Phone:");
    expect(html.match(/aria-expanded="false"/g)).toHaveLength(2);
    expect(requests.sort()).toEqual(["GET /areas", "GET /areas/alert-choices", "GET /me"]);
  });

  it("GivenAnyAreas_WhenOpened_ThenNoAlertIsSaidToBeComing", async () => {
    save("Mesa Lakes");
    const text = plain(renderToStaticMarkup(await pageFor()));
    expect(text).not.toContain("only in the morning");
    expect(text).toContain("Choose what Medi tells you about each area.");
    expect(text).not.toContain("are coming");
  });

  it("GivenAnAreaInTheAddress_WhenOpened_ThenItIsOpenWithEveryAlertAndInView", async () => {
    save("Mesa Lakes", "Red Mountain Pass");
    await open({ area: "a2" });
    const expanded = page.container
      .all((n) => n.attributes.has("aria-expanded"))
      .map((n) => n.attributes.get("aria-expanded"));
    expect(expanded).toEqual(["false", "true"]);
    expect(page.scrolls).toEqual([{ on: "alerts-a2", options: { block: "start" } }]);
    const names = within("alerts-a2")
      .all((n) => n.attributes.get("class") === "alert-choice-name")
      .map((n) => n.textContent);
    expect(names).toEqual([
      "Morning summary",
      "Avalanche danger at or above a level",
      "Avalanche warning",
      "New avalanche forecast",
      "Avalanche forecast after the morning email",
      "Snow in the next 24 hours",
      "Weather warning",
      "New Chris Tomer video",
    ]);
    expect(within("alerts-a2").all((n) => n.nodeName === "input")).toHaveLength(16);
  });

  it.each(["nope", "../x", ""])(
    "GivenAnAreaThatIsntTheirs (%s)_WhenOpened_ThenTheListShowsClosed",
    async (area) => {
      save("Mesa Lakes");
      const html = renderToStaticMarkup(await pageFor({ area }));
      expect(html).toContain('aria-expanded="false"');
      expect(html).not.toContain('aria-expanded="true"');
    },
  );

  it("GivenNoSavedAreas_WhenOpened_ThenSaysSoAndLinksToAddingOne", async () => {
    const html = renderToStaticMarkup(await pageFor());
    expect(plain(html)).toContain("No saved areas yetYou choose alerts for each saved area.");
    expect(html).toContain('href="/areas">Add an area</a>');
    expect(html).not.toContain("alerts-list");
  });

  it("GivenTheChoicesDontLoad_WhenOpened_ThenSaysSo", async () => {
    save("Mesa Lakes");
    getFails = true;
    expect(plain(renderToStaticMarkup(await pageFor()))).toContain("Your alerts didn't load");
  });

  it("GivenAnAreaWithNoChoicesInTheAnswer_WhenOpened_ThenItIsNotLeftOutQuietly", async () => {
    save("Mesa Lakes", "Skyway");
    vi.stubGlobal("fetch", async (url: string) =>
      url.endsWith("alert-choices") ? reply({ areas: [entry("a1")] }) : api(url),
    );
    expect(plain(renderToStaticMarkup(await pageFor()))).toContain("Your alerts didn't load");
  });

  it("GivenTheRateLimit_WhenOpened_ThenSaysWhenToTryAgain", async () => {
    vi.stubGlobal("fetch", async () =>
      reply({ code: "rate_limited" }, 429, { "Retry-After": "40" }),
    );
    expect(plain(renderToStaticMarkup(await pageFor()))).toContain("Try again in 40 seconds");
  });

  it.each([
    [{}, "/sign-in?next=%2Fnotifications"],
    [{ area: "a2" }, "/sign-in?next=%2Fnotifications%3Farea%3Da2"],
  ])("GivenNoSession_WhenOpenedAt %j_ThenGoesToSignInAndBack", async (query, address) => {
    session.token = null;
    await expect(pageFor(query)).rejects.toMatchObject({
      digest: expect.stringContaining(`;${address};`),
    });
  });

  it("GivenThePageIsLoading_ThenSaysSoAndThatItNeedsJavaScript", () => {
    const text = plain(renderToStaticMarkup(<AlertsLoading />));
    expect(text).toContain("Loading your alerts.");
    expect(text).toContain("Choosing alerts needs JavaScript.");
  });
});

describe("changing an alert", () => {
  it("GivenACheckboxIsPressed_ThenItIsSavedSaidSoAndStillThereAfterAReload", async () => {
    save("Mesa Lakes", "Skyway");
    await open({ area: "a1" });
    await tick("weatherWarning", "Email");
    expect(said("status")).toBe("Saved.");
    expect(words("a1")).toContain("weather warnings, new Chris Tomer videos. Phone:");
    await tick("danger", "Phone");
    expect(stored.get("a1")!.choices).toEqual({
      ...defaults,
      weatherWarning: { email: true, phone: false },
      danger: { email: false, phone: false, level: 4 },
    });
    expect(stored.get("a2")!.choices).toEqual(defaults);

    await open({ area: "a1" });
    expect(box("weatherWarning", "Email").checked).toBe(true);
    expect(box("danger", "Phone").checked).toBe(false);
  });

  it("GivenALevelAndAnAmountAreChosen_ThenBothAreSaved", async () => {
    save("Mesa Lakes");
    await open({ area: "a1" });
    await choose("danger", "3");
    await choose("snow", "12");
    expect(stored.get("a1")!.choices.danger.level).toBe(3);
    expect(stored.get("a1")!.choices.snow.inches).toBe(12);
    expect(words("a1")).toContain("danger 3 Considerable or above");
  });

  it("GivenTheSaveFails_ThenSaysSoAndShowsTheChoiceThatIsSaved", async () => {
    save("Mesa Lakes");
    await open({ area: "a1" });
    answer = async () => reply({ code: "areas_unavailable" }, 503);
    await tick("newForecast", "Email");
    expect(said("alert")).toBe(SAVE_MESSAGES.failed);
    expect(said("status")).toBe("");
    expect(box("newForecast", "Email").checked).toBe(false);
    expect(words("a1")).toBe(DEFAULT_WORDS);

    // The next save that works takes the message away.
    answer = null;
    await tick("newForecast", "Email");
    expect(said("alert")).toBe("");
    expect(said("status")).toBe("Saved.");
  });

  it("GivenTheSaveFailsAndAnotherTabChangedTheArea_ThenShowsThatTabsChoice", async () => {
    save("Mesa Lakes");
    await open({ area: "a1" });
    stored.get("a1")!.choices = { ...defaults, daily: { email: false, phone: false } };
    answer = async () => reply({}, 503);
    await tick("newForecast", "Email");
    expect(box("daily", "Email").checked).toBe(false);
    expect(box("newForecast", "Email").checked).toBe(false);
  });

  it("GivenNothingAnswers_ThenShowsTheLastSavedChoiceAndSaysItIsntConfirmed", async () => {
    save("Mesa Lakes");
    await open({ area: "a1" });
    await tick("weatherWarning", "Email");
    vi.stubGlobal("fetch", async () => {
      throw new TypeError("fetch failed");
    });
    await tick("newForecast", "Email");
    expect(said("alert")).toBe(SAVE_MESSAGES.unconfirmed);
    expect(box("weatherWarning", "Email").checked).toBe(true);
    expect(box("newForecast", "Email").checked).toBe(false);
  });

  it("GivenChangesWhileASaveRuns_ThenOnlyTheNewestIsSentNextAndNoneIsLost", async () => {
    save("Mesa Lakes");
    await open({ area: "a1" });
    let finish = () => {};
    answer = () =>
      new Promise((resolve) => {
        finish = () => resolve(reply({}, 503));
      });
    await tick("newForecast", "Email");
    expect(said("status")).toBe("Saving…");
    await tick("weatherWarning", "Email");
    await tick("weatherWarning", "Phone");
    requests = [];
    answer = null;
    await act(async () => finish());
    // The first save's failure is read back, then one save holds all three changes.
    expect(requests).toEqual(["GET /areas/alert-choices", "PUT /areas/a1/alert-choices"]);
    expect(stored.get("a1")!.choices).toEqual({
      ...defaults,
      newForecast: { email: true, phone: false },
      weatherWarning: { email: true, phone: true },
    });
    expect(box("newForecast", "Email").checked).toBe(true);
    expect(said("status")).toBe("Saved.");
    expect(said("alert")).toBe("");
  });
});

describe("choosing other units in the footer (MEDI-901)", () => {
  /** The page as Next.js draws it again under the one on screen, once the units are saved. */
  const loadAgain = async () => {
    const next = await pageFor({ area: "a1" });
    await act(async () => page.root.render(next));
  };
  const amounts = () =>
    alertRow("snow")
      .all((n) => n.nodeName === "option")
      .map((n) => n.textContent);

  it("GivenAnAccountOnMetric_WhenOpened_ThenTheAmountsReadInCentimetresAndStillSaveInches", async () => {
    units = "metric";
    save("Mesa Lakes");
    await open({ area: "a1" });
    expect(new Set(amounts()).size).toBe(36);
    expect(amounts().slice(0, 3)).toEqual(["3 cm", "5 cm", "8 cm"]);
    const [first] = alertRow("snow").all((n) => n.nodeName === "option");
    expect(first!.attributes.get("aria-label")).toBe("3 centimetres");
    await tick("snow", "Email");
    expect(words("a1")).toContain("15 cm or more of snow in 24 hours");
    await choose("snow", "12");
    expect(stored.get("a1")!.choices.snow).toEqual({ email: true, phone: false, inches: 12 });
  });

  it("GivenASaveStillRunning_WhenThePageIsDrawnInMetric_ThenNoChangeIsLost", async () => {
    save("Mesa Lakes");
    await open({ area: "a1" });
    let finish = () => {};
    const first = new Promise<void>((resolve) => (finish = resolve));
    answer = async () => {
      answer = null;
      await first;
      return reply(entry("a1"));
    };
    await tick("newForecast", "Email");
    await tick("weatherWarning", "Email");
    units = "metric";
    // The server's answer has neither change yet.
    await loadAgain();
    expect(amounts()[5]).toBe("15 cm");
    expect(box("weatherWarning", "Email").checked).toBe(true);
    await act(async () => finish());
    await tick("snow", "Phone");
    expect(stored.get("a1")!.choices).toEqual({
      ...defaults,
      newForecast: { email: true, phone: false },
      weatherWarning: { email: true, phone: false },
      snow: { email: false, phone: true, inches: 6 },
    });
  });

  it("GivenNoSaveRunning_WhenAnAreaWasChangedElsewhere_ThenTheNextChangeKeepsThatChange", async () => {
    save("Mesa Lakes");
    await open({ area: "a1" });
    await tick("newForecast", "Email");
    stored.get("a1")!.choices = {
      ...stored.get("a1")!.choices,
      avalancheWarning: { email: true, phone: true },
    };
    await loadAgain();
    expect(box("avalancheWarning", "Email").checked).toBe(true);
    await tick("weatherWarning", "Email");
    expect(stored.get("a1")!.choices.avalancheWarning).toEqual({ email: true, phone: true });
  });

  it("GivenASaveRunningOnOneArea_WhenAnotherWasChangedElsewhere_ThenThatOneShowsTheServersChoices", async () => {
    save("Mesa Lakes", "Skyway");
    await open({ area: "a1" });
    let finish = () => {};
    answer = () =>
      new Promise((resolve) => {
        finish = () => resolve(reply(entry("a1")));
      });
    await tick("newForecast", "Email");
    answer = null;
    stored.get("a2")!.choices = { ...defaults, weatherWarning: { email: true, phone: false } };
    await loadAgain();
    expect(words("a2")).toContain("weather warnings");
    expect(box("newForecast", "Email").checked).toBe(true);
    await act(async () => finish());
  });

  it("GivenAnAreaSavedElsewhereMeanwhile_WhenThePageIsDrawnAgain_ThenItStartsFromTheServersAnswer", async () => {
    save("Mesa Lakes");
    await open({ area: "a1" });
    save("Mesa Lakes", "Skyway");
    await loadAgain();
    expect(words("a2")).toContain("morning summary");
  });
});

describe("coming back with the browser's Back button", () => {
  // Next.js shows the page as the server first sent it, without asking the server again. That is
  // what AlertsView gave, so it runs once here. e2e/alerts-back.spec.ts does this in a browser.
  const opened = async () => {
    const view = await pageFor({ area: "a1" });
    const sent = AlertsView(view.props);
    await mount(sent);
    return {
      leave: () => act(async () => page.root.unmount()),
      back: () => mount(sent),
    };
  };

  it("GivenASavedChange_ThenItStillShowsAndTheNextSaveKeepsIt", async () => {
    save("Mesa Lakes");
    const { leave, back } = await opened();
    await tick("weatherWarning", "Phone");
    await leave();
    requests = [];
    await back();
    expect(requests).toEqual([]);
    expect(box("weatherWarning", "Phone").checked).toBe(true);
    expect(words("a1")).toContain("weather warnings");

    await tick("newForecast", "Email");
    expect(stored.get("a1")!.choices).toEqual({
      ...defaults,
      weatherWarning: { email: false, phone: true },
      newForecast: { email: true, phone: false },
    });
  });

  it("GivenTheSaveWasStillRunning_ThenThePageShowsHowItEnds", async () => {
    save("Mesa Lakes");
    const { leave, back } = await opened();
    let finish = () => {};
    answer = () =>
      new Promise((resolve) => {
        finish = () => resolve(reply({}, 503));
      });
    await tick("weatherWarning", "Phone");
    await leave();
    await back();
    expect(said("status")).toBe("Saving…");
    expect(box("weatherWarning", "Phone").checked).toBe(true);
    await act(async () => finish());
    expect(said("alert")).toBe(SAVE_MESSAGES.failed);
    expect(box("weatherWarning", "Phone").checked).toBe(false);
  });

  it("GivenEveryAreaWasSet_ThenEachStillShowsIt", async () => {
    save("Mesa Lakes", "Skyway");
    const { leave, back } = await opened();
    await tick("weatherWarning", "Phone");
    await press("Use these for all my areas");
    await press("Replace");
    await leave();
    await back();
    for (const id of ["a1", "a2"]) expect(words(id)).toContain("weather warnings");
  });
});

describe("Use these for all my areas", () => {
  const focused = () => (document.activeElement as unknown as FakeNode | null)?.textContent;

  it("GivenItIsConfirmed_ThenEveryAreaHasTheseChoices", async () => {
    save("Mesa Lakes", "Skyway", "Red Mountain Pass");
    await open({ area: "a1" });
    await tick("weatherWarning", "Email");
    await press("Use these for all my areas");
    // Asked first: nothing has changed yet, and the keyboard is on Cancel.
    expect(page.container.textContent).toContain(
      "Replace the alerts on your 2 other areas with these? This can't be undone.",
    );
    expect(focused()).toBe("Cancel");
    expect(stored.get("a2")!.choices).toEqual(defaults);

    await press("Replace");
    const now = { ...defaults, weatherWarning: { email: true, phone: false } };
    expect([...stored.values()].map((area) => area.choices)).toEqual([now, now, now]);
    for (const id of ["a1", "a2", "a3"]) expect(words(id)).toContain("weather warnings");
    expect(said("status")).toBe("Saved for all 3 areas.");
    expect(focused()).toBe("Use these for all my areas");
  });

  it.each(["Cancel", "Escape"])("Given %s_ThenNothingIsSent", async (way) => {
    save("Mesa Lakes", "Skyway");
    await open({ area: "a1" });
    await press("Use these for all my areas");
    expect(page.container.textContent).toContain(
      "Replace the alerts on your other area with these?",
    );
    requests = [];
    if (way === "Cancel") await press("Cancel");
    else {
      const cancel = page.container.all(
        (n) => n.textContent === "Cancel" && n.nodeName === "button",
      );
      await page.send("keydown", cancel[0]!, { key: "Escape" });
    }
    expect(requests).toEqual([]);
    expect(focused()).toBe("Use these for all my areas");
  });

  it("GivenItFails_ThenSaysSoAndEveryAreaShowsWhatItHas", async () => {
    save("Mesa Lakes", "Skyway");
    await open({ area: "a1" });
    await tick("weatherWarning", "Email");
    await press("Use these for all my areas");
    answer = async () => reply({}, 503);
    await press("Replace");
    expect(said("alert")).toBe(SAVE_MESSAGES.failed);
    expect(words("a1")).toContain("weather warnings");
    expect(words("a2")).toBe(DEFAULT_WORDS);
  });

  it("GivenOneArea_ThenThereIsNothingToCopyTo", async () => {
    save("Mesa Lakes");
    await open({ area: "a1" });
    expect(page.container.textContent).not.toContain("Use these for all my areas");
  });
});
