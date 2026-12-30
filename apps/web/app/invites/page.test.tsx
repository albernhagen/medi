import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { inviteAction, removeAction, resendAction } from "./actions";
import { isOwner } from "./load";
import InvitesPage from "./page";

const session = vi.hoisted(() => ({ token: "token-1" as string | null }));
const revalidated = vi.hoisted(() => [] as string[]);
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "medi_session" && session.token ? { name, value: session.token } : undefined,
  }),
}));
vi.mock("next/cache", () => ({ revalidatePath: (path: string) => revalidated.push(path) }));

const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(status === 204 ? null : JSON.stringify(body), { status }));
const stubApi = (respond: (path: string, init?: RequestInit) => Promise<Response>) => {
  const fetch = vi.fn((url: string, init?: RequestInit) => respond(new URL(url).pathname, init));
  vi.stubGlobal("fetch", fetch);
  return fetch;
};
const digest = (error: unknown) => String((error as { digest?: unknown }).digest ?? "");
const plain = (html: string) => html.split(/<[^>]*>/).join("");

let logged: string[] = [];
beforeEach(() => {
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  logged = [];
  vi.spyOn(console, "error").mockImplementation((line: string) => void logged.push(line));
  revalidated.length = 0;
});
afterEach(() => {
  session.token = "token-1";
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("InvitesPage", () => {
  it("GivenTheOwner_WhenOpened_ThenListsEveryoneAndOnlyOthersCanBeRemoved", async () => {
    stubApi(() =>
      reply({ emails: ["friend@example.com", "owner@example.com"], owner: "owner@example.com" }),
    );
    const text = plain(renderToStaticMarkup(await InvitesPage()));
    expect(text).toContain("2 people are invited.");
    expect(text).toContain("Remove friend@example.com");
    expect(text).toContain("owner@example.comThis is you.");
    expect(text).not.toContain("Remove owner@example.com");
  });

  it("GivenAnyoneElse_WhenOpened_ThenThePageDoesntExist", async () => {
    stubApi(() => reply({ code: "not_owner" }, 403));
    const error = await InvitesPage().catch((e: unknown) => e);
    expect(digest(error)).toContain("404");
  });

  it("GivenNoSession_WhenOpened_ThenGoesToSignInWithoutAskingTheApi", async () => {
    session.token = null;
    const fetch = stubApi(() => reply({}));
    const error = await InvitesPage().catch((e: unknown) => e);
    expect(digest(error).split(";")[2]).toBe("/sign-in?next=%2Fareas");
    expect(fetch).not.toHaveBeenCalled();
  });

  it.each([
    ["503", () => reply({ code: "invites_unavailable" }, 503)],
    ["an odd list", () => reply({ emails: [3], owner: "owner@example.com" })],
    ["no owner", () => reply({ emails: [] })],
  ])("GivenTheApiAnswers %s_WhenOpened_ThenSaysTheListDidntLoad", async (_name, respond) => {
    stubApi(respond);
    expect(plain(renderToStaticMarkup(await InvitesPage()))).toContain("didn&#x27;t load");
  });
});

describe("the page's actions", () => {
  it("GivenAChange_WhenMade_ThenTheEmailGoesInTheBodyNeverInTheAddress", async () => {
    const fetch = stubApi((path) =>
      path !== "/invites/remove"
        ? reply({ email: "friend@example.com", welcome: "sent" })
        : reply(null, 204),
    );
    expect((await inviteAction("friend@example.com")).ok).toBe(true);
    expect((await resendAction("friend@example.com")).ok).toBe(true);
    expect((await removeAction("friend@example.com")).ok).toBe(true);
    expect(fetch.mock.calls.map(([url, init]) => [url, init?.method, init?.body])).toEqual([
      ["http://api:8080/invites", "POST", '{"email":"friend@example.com"}'],
      ["http://api:8080/invites/welcome", "POST", '{"email":"friend@example.com"}'],
      ["http://api:8080/invites/remove", "POST", '{"email":"friend@example.com"}'],
    ]);
    expect(revalidated).toEqual(["/invites", "/invites", "/invites"]);
  });

  it("GivenTheApiRefuses_WhenInvited_ThenSaysWhyAndLogsNoAddress", async () => {
    for (const [status, code, text] of [
      [409, "invite_limit", "full at 100"],
      [503, "invites_unavailable", "didn't go through"],
      [403, "not_owner", "didn't go through"],
    ] as const) {
      stubApi(() => reply({ code }, status));
      const outcome = await inviteAction("friend@example.com");
      expect(outcome.ok).toBe(false);
      expect(outcome.message).toContain(text);
    }
    stubApi(() => Promise.reject(new DOMException("timed out", "TimeoutError")));
    expect((await inviteAction("friend@example.com")).message).toContain("couldn't confirm");
    expect(logged.length).toBeGreaterThan(0);
    expect(logged.join("\n")).not.toContain("friend@");
  });
});

describe("isOwner, which shows the link on the Areas page", () => {
  it.each([
    ["the owner", () => reply({ uid: "u", email: "owner@example.com", owner: true }), true],
    ["someone else", () => reply({ uid: "u", email: "friend@example.com", owner: false }), false],
    ["an API without the flag", () => reply({ uid: "u", email: "friend@example.com" }), false],
    ["a failure", () => reply({}, 503), false],
  ])("GivenTheApiSays %s_ThenAnswersThat", async (_name, respond, expected) => {
    stubApi(respond);
    expect(await isOwner()).toBe(expected);
  });
});
