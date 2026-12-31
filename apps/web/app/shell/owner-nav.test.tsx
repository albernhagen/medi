import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { act, cloneElement, startTransition, use, type ReactElement, type ReactNode } from "react";
import { renderToReadableStream } from "react-dom/server";
import { prerender } from "react-dom/static";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import AdminPage from "../admin/page";
import { mountOnFakeDom } from "../areas/fake-dom";
import RootLayout from "../layout";
import { GET as callbackRoute } from "../sign-in/callback/route";
import { keepIfInvited } from "../sign-in/flow";
import { AdminNavItem, NavSlot } from "./nav";
import { ownerNavItem } from "./owner-nav";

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
const ACCOUNT = createHash("sha256").update("owner-uid").digest("base64url");
const OWNER_MARK = `${ACCOUNT}.1`;
const OTHER_MARK = `${ACCOUNT}.0`;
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
    expect(links(html)).toEqual(["/forecast", "/areas*", "/notifications", "/admin"]);
    expect(asked).toEqual(["/me"]);
  });

  it("GivenTheOwnerOnAdmin_WhenItLoads_ThenAdminIsCurrentAndTheOwnerIsAskedForOnce", async () => {
    request.path = "/admin";
    const asked = stubApi(owner);
    const html = await streamed(await AdminPage());
    expect(links(html)).toEqual(["/forecast", "/areas", "/notifications", "/admin*"]);
    expect(asked.filter((path) => path === "/me")).toHaveLength(1);
  });

  it("GivenAnotherAccount_WhenAPageLoads_ThenNothingInTheHtmlNamesAdmin", async () => {
    stubApi(other);
    // A browser that knows this account isn't the owner: no room is kept either.
    request.cookies.medi_nav_slot = OTHER_MARK;
    const html = await streamed();
    expect(links(html)).toEqual(["/forecast", "/areas*", "/notifications"]);
    expect(html).not.toMatch(/admin/i);
    expect(html).not.toContain("nav-slot");
  });

  it("GivenAnyAccount_WhenTheLayoutHandsTheNavigationItsProps_ThenNoNameSaysAdmin", async () => {
    stubApi(other);
    // Next.js writes these prop names into the HTML; the renderers used here don't.
    const html = (await page()) as ReactElement<{ children: ReactElement[] }>;
    const body = html.props.children[1] as ReactElement<{ children: ReactElement[] }>;
    const shell = body.props.children[0] as ReactElement<{ nav: ReactElement<object> }>;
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
    expect(links(list)).toEqual(["/forecast", "/areas*", "/notifications"]);
    expect(list).not.toMatch(/admin/i);
    answer();
    expect(await rest()).toContain('href="/admin"');
  });

  it.each(failures)("GivenTheCheckGets %s_ThenTheOtherItemsShowWithoutAdmin", async (_name, me) => {
    stubApi(me);
    const html = await streamed();
    expect(links(html)).toEqual(["/forecast", "/areas*", "/notifications"]);
    expect(html).toContain("<p>child</p>");
    expect(html).not.toMatch(/admin/i);
  });
});

describe("the room kept for the Admin item", () => {
  /** A check that answers only when told to. */
  function slowApi(me: () => Promise<Response>) {
    let answer = () => {};
    stubApi(() => new Promise((resolve) => (answer = () => void me().then(resolve))));
    return () => answer();
  }

  it.each([
    ["a browser that showed Admin", OWNER_MARK],
    ["a browser with no mark yet", undefined],
    ["a browser last used by another account", "someone-else.0"],
  ])("Given %s_WhenTheOwnersPageLoads_ThenRoomIsThereBeforeTheAnswer", async (_name, mark) => {
    request.cookies.medi_nav_slot = mark;
    const answer = slowApi(owner);
    const { list, rest } = await inParts();
    // The other items are sent beside the room, so they don't move when Admin fills it.
    expect(list).toContain(SLOT);
    expect(list).not.toMatch(/admin/i);
    answer();
    expect(await rest()).toContain('href="/admin"');
  });

  it("GivenAnotherAccountWithNoMarkYet_WhenTheAnswerArrives_ThenTheRoomStaysAndNamesNothing", async () => {
    stubApi(other);
    const html = await streamed();
    expect(html).toContain(SLOT);
    expect(links(html)).toEqual(["/forecast", "/areas*", "/notifications"]);
    expect(html).not.toMatch(/admin/i);
  });

  it("GivenABrowserThatKnowsTheAccountIsNotTheOwner_WhenTheCheckIsPending_ThenNoRoomIsKept", async () => {
    request.cookies.medi_nav_slot = OTHER_MARK;
    const answer = slowApi(other);
    const { list, rest } = await inParts();
    expect(list).not.toContain("nav-slot");
    answer();
    expect(await rest()).not.toContain("nav-slot");
  });

  it.each(failures)("GivenTheCheckGets %s_ThenTheRoomStaysEmpty", async (_name, me) => {
    request.cookies.medi_nav_slot = OWNER_MARK;
    stubApi(me);
    const html = await streamed();
    expect(html).toContain(SLOT);
    expect(html).not.toContain('href="/admin"');
  });

  it("GivenAShownPage_WhenItRendersAgainWhileTheCheckIsSlow_ThenTheUpdateIsNotHeld", async () => {
    // A rename or Refresh renders the layout again, in a transition. These are the navigation's own
    // boundaries from two renders, with a stand-in for what each one waits for.
    const boundary = async () => (await ownerNavItem()) as ReactElement;
    const first = await boundary();
    const second = await boundary();
    const never = new Promise<never>(() => {});
    const Pending = () => use(never);
    const view = (name: string, nav: ReactElement, child: ReactNode) => (
      <div>
        <p>{name}</p>
        {cloneElement(nav, {}, child)}
      </div>
    );
    const fake = await mountOnFakeDom();
    await act(async () => fake.root.render(view("old name", first, <span>shown</span>)));
    await act(async () =>
      startTransition(() => fake.root.render(view("new name", second, <Pending />))),
    );
    expect(fake.container.textContent).toContain("new name");
    await act(async () => fake.root.unmount());
  });

  it.each([
    ["the owner", owner, AdminNavItem, OWNER_MARK],
    ["another account", other, NavSlot, OTHER_MARK],
  ])(
    "Given %s with no mark yet_WhenTheAnswerArrives_ThenTheBrowserIsToldWhoItIs",
    async (_name, me, Item, mark) => {
      stubApi(me);
      // The HTML doesn't show a client component's props, so resolve what streams in by hand.
      const boundary = (await ownerNavItem()) as ReactElement<{ children: ReactElement<object> }>;
      const { type, props } = boundary.props.children;
      const answer = type as (p: object) => Promise<ReactElement<{ remember: string | null }>>;
      const item = await answer(props);
      expect(item.type).toBe(Item);
      expect(item.props.remember).toBe(mark);
    },
  );

  it.each([
    ["AdminNavItem", "no account to remember", AdminNavItem, null, "", ""],
    ["AdminNavItem", "the owner's account", AdminNavItem, OWNER_MARK, "", OWNER_MARK],
    ["NavSlot", "another account", NavSlot, OTHER_MARK, "", OTHER_MARK],
    // Writing it again would cut the sign-in's year to Safari's 7 days for a script's cookie.
    ["AdminNavItem", "the sign-in's cookie", AdminNavItem, OWNER_MARK, OWNER_MARK, ""],
  ])("Given%s_With %s_ThenTheBrowserRemembersIt", async (_c, _name, Item, mark, held, wrote) => {
    const fake = await mountOnFakeDom();
    const before = held ? `medi_nav_slot=${held}` : "";
    Object.assign(document, { cookie: before });
    await act(async () => fake.root.render(<Item remember={mark} />));
    const written = (document as { cookie?: string }).cookie;
    if (wrote) expect(written).toContain(`medi_nav_slot=${wrote}; Path=/; Max-Age=31536000`);
    else expect(written).toBe(before);
    await act(async () => fake.root.unmount());
  });

  it("GivenTheTopBar_WhenStyled_ThenTheItemAndItsRoomAreTheSameWidth", () => {
    const css = readFileSync(join(__dirname, "..", "globals.css"), "utf8");
    expect(css).toMatch(/\n\.nav-admin,\n\.nav-slot \{\s*width: 3\.5rem;\s*\}/);
  });
});

describe("the mark set at sign-in", () => {
  const signedIn = (isOwner: boolean) =>
    keepIfInvited(
      {
        idToken: `${part({ alg: "none" })}.${part({ sub: "owner-uid", exp: 2000 })}.`,
        refreshToken: null,
      },
      {
        getMe: async () => ({
          kind: "signed-in",
          email: "a@example.com",
          ...(isOwner ? { owner: true as const } : {}),
        }),
        nowSeconds: 1000,
      },
      null,
    );

  it.each([
    ["the owner", true, OWNER_MARK],
    ["another account", false, OTHER_MARK],
  ])(
    "Given %s_WhenSigningIn_ThenTheFirstPageKnowsWhetherToKeepRoom",
    async (_name, isOwner, mark) => {
      expect((await signedIn(isOwner)).navSlot).toBe(mark);
    },
  );

  it("GivenGoogleSignIn_WhenTheCallbackKeepsTheSession_ThenItSetsTheMarkForAYear", async () => {
    vi.stubEnv("MEDI_PUBLIC_URL", "https://medi.example");
    vi.stubEnv("MEDI_GOOGLE_CLIENTID", "client");
    vi.stubEnv("MEDI_GOOGLE_CLIENTSECRET", "secret");
    vi.stubEnv("MEDI_FIREBASE_APIKEY", "key");
    const exp = Math.floor(Date.now() / 1000) + 3600;
    const jwt = (claims: object) => `${part({ alg: "RS256" })}.${part({ exp, ...claims })}.sig`;
    const nonce = createHash("sha256").update("raw-nonce").digest("hex");
    const google = jwt({ iss: "https://accounts.google.com", aud: "client", nonce });
    vi.stubGlobal("fetch", (url: string) => {
      const { hostname } = new URL(url);
      if (hostname === "oauth2.googleapis.com") return reply({ id_token: google });
      if (hostname === "identitytoolkit.googleapis.com") {
        return reply({ idToken: jwt({ sub: "owner-uid" }) });
      }
      return owner();
    });
    const { NextRequest } = await import("next/server");
    const response = await callbackRoute(
      new NextRequest("https://medi.example/sign-in/callback?code=c&state=s", {
        headers: {
          cookie: "medi_oauth_state=s; medi_oauth_nonce=raw-nonce; medi_oauth_verifier=v",
        },
      }),
    );
    const set = response.headers.getSetCookie().find((c) => c.startsWith("medi_nav_slot="));
    expect(set).toContain(`medi_nav_slot=${OWNER_MARK}`);
    expect(set).toContain("Max-Age=31536000");
    expect(set).toContain("Secure");
    expect(set).not.toContain("HttpOnly");
  });
});
