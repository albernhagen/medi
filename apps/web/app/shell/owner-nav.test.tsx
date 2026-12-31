import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { act, type ReactElement, type ReactNode } from "react";
import { renderToReadableStream } from "react-dom/server";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import AdminPage from "../admin/page";
import { mountOnFakeDom } from "../areas/fake-dom";
import RootLayout from "../layout";
import { AdminNavItem } from "./nav";

// The owner's Admin item in the main navigation (MEDI-639), rendered through the root layout.

const request = vi.hoisted(() => ({
  cookies: {} as Record<string, string | undefined>,
  path: "/areas",
  answers: new Map<string, unknown>(),
}));
// Outside Next.js, React's cache keeps nothing. This stands in for it: one answer per request.
vi.mock("react", async (actual) => ({
  ...(await actual<typeof import("react")>()),
  cache:
    (load: (...args: unknown[]) => unknown) =>
    (...args: unknown[]) => {
      const key = JSON.stringify(args);
      if (!request.answers.has(key)) request.answers.set(key, load(...args));
      return request.answers.get(key);
    },
}));
vi.mock("next/font/local", () => ({ default: () => ({ variable: "font" }) }));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) => {
      const value = request.cookies[name];
      return value ? { name, value } : undefined;
    },
  }),
  headers: async () => new Headers(),
}));
vi.mock("next/navigation", async (actual) => ({
  ...(await actual<typeof import("next/navigation")>()),
  usePathname: () => request.path,
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
}));

const part = (value: object) => Buffer.from(JSON.stringify(value)).toString("base64url");
const TOKEN = `${part({ alg: "none" })}.${part({ sub: "owner-uid" })}.`;
const MARK = createHash("sha256").update("owner-uid").digest("base64url");
const SLOT = '<li class="nav-slot" aria-hidden="true"></li>';

const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));
const owner = () => reply({ uid: "u", email: "owner@example.com", owner: true });
const other = () => reply({ uid: "u", email: "friend@example.com" });
const failures = [
  ["an error", () => reply({}, 503)],
  ["no answer in time", () => Promise.reject(new DOMException("timed out", "TimeoutError"))],
] as const;

/** A fake API: GET /me answers as `me`. Returns the paths asked. */
function stubApi(me: () => Promise<Response>) {
  const asked: string[] = [];
  vi.stubGlobal("fetch", (url: string) => {
    const path = new URL(url).pathname;
    asked.push(path);
    return path === "/me" ? me() : reply({ people: [], owner: "owner@example.com" });
  });
  return asked;
}

const page = (children: ReactNode = <p>child</p>) => RootLayout({ children });
/** The page with everything streamed in. */
const streamed = async (children?: ReactNode) => {
  const { prelude } = await prerender(await page(children));
  return new Response(prelude).text();
};
/** The navigation's list as first sent, before anything streamed in, then the rest of the page. */
async function inParts() {
  const stream = await renderToReadableStream(await page(), { onError: () => {} });
  const reader = stream.getReader();
  const decoder = new TextDecoder();
  let first = "";
  while (!first.includes("</footer>")) first += decoder.decode((await reader.read()).value);
  const list = first.slice(first.indexOf('<nav class="shell-nav"'), first.indexOf("</nav>"));
  const rest = async () => {
    let text = "";
    for (let part = await reader.read(); !part.done; part = await reader.read()) {
      text += decoder.decode(part.value);
    }
    return text;
  };
  return { list, rest };
}
/** The navigation's links, with the current one starred, in order. */
const links = (html: string) =>
  [...html.matchAll(/<a href="(\/[a-z]+)"( aria-current="page")?><svg class="nav-icon"/g)].map(
    ([, href, current]) => `${href}${current ? "*" : ""}`,
  );

beforeEach(() => {
  request.cookies = { medi_session: TOKEN };
  request.path = "/areas";
  request.answers.clear();
  vi.stubEnv("MEDI_API_URL", "http://api:8080");
  vi.spyOn(console, "error").mockImplementation(() => {});
});
afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("the owner's Admin item in the navigation", () => {
  it("GivenTheOwner_WhenAPageLoads_ThenAdminIsTheLastItem", async () => {
    const asked = stubApi(owner);
    const html = await streamed();
    expect(html).toContain('href="/admin"');
    expect(html).toContain("<span>Admin</span>");
    // Streamed after the list's own items, and put at the list's end.
    expect(links(html)).toEqual(["/forecast", "/areas*", "/admin"]);
    expect(asked).toEqual(["/me"]);
  });

  it("GivenTheOwnerOnAdmin_WhenItLoads_ThenAdminIsCurrentAndTheOwnerIsAskedForOnce", async () => {
    request.path = "/admin";
    const asked = stubApi(owner);
    const html = await streamed(await AdminPage());
    expect(links(html)).toEqual(["/forecast", "/areas", "/admin*"]);
    expect(asked.filter((path) => path === "/me")).toHaveLength(1);
  });

  it("GivenAnotherAccount_WhenAPageLoads_ThenNothingInTheHtmlNamesAdmin", async () => {
    stubApi(other);
    // Another account in a browser where the owner was shown the item: no room is kept either.
    request.cookies.medi_nav_slot = createHash("sha256").update("x").digest("base64url");
    const html = await streamed();
    expect(links(html)).toEqual(["/forecast", "/areas*"]);
    expect(html).not.toMatch(/admin/i);
    expect(html).not.toContain("nav-slot");
  });

  it("GivenAnyAccount_WhenTheLayoutHandsTheNavigationItsProps_ThenNoNameSaysAdmin", async () => {
    stubApi(other);
    // Next.js writes these prop names into the HTML; the renderers used here don't.
    const html = (await page()) as ReactElement<{ children: ReactElement[] }>;
    const body = html.props.children[1] as ReactElement<{ children: ReactElement }>;
    const shell = body.props.children as ReactElement<{ nav: ReactElement<object> }>;
    expect(Object.keys(shell.props.nav.props)).toEqual(["last"]);
  });

  it("GivenAnotherAccount_WhenItOpensAdmin_ThenItStillDoesntExist", async () => {
    stubApi(other);
    await expect(AdminPage()).rejects.toMatchObject({
      digest: expect.stringContaining("404"),
    });
  });

  it("GivenASignedOutVisitor_WhenAPageLoads_ThenNoNavigationAndNoOwnerCheck", async () => {
    request.cookies = {};
    const asked = stubApi(owner);
    expect(await streamed()).not.toContain("shell-nav");
    expect(asked).toEqual([]);
  });

  it("GivenASlowOwnerCheck_WhenAPageLoads_ThenThePageAndItemsAreSentWithoutIt", async () => {
    let answer = () => {};
    stubApi(() => new Promise((resolve) => (answer = () => void owner().then(resolve))));
    const { list, rest } = await inParts();
    expect(links(list)).toEqual(["/forecast", "/areas*"]);
    expect(list).not.toMatch(/admin/i);
    answer();
    expect(await rest()).toContain('href="/admin"');
  });

  it.each(failures)("GivenTheCheckGets %s_ThenTheOtherItemsShowWithoutAdmin", async (_name, me) => {
    stubApi(me);
    const html = await streamed();
    expect(links(html)).toEqual(["/forecast", "/areas*"]);
    expect(html).toContain("<p>child</p>");
    expect(html).not.toMatch(/admin/i);
  });
});

describe("the room kept for the Admin item", () => {
  it("GivenABrowserThatShowedAdmin_WhenAPageLoads_ThenItsRoomIsThereBeforeTheAnswer", async () => {
    request.cookies.medi_nav_slot = MARK;
    let answer = () => {};
    stubApi(() => new Promise((resolve) => (answer = () => void owner().then(resolve))));
    const { list, rest } = await inParts();
    expect(list).toContain(SLOT);
    answer();
    expect(await rest()).toContain('href="/admin"');
  });

  it.each(failures)("GivenTheCheckGets %s_ThenTheRoomStaysEmpty", async (_name, me) => {
    request.cookies.medi_nav_slot = MARK;
    stubApi(me);
    const html = await streamed();
    expect(html).toContain(SLOT);
    expect(html).not.toContain('href="/admin"');
  });

  it("GivenNoMarkYet_WhenTheOwnersCheckIsPending_ThenNoRoomIsKept", async () => {
    let answer = () => {};
    stubApi(() => new Promise((resolve) => (answer = () => void owner().then(resolve))));
    const { list, rest } = await inParts();
    expect(list).not.toContain("nav-slot");
    answer();
    await rest();
  });

  it.each([
    ["no account to remember", null, undefined],
    ["the owner's account", MARK, `medi_nav_slot=${MARK}; Path=/; Max-Age=31536000`],
  ])("GivenAdminShows_With %s_ThenTheBrowserRemembersIt", async (_name, mark, cookie) => {
    const fake = await mountOnFakeDom();
    await act(async () => fake.root.render(<AdminNavItem remember={mark} />));
    const written = (document as { cookie?: string }).cookie;
    if (cookie) expect(written).toContain(cookie);
    else expect(written).toBeUndefined();
    await act(async () => fake.root.unmount());
  });

  it("GivenTheTopBar_WhenStyled_ThenTheItemAndItsRoomAreTheSameWidth", () => {
    const css = readFileSync(join(__dirname, "..", "globals.css"), "utf8");
    expect(css).toMatch(/\n\.nav-admin,\n\.nav-slot \{\s*width: 3\.5rem;\s*\}/);
  });
});
