import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { inviteAction, removeAction, resendAction } from "./actions";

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

describe("the invite list's actions", () => {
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
    expect(revalidated).toEqual(["/admin", "/admin", "/admin"]);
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
