import { act } from "react";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
import type { CaicAccess, InviteOutcome } from "../invites/invites";
import { InvitesView } from "../invites/invites-view";
import InvitesPage, { generateMetadata as invitesMetadata } from "../invites/page";
import { signInRedirect } from "../sign-in/session";
import { isOwner } from "./load";
import AdminPage, { generateMetadata as adminMetadata } from "./page";

const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
const owner = () => reply({ uid: "u", email: "owner@example.com", owner: true });
const other = () => reply({ uid: "u", email: "friend@example.com" });
const list = () =>
  reply({
    people: [
      { email: "before@example.com", notUsedYet: false, caicDiscussion: "off" },
      { email: "friend@example.com", notUsedYet: true, caicDiscussion: "on" },
      {
        email: "owner@example.com",
        lastUsedOn: "2026-12-31",
        notUsedYet: false,
        caicDiscussion: "setting",
      },
    ],
    emails: ["before@example.com", "friend@example.com", "owner@example.com"],
    owner: "owner@example.com",
  });

const status = () =>
  reply({
    jobs: [
      { job: "morning_email", state: "worked", finishedAt: "2026-12-31T14:30:12Z", late: false },
      { job: "forecast_check", state: "failed", finishedAt: "2026-12-31T14:50:00Z", late: false },
      { job: "tomer_video", state: "no_record", late: false },
    ],
    caps: [
      { name: "open_meteo_site", limit: 8000, used: 1234, reached: false },
      { name: "open_meteo_email", limit: 1500, used: 1495, reached: true },
      { name: "claude", limit: 40, reached: false },
      { name: "welcome_emails", limit: 20, used: 0, reached: false },
    ],
    dayEndsAt: "2027-01-01T00:00:00Z",
  });

/**
 * A fake API: GET /me answers as `me`, GET /invites as `invites`, GET /admin/status as `state`. Returns
 * the paths asked.
 */
function stubApi(
  me: () => Promise<Response>,
  invites: () => Promise<Response> = list,
  state: () => Promise<Response> = status,
) {
  const asked: string[] = [];
  vi.stubGlobal("fetch", (url: string) => {
    const path = new URL(url).pathname;
    asked.push(path);
    if (path === "/me") return me();
    return path === "/admin/status" ? state() : invites();
  });
  return asked;
}

const digest = (error: unknown) => String((error as { digest?: unknown }).digest ?? "");
const thrown = (run: () => Promise<unknown>) =>
  run().then(
    () => {
      throw new Error("the page rendered");
    },
    (error: unknown) => digest(error),
  );
/** The page as streamed, with every section in place. */
const streamed = async (page: () => Promise<React.ReactNode>) => {
  const { prelude } = await prerender(await page());
  return new Response(prelude).text();
};
const plain = (html: string) => html.split(/<[^>]*>/).join("");

/** What the CAIC switch says it turns on. */
const CAIC_SHOWS = "CAIC's full Regional Discussion and Colorado's reported avalanches";

const PAGES = [
  ["/admin", AdminPage],
  ["/invites", InvitesPage],
] as const;

beforeEach(() => {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
});
afterEach(() => {
  session.token = "token-1";
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("AdminPage", () => {
  it("GivenTheOwner_WhenOpened_ThenShowsAdminWithTheInvitesSectionAndItsList", async () => {
    stubApi(owner);
    const html = await streamed(AdminPage);
    expect(html).toMatch(/<h1>Admin<\/h1>/);
    expect(html).toMatch(/<h2 id="admin-invites">Invites<\/h2>/);
    expect(html).toMatch(/<h3 tabindex="-1">Invited<\/h3>/);
    expect(html.match(/<main/g)).toHaveLength(1);
    const text = plain(html);
    expect(text).toContain("3 people are invited. Days are in UTC.");
    expect(text).toContain(
      "before@example.comNo record yet of when they last used MediCAIC&#x27;s full Regional Discussion and Colorado&#x27;s reported avalanches for before@example.com: off",
    );
    expect(text).toContain(
      "friend@example.comHasn&#x27;t used Medi yetCAIC&#x27;s full Regional Discussion and Colorado&#x27;s reported avalanches for friend@example.com: on",
    );
    expect(html.match(/role="switch"/g)).toHaveLength(2);
    expect(text).toContain("Send welcome again to friend@example.com");
    expect(text).toContain("Remove friend@example.com");
    expect(text).toContain(
      "owner@example.comLast used Medi Dec 31, 2026CAIC&#x27;s full Regional Discussion and Colorado&#x27;s reported avalanches: on. The server&#x27;s settings decide this.This is you.",
    );
    expect(text).not.toContain("Remove owner@example.com");
  });

  it.each([
    ["only emails, as before this field", { emails: ["friend@example.com"] }],
    [
      "a day that isn't one",
      { people: [{ email: "friend@example.com", lastUsedOn: "2026-13-40" }] },
    ],
  ])("GivenTheApiSends %s_WhenOpened_ThenThePersonShowsWithNoRecord", async (_name, body) => {
    stubApi(owner, () => reply({ ...body, owner: "owner@example.com" }));
    const text = plain(await streamed(AdminPage));
    expect(text).toContain("1 person is invited.");
    expect(text).toContain("friend@example.comNo record yet");
    // An API that doesn't say who reads CAIC's text: the page claims nothing.
    expect(text).not.toContain("CAIC");
  });

  it.each([
    ["503", () => reply({ code: "invites_unavailable" }, 503)],
    ["an odd list", () => reply({ emails: [3], owner: "owner@example.com" })],
    ["an odd person", () => reply({ people: [{ email: 3 }], owner: "owner@example.com" })],
    ["no owner", () => reply({ emails: [] })],
    ["not_owner", () => reply({ code: "not_owner" }, 403)],
  ])(
    "GivenTheListAnswers %s_WhenTheOwnerOpens_ThenOnlyTheSectionSaysItDidntLoad",
    async (_name, invites) => {
      stubApi(owner, invites);
      const html = await streamed(AdminPage);
      expect(html).toContain("<h1>Admin</h1>");
      expect(html).toContain(">Invites</h2>");
      expect(plain(html)).toContain("The invite list didn&#x27;t load.");
    },
  );
});

describe("the Status section", () => {
  /** Each line's text, by its label. */
  const lines = (html: string) =>
    Object.fromEntries(
      [
        ...html.matchAll(
          /<p class="status-name">(.*?)<\/p><p class="muted status-text">(.*?)<\/p>/g,
        ),
      ].map(([, label = "", text = ""]) => [
        plain(label).replaceAll("&#x27;", "'"),
        plain(text).replaceAll("&#x27;", "'").trim(),
      ]),
    );

  it("GivenTheOwner_WhenOpened_ThenSaysEachJobAndCapInWordsAfterTheInvites", async () => {
    stubApi(owner);
    const html = await streamed(AdminPage);
    expect(html.indexOf('id="admin-status"')).toBeGreaterThan(html.indexOf('id="admin-invites"'));
    expect(lines(html)).toEqual({
      "Morning email": "Worked. Finished Thu, Dec 31, 7:30 AM MST.",
      "Forecast check":
        "Failed. Finished Thu, Dec 31, 7:50 AM MST. The job's next run tries again.",
      "Chris Tomer's video": "No record yet. It shows here after the job's next run.",
      "Open-Meteo, for the site": "1,234 of 8,000 calls used.",
      "Open-Meteo, for the morning email":
        "1,495 of 1,500 calls used. Cap reached. No new forecasts for the email until midnight UTC.",
      Claude: "Unknown. This line didn't load. Reload the page in a few minutes.",
      "Welcome emails": "0 of 20 emails used.",
    });
    expect(plain(html)).toContain("The day ends at midnight UTC (Thu, Dec 31, 5:00 PM MST).");
  });

  it.each([
    [
      "written and refused ones",
      {
        publishedAt: "2026-12-31T17:06:00Z",
        written: 4,
        refused: [{ rule: "takeaway: an amount that is not in the transcript", counties: 1 }],
      },
      "Newest video: Thu, Dec 31, 10:06 AM MST. Areas in 4 counties have a summary of it. Refused for areas in 1 county: takeaway: an amount that is not in the transcript.",
    ],
    ["no video", { written: 0, refused: [] }, "No video is stored yet."],
    ["none of it", undefined, "How many areas have a summary of the newest video didn't load."],
    [
      "an odd part",
      { publishedAt: "2026-12-31T17:06:00Z", written: 4, refused: [{ rule: 3 }] },
      "How many areas have a summary of the newest video didn't load.",
    ],
  ])(
    "GivenTheApiSends %s_WhenOpened_ThenTheVideoJobsLineSaysHowFarItsSummariesAre (MEDI-907)",
    async (_name, tomerVideo, said) => {
      stubApi(owner, list, () => reply({ jobs: [], caps: [], tomerVideo }));
      const line = (await streamed(AdminPage))
        .split("<li>")
        .find((li) => li.includes("Chris Tomer&#x27;s video"));
      expect(plain(line!).replaceAll("&#x27;", "'")).toContain(said);
    },
  );

  const withCandidates = (candidates: unknown) => () => reply({ jobs: [], caps: [], candidates });
  const bowl = { name: "Secret Bowl", latitude: 37.9, longitude: -107.71, users: 3 };

  it("GivenSharedSpots_WhenOpened_ThenListsEachWithItsUsersPointAndElevation", async () => {
    const rows = [
      { ...bowl, elevationFeet: 11200 },
      { name: "The Shoulder", latitude: 39.5, longitude: -106.1, users: 2 },
    ];
    stubApi(owner, list, withCandidates(rows));
    const html = await streamed(AdminPage);
    expect(plain(html)).toContain("Candidates for official places");
    expect(lines(html)).toMatchObject({
      "Secret Bowl": "3 users. At 37.90, -107.71, about 11,200 ft.",
      "The Shoulder": "2 users. At 39.50, -106.10.",
    });
    expect(html.indexOf("Secret Bowl")).toBeLessThan(html.indexOf("The Shoulder"));
  });

  it.each([
    [
      "no shared spot",
      [],
      "None yet. No two users have custom places within 1 mile of each other.",
    ],
    ["no list", undefined, "The candidates didn&#x27;t load."],
    ["an odd row", [{ ...bowl, users: "3" }], "The candidates didn&#x27;t load."],
  ])("GivenTheApiSends %s_WhenOpened_ThenSaysSo", async (_name, candidates, said) => {
    stubApi(owner, list, withCandidates(candidates));
    const html = await streamed(AdminPage);
    expect(plain(html)).toContain(said);
    expect(plain(html)).not.toContain("Secret Bowl");
  });

  it.each([
    ["worked", "The last one worked and finished Tue, Dec 29, 7:30 AM MST."],
    ["failed", "The last one failed and finished Tue, Dec 29, 7:30 AM MST."],
  ])("GivenALateJobThat %s_WhenOpened_ThenSaysItIsLate", async (state, last) => {
    const job = {
      job: "morning_email",
      state,
      finishedAt: "2026-12-29T14:30:00Z",
      late: true,
    };
    stubApi(owner, list, () => reply({ jobs: [job], caps: [] }));
    const html = await streamed(AdminPage);
    expect(lines(html)["Morning email"]).toBe(
      `Late. No run has finished in the last 26 hours. ${last} Check in Google Cloud that it still runs.`,
    );
    // Lines the API left out are unknown, not failed.
    expect(lines(html)["Forecast check"]).toMatch(/^Unknown\./);
    expect(lines(html)["Welcome emails"]).toMatch(/^Unknown\./);
    expect(plain(html)).toContain("The day ends at midnight UTC. Then each count");
  });

  it.each([
    ["503", () => reply({ error: "raw detail someone@example.com" }, 503)],
    ["a timeout", () => Promise.reject(new DOMException("raw detail", "TimeoutError"))],
    ["an odd body", () => reply({ jobs: "raw detail" })],
  ])(
    "GivenTheStatusAnswers %s_WhenOpened_ThenOnlyThatSectionSaysItDidntLoad",
    async (_name, state) => {
      stubApi(owner, list, state);
      const text = plain(await streamed(AdminPage));
      expect(text).toContain("The status didn&#x27;t load. Reload the page in a few minutes.");
      expect(text).toContain("3 people are invited.");
      expect(text).not.toMatch(/raw detail|someone@/);
    },
  );

  it("GivenASlowStatus_WhenOpened_ThenTheInvitesShowWithoutWaitingForIt", async () => {
    const stop = new AbortController();
    stubApi(owner, list, () => {
      setTimeout(() => stop.abort(), 50);
      return new Promise(() => {});
    });
    const { prelude } = await prerender(await AdminPage(), {
      signal: stop.signal,
      onError: () => {},
    });
    const text = plain(await new Response(prelude).text());
    expect(text).toContain("3 people are invited.");
    expect(text).toContain("Loading the status.");
  });
});

describe.each(PAGES)("the owner check on %s", (_path, page) => {
  it("GivenAnotherInvitedAccount_WhenOpened_ThenThePageDoesntExistAndNoListIsRead", async () => {
    const asked = stubApi(other);
    expect(await thrown(page)).toContain("404");
    expect(asked).toEqual(["/me"]);
  });

  it.each([
    ["no session", null, other, "/sign-in?next=%2Fareas"],
    [
      "an expired session",
      "token-1",
      () => reply({ code: "unauthenticated" }, 401),
      "/sign-in?next=%2Fareas",
    ],
    [
      "an email that isn't invited",
      "token-1",
      () => reply({ code: "not_invited" }, 403),
      "/sign-in?status=not-invited&next=%2Fareas",
    ],
  ])("Given %s_WhenOpened_ThenGoesToSignIn", async (_name, token, me, target) => {
    session.token = token;
    const asked = stubApi(me);
    expect((await thrown(page)).split(";")[2]).toBe(target);
    expect(asked).not.toContain("/invites");
    expect(asked).not.toContain("/admin/status");
  });

  it.each([
    ["503", () => reply({ code: "invites_unavailable" }, 503)],
    ["a timeout", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
    ["a body without an email", () => reply({ owner: true })],
  ])("GivenTheApiAnswers %s_WhenOpened_ThenNothingOfTheOwnersShows", async (_name, me) => {
    const asked = stubApi(me);
    const text = plain(await streamed(page));
    expect(text).toContain("This page didn&#x27;t load.");
    expect(text).not.toMatch(/Admin|Invite|@/);
    expect(asked).toEqual(["/me"]);
  });
});

describe("/invites and a signed-out visitor", () => {
  it("GivenTheOwner_WhenInvitesIsOpened_ThenGoesToAdmin", async () => {
    stubApi(owner);
    expect((await thrown(InvitesPage)).split(";")[2]).toBe("/admin");
  });

  it.each(PAGES)("GivenNoCookie_When %s IsAskedFor_ThenTheProxySendsToSignIn", (path) => {
    expect(signInRedirect(path, "", undefined)).toBe("/sign-in");
  });
});

describe.each([
  ["/admin", adminMetadata],
  ["/invites", invitesMetadata],
])("the title of %s", (_path, metadata) => {
  it("GivenTheOwner_WhenOpened_ThenItIsAdmin", async () => {
    stubApi(owner);
    expect(await metadata()).toEqual({ title: "Admin | Medi" });
  });

  it("GivenAnotherAccount_WhenOpened_ThenThePageIsNotNamed", async () => {
    stubApi(other);
    expect(await metadata()).toEqual({});
  });
});

describe("isOwner, which shows Admin in the navigation", () => {
  it.each([
    ["the owner", owner, true],
    ["someone else", () => reply({ uid: "u", email: "f@example.com", owner: false }), false],
    ["an API without the flag", other, false],
    ["a failure", () => reply({}, 503), false],
  ])("GivenTheApiSays %s_ThenAnswersThat", async (_name, me, expected) => {
    stubApi(me);
    expect(await isOwner()).toBe(expected);
  });
});

describe("the Invites section's rows", () => {
  let page: FakePage;
  const asked: string[] = [];
  const answer = (what: string, message: string) => async (): Promise<InviteOutcome> => {
    asked.push(what);
    return { ok: true, message };
  };
  const actions = {
    invite: answer("invite", ""),
    resend: answer("resend", ""),
    remove: answer("remove", "Removed friend@example.com."),
    turnCaicOn: answer("on", "They can read it."),
    turnCaicOff: answer("off", "They get the link."),
  };
  const view = (emails: string[], caic: CaicAccess = "off") => (
    <InvitesView
      result={{
        ok: true,
        people: emails.map((email) => ({ email, lastUsedOn: null, notUsedYet: true, caic })),
        owner: "owner@example.com",
      }}
      actions={actions}
    />
  );
  const button = (label: string): FakeNode => {
    const [found] = page.container.all((n) => n.nodeName === "button" && n.textContent === label);
    if (!found) throw new Error(`no ${label} button`);
    return found;
  };
  const focused = () => (document.activeElement as unknown as FakeNode | null)?.textContent;

  const caicSwitch = (email = "friend@example.com") => {
    const [found] = page.container.all(
      (n) => n.attributes.get("role") === "switch" && n.textContent.includes(email),
    );
    if (!found) throw new Error(`no switch for ${email}`);
    return found;
  };

  beforeEach(async () => {
    asked.length = 0;
    page = await mountOnFakeDom();
    await act(async () => page.root.render(view(["friend@example.com", "owner@example.com"])));
  });
  afterEach(() => act(async () => page.root.unmount()));

  it("GivenRemove_WhenAskedThenCancelled_ThenFocusGoesToCancelAndBack", async () => {
    await page.press(button("Remove friend@example.com"));
    expect(focused()).toBe("Cancel removing friend@example.com");
    await page.press(button("Cancel removing friend@example.com"));
    expect(focused()).toBe("Remove friend@example.com");
  });

  it("GivenARemovedPerson_WhenTheirRowHasGone_ThenFocusGoesToTheInvitedHeading", async () => {
    await page.press(button("Remove friend@example.com"));
    await page.press(button("Remove friend@example.com"));
    await act(async () => page.root.render(view(["owner@example.com"])));
    expect(focused()).toBe("Invited");
    expect(page.container.textContent).toContain("Removed friend@example.com.");
  });

  it("GivenTheSwitchIsOff_WhenPressed_ThenItAsksWithCaicsTermsBeforeAnythingChanges", async () => {
    expect(caicSwitch().attributes.get("aria-checked")).toBe("false");
    await page.press(caicSwitch());
    expect(page.container.textContent).toContain(
      "CAIC's terms prohibit automated reading, so showing its full Regional Discussion and Colorado's reported avalanches to friend@example.com",
    );
    expect(asked).toEqual([]);
    const cancel = `Cancel turning on ${CAIC_SHOWS} for friend@example.com`;
    expect(focused()).toBe(cancel);
    await page.press(button(cancel));
    expect(focused()).toBe(caicSwitch().textContent);
    expect(asked).toEqual([]);

    await page.press(caicSwitch());
    await page.press(button(`Turn on ${CAIC_SHOWS} for friend@example.com`));
    expect(asked).toEqual(["on"]);
    expect(page.container.textContent).toContain("They can read it.");
    expect(page.container.textContent).not.toContain("prohibit");
  });

  it.each([
    ["resend", "Send welcome again to other@example.com", "resend"],
    ["switch off", `${CAIC_SHOWS} for other@example.com: on`, "off"],
  ])(
    "GivenAQuestionOpenOnOneRow_WhenAnotherRowRuns %s_ThenTheQuestionStaysAndFocusDoesntJumpToIt",
    async (_name, label, ran) => {
      const emails = ["friend@example.com", "other@example.com"];
      await act(async () => page.root.render(view(emails, "on")));
      await page.press(button("Remove friend@example.com"));
      const other = button(label);
      other.focus();
      await page.press(other);
      expect(asked).toEqual([ran]);
      expect(focused()).toBe(label);
      expect(button("Cancel removing friend@example.com")).toBeTruthy();
    },
  );

  it("GivenTheOwnersOwnRow_WhenTheSwitchIsPressed_ThenItAsksToo", async () => {
    await page.press(caicSwitch("owner@example.com"));
    expect(page.container.textContent).toContain("CAIC's terms prohibit automated reading");
  });

  it.each(["on", "over_limit"] as const)(
    "GivenTheChoiceIs %s_WhenTheSwitchIsPressed_ThenItTurnsOffAtOnce",
    async (caic) => {
      await act(async () => page.root.render(view(["friend@example.com"], caic)));
      expect(caicSwitch().attributes.get("aria-checked")).toBe("true");
      expect(page.container.textContent.includes("They get only the link for now")).toBe(
        caic === "over_limit",
      );
      await page.press(caicSwitch());
      expect(asked).toEqual(["off"]);
      expect(page.container.textContent).toContain("They get the link.");
    },
  );

  it("GivenTheSettingNamesThePerson_WhenShown_ThenOnWithTheReasonAndNoSwitch", async () => {
    await act(async () => page.root.render(view(["friend@example.com"], "setting")));
    expect(page.container.textContent).toContain(
      `${CAIC_SHOWS}: on. The server's settings decide this.`,
    );
    expect(() => caicSwitch()).toThrow("no switch");
  });
});
