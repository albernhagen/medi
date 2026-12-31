import { act } from "react";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom, type FakeNode, type FakePage } from "../areas/fake-dom";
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
      { email: "before@example.com", notUsedYet: false },
      { email: "friend@example.com", notUsedYet: true },
      { email: "owner@example.com", lastUsedOn: "2026-12-31", notUsedYet: false },
    ],
    emails: ["before@example.com", "friend@example.com", "owner@example.com"],
    owner: "owner@example.com",
  });

/** A fake API: GET /me answers as `me`, GET /invites as `invites`. Returns the paths asked. */
function stubApi(me: () => Promise<Response>, invites: () => Promise<Response> = list) {
  const asked: string[] = [];
  vi.stubGlobal("fetch", (url: string) => {
    const path = new URL(url).pathname;
    asked.push(path);
    return path === "/me" ? me() : invites();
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
    expect(text).toContain("before@example.comNo record yet of when they last used Medi");
    expect(text).toContain("friend@example.comHasn&#x27;t used Medi yet");
    expect(text).toContain("Send welcome again to friend@example.com");
    expect(text).toContain("Remove friend@example.com");
    expect(text).toContain("owner@example.comLast used Medi Dec 31, 2026This is you.");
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

describe("the Invites section's focus moves", () => {
  let page: FakePage;
  const actions = {
    invite: async () => ({ ok: true, message: "" }),
    resend: async () => ({ ok: true, message: "" }),
    remove: async () => ({ ok: true, message: "Removed friend@example.com." }),
  };
  const view = (emails: string[]) => (
    <InvitesView
      result={{
        ok: true,
        people: emails.map((email) => ({ email, lastUsedOn: null, notUsedYet: true })),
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

  beforeEach(async () => {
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
});
