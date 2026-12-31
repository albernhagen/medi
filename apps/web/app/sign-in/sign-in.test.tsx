import { readFileSync } from "node:fs";
import { join } from "node:path";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { sessionCookies } from "../../lib/session-renewal";
import { signOut } from "./actions";
import { signInFlow, signOutResult, type SignInDeps } from "./flow";
import {
  afterSignIn,
  MAX_SESSION_SECONDS,
  readsSession,
  sessionCookieOptions,
  sessionSeconds,
  signInStatus,
  STATUS_MESSAGES,
  testAccountEmail,
  type MeAnswer,
} from "./session";
import { SignInView } from "./sign-in-view";

const jar = vi.hoisted(() => ({
  set: vi.fn(),
  get: vi.fn<(name: string) => { value: string } | undefined>(),
}));
vi.mock("next/headers", () => ({ cookies: async () => jar }));

const NOW = 1_800_000_000;

/** A token shaped like the emulator's, expiring `inSeconds` from NOW. */
function token(inSeconds: number): string {
  const part = (v: object) => Buffer.from(JSON.stringify(v)).toString("base64url");
  return `${part({ alg: "none" })}.${part({ exp: NOW + inSeconds })}.`;
}

/** What the emulator answers for a sign-in: the ID token above and a refresh token. */
const tokens = (inSeconds: number) => ({ idToken: token(inSeconds), refreshToken: "refresh-1" });

function deps(me: MeAnswer, overrides: Partial<SignInDeps> = {}): SignInDeps {
  return {
    emulatorHost: "firebase-emulators:9099",
    signInOnEmulator: async () => tokens(3600),
    getMe: async () => me,
    nowSeconds: NOW,
    ...overrides,
  };
}

describe("signInFlow", () => {
  it("GivenTheInvitedEmailAndNoReturnPath_WhenSigningIn_ThenKeepsTheTokenAndOpensTheDashboard", async () => {
    const calls: string[] = [];
    const result = await signInFlow(
      "  Friend@Example.com ",
      deps(
        { kind: "signed-in", email: "friend@example.com" },
        {
          signInOnEmulator: async (email, host) => {
            calls.push(`${email} ${host}`);
            return tokens(3600);
          },
        },
      ),
    );
    expect(calls).toEqual(["friend@example.com firebase-emulators:9099"]);
    expect(result).toEqual({
      session: { token: token(3600), maxAge: 3600, refreshToken: "refresh-1" },
      location: "/areas",
    });
  });

  it("GivenAnEmailNotOnTheList_WhenSigningIn_ThenClearsTheSessionAndSaysNotInvited", async () => {
    const result = await signInFlow("stranger@example.com", deps({ kind: "not-invited" }));
    expect(result).toEqual({ session: null, location: "/sign-in?status=not-invited" });
  });

  it("GivenAFailure_WhenSigningIn_ThenClearsTheSessionAndSaysWhy", async () => {
    const me: MeAnswer = { kind: "signed-in", email: "friend@example.com" };
    const cases: [unknown, SignInDeps, string][] = [
      ["friend@example.com", deps(me, { emulatorHost: undefined }), "failed"],
      ["friend@example.com", deps(me, { emulatorHost: " " }), "failed"],
      ["not an email", deps(me), "invalid-email"],
      [null, deps(me), "invalid-email"],
      ["friend@example.com", deps(me, { signInOnEmulator: async () => null }), "failed"],
      ["friend@example.com", deps({ kind: "signed-out" }), "failed"],
      ["friend@example.com", deps({ kind: "unavailable" }), "failed"],
      ["friend@example.com", deps(me, { signInOnEmulator: async () => tokens(-5) }), "failed"],
    ];
    for (const [email, d, status] of cases) {
      expect(await signInFlow(email, d)).toEqual({
        session: null,
        location: `/sign-in?status=${status}`,
      });
    }
  });

  it("GivenSignOut_ThenClearsTheSessionAndSaysSignedOut", () => {
    expect(signOutResult()).toEqual({ session: null, location: "/sign-in?status=signed-out" });
  });

  it("GivenASession_WhenSigningOut_ThenBothCookiesAreCleared", async () => {
    await expect(signOut(new FormData())).rejects.toMatchObject({
      digest: expect.stringContaining("/sign-in"),
    });
    const cleared = expect.objectContaining({ maxAge: 0, expires: new Date(0), path: "/" });
    expect(jar.set.mock.calls).toEqual([
      ["medi_session", "", cleared],
      ["medi_refresh", "", cleared],
    ]);
  });
});

describe("signing out on a device with notifications on (MEDI-588)", () => {
  const DEVICE = "a".repeat(64);
  const form = (device: string) => {
    const data = new FormData();
    data.set("device", device);
    return data;
  };
  /** Signs out with the session cookie `session`, and says what the API was asked before it ended. */
  async function signOutWith(device: string, session: string | undefined, status = 204) {
    const events: string[] = [];
    jar.get.mockReturnValue(session ? { value: session } : undefined);
    jar.set.mockReset().mockImplementation((name: string) => events.push(`clear ${name}`));
    vi.stubEnv("MEDI_API_URL", "http://api:8080");
    vi.spyOn(console, "error").mockImplementation(() => {});
    vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
      const { authorization } = init.headers as Record<string, string>;
      events.push(`${init.method} ${url} ${authorization}`);
      if (status === 0) throw new TypeError("fetch failed");
      const body = status === 204 ? null : JSON.stringify({ code: "unauthenticated" });
      return new Response(body, { status });
    });
    try {
      await expect(signOut(form(device))).rejects.toMatchObject({
        digest: expect.stringContaining("/sign-in?status=signed-out"),
      });
    } finally {
      vi.unstubAllEnvs();
      vi.unstubAllGlobals();
      vi.restoreAllMocks();
    }
    return events;
  }
  const cleared = ["clear medi_session", "clear medi_refresh"];
  const removal = `DELETE http://api:8080/push/devices/${DEVICE} Bearer token-1`;

  it("GivenTheDevicesId_ThenTheApiRemovesItBeforeTheSessionEnds", async () => {
    expect(await signOutWith(DEVICE, "token-1")).toEqual([removal, ...cleared]);
  });

  it.each([
    ["the API can't be reached", 0],
    ["the API fails", 503],
    ["the API refuses the session", 401],
  ])("Given %s_ThenSignsOutAnyway", async (_name, status) => {
    expect(await signOutWith(DEVICE, "token-1", status)).toEqual([removal, ...cleared]);
  });

  it.each([
    ["no id", "", "token-1"],
    ["an id that isn't one", "../areas/a1", "token-1"],
    ["no session", DEVICE, undefined],
  ])("Given %s_ThenOnlySignsOut", async (_name, device, session) => {
    expect(await signOutWith(device, session)).toEqual(cleared);
  });

  it("GivenTheApiNeverAnswers_ThenItWaitsThreeSecondsAtMost", async () => {
    const timeout = vi.spyOn(AbortSignal, "timeout");
    // restoreAllMocks in signOutWith would clear the calls, so they are kept as they come.
    const waits: number[] = [];
    timeout.mockImplementation((ms) => {
      waits.push(ms);
      return new AbortController().signal;
    });
    await signOutWith(DEVICE, "token-1");
    expect(waits).toEqual([3_000]);
  });
});

describe("session rules", () => {
  it("GivenTokens_WhenSizingTheCookie_ThenNeverOutlivesTheTokenOrTheCap", () => {
    expect(sessionSeconds(token(600), NOW)).toBe(600);
    expect(sessionSeconds(token(7200), NOW)).toBe(MAX_SESSION_SECONDS);
    expect(sessionSeconds(token(-1), NOW)).toBe(0);
    expect(sessionSeconds("garbage", NOW)).toBe(0);
    expect(sessionSeconds("a.!!!.", NOW)).toBe(0);
    expect(sessionSeconds(`a.${Buffer.from('{"exp":"soon"}').toString("base64url")}.`, NOW)).toBe(
      0,
    );
  });

  it("GivenLocalOrNot_WhenSettingTheCookie_ThenHttpOnlyAndSecureOutsideLocal", () => {
    expect(sessionCookieOptions(60, false)).toEqual({
      httpOnly: true,
      sameSite: "lax",
      secure: true,
      path: "/",
      maxAge: 60,
    });
    expect(sessionCookieOptions(60, true).secure).toBe(false);
  });

  it("GivenARefreshToken_WhenSettingTheCookies_ThenHttpOnlySecureAndThirtyDaysPastTheLastUse", () => {
    const session = { token: "a.b.c", maxAge: 3600, refreshToken: "refresh-1" };
    const locked = { httpOnly: true, sameSite: "lax", secure: true, path: "/" };
    expect(sessionCookies(session, false)).toEqual([
      { name: "medi_session", value: "a.b.c", options: { ...locked, maxAge: 3600 } },
      // The ID token's hour is added, because the cookie is set again only when that token is.
      {
        name: "medi_refresh",
        value: "refresh-1",
        options: { ...locked, maxAge: 30 * 86_400 + 3600 },
      },
    ]);
  });

  it("GivenNoRefreshToken_WhenSettingTheCookies_ThenAnotherAccountsRefreshCookieIsCleared", () => {
    const [, refresh] = sessionCookies({ token: "a", maxAge: 60, refreshToken: null }, false);
    expect(refresh).toMatchObject({ name: "medi_refresh", value: "", options: { maxAge: 0 } });
  });

  it("GivenARequest_WhenAskingIfItReadsTheSession_ThenNotTheOnesThatSetItOrTheIcons", () => {
    for (const path of ["/areas", "/", "/nope", "/sign-in", "/search/places"]) {
      expect(readsSession("GET", path)).toBe(true);
    }
    expect(readsSession("POST", "/areas")).toBe(true);
    expect(readsSession("POST", "/sign-in")).toBe(false);
    for (const path of ["/sign-in/google", "/sign-in/callback", "/icon.svg", "/apple-icon"]) {
      expect(readsSession("GET", path)).toBe(false);
    }
  });

  it("GivenInput_WhenReadingTheEmailAndStatus_ThenOnlyKnownShapesPass", () => {
    expect(testAccountEmail(" A@B.co ")).toBe("a@b.co");
    expect(testAccountEmail("a@b")).toBeNull();
    expect(testAccountEmail(`${"a".repeat(250)}@b.co`)).toBeNull();
    expect(testAccountEmail(42)).toBeNull();
    expect(signInStatus("not-invited")).toBe("not-invited");
    expect(signInStatus(["signed-out", "x"])).toBe("signed-out");
    expect(signInStatus("<script>")).toBeNull();
    expect(signInStatus(undefined)).toBeNull();
    expect(afterSignIn({ kind: "signed-in", email: "a@b.co" })).toEqual({
      keepSession: true,
      status: null,
    });
  });
});

describe("SignInView", () => {
  const render = (
    me: MeAnswer,
    status: Parameters<typeof SignInView>[0]["status"],
    mode: Parameters<typeof SignInView>[0]["mode"] = "emulator",
  ) =>
    renderToStaticMarkup(
      <SignInView me={me} status={status} mode={mode} signIn="/in" signOut="/out" />,
    );

  it("GivenASignedInUser_WhenRendered_ThenShowsTheEmailAndASignOutButton", () => {
    const html = render({ kind: "signed-in", email: "friend@example.com" }, null);
    expect(html).toContain("<h1>Signed in</h1>");
    expect(html).toContain("signed in as <strong>friend@example.com</strong>");
    expect(html).toMatch(/<form [^>]*action="\/out"[^>]*><button type="submit">Sign out<\/button>/);
    expect(html).not.toContain("Sign in with Google");
  });

  it("GivenNotInvited_WhenRendered_ThenShowsTheNotInvitedAlertAndTheSignInForm", () => {
    const html = render({ kind: "signed-out" }, "not-invited");
    expect(html).toContain("<h1>Sign in</h1>");
    expect(html).toContain('role="alert"');
    expect(html).toContain(STATUS_MESSAGES["not-invited"].replaceAll("'", "&#x27;"));
    expect(html).toContain('<label for="email">Test Google account</label>');
    expect(html).toContain('<button type="submit">Sign in with Google</button>');
  });

  it("GivenSignedOut_WhenRendered_ThenThePlateIsThePagesLogoAndHidesTheTopBar", () => {
    // globals.css hides the top bar, with its own logo, on a page that holds .sign-in-door.
    const door = 'class="sign-in sign-in-door"';
    const signedOut = render({ kind: "signed-out" }, null);
    expect(signedOut).toContain(door);
    expect(signedOut.split('aria-label="Medi"')).toHaveLength(2);
    // Signed in, the page keeps the bar, so it shows no plate.
    const signedIn = render({ kind: "signed-in", email: "friend@example.com" }, null);
    expect(signedIn).not.toContain(door);
    expect(signedIn).not.toContain('aria-label="Medi"');
  });

  it("GivenSignedOut_WhenRendered_ThenSaysSoAsStatusNotAlert", () => {
    const html = render({ kind: "signed-out" }, "signed-out");
    expect(html).toContain('role="status"');
    expect(html).toContain("signed out.");
    expect(html).not.toContain("Signed in</h1>");
  });

  it("GivenAStaleCookie_WhenRendered_ThenShowsWhyWithoutAStatus", () => {
    expect(render({ kind: "not-invited" }, null)).toContain("isn&#x27;t invited");
    expect(render({ kind: "unavailable" }, null)).toContain("Sign-in didn&#x27;t work");
    expect(render({ kind: "signed-out" }, null)).not.toContain("state-message");
  });

  it("GivenAnInvalidEmail_WhenRendered_ThenMarksTheField", () => {
    const html = render({ kind: "signed-out" }, "invalid-email");
    expect(html).toContain('aria-invalid="true" aria-describedby="email-hint email-error"');
    expect(html.split("Enter an email address").length - 1).toBe(1);
    expect(html).toContain('<p id="email-error" class="error">');
  });

  it("GivenNoEmulator_WhenRendered_ThenSaysSignInIsNotSetUp", () => {
    const html = render({ kind: "signed-out" }, null, "none");
    expect(html).toContain("set up on this server yet");
    expect(html).not.toContain("<form");
  });

  it("GivenGoogleSignIn_WhenRendered_ThenTheButtonGoesToTheGoogleRouteWithoutAnEmailField", () => {
    const html = renderToStaticMarkup(
      <SignInView
        me={{ kind: "signed-out" }}
        status="google-failed"
        mode="google"
        signIn="/in"
        signOut="/out"
        next="/areas"
      />,
    );
    expect(html).toMatch(
      /<form class="lookup" action="\/sign-in\/google" method="get"><input type="hidden" name="next" value="\/areas"\/><button type="submit">Sign in with Google<\/button><\/form>/,
    );
    expect(html).not.toContain('name="email"');
    expect(html).toContain('role="alert"');
    expect(html).toContain("Sign-in with Google didn&#x27;t finish");
  });

  it("GivenA360pxScreen_WhenALongEmailShows_ThenItWrapsInsteadOfScrolling", () => {
    const css = readFileSync(join(__dirname, "..", "globals.css"), "utf8");
    expect(css).toMatch(
      /\.sign-in p,\n\.sign-in \.field \{\n {2}overflow-wrap: anywhere;\n {2}min-width: 0;/,
    );
    // The page column is the shared `main` rule: a max width, no fixed one, 16 px side padding.
    expect(css).toMatch(
      /main \{\n {2}max-width: 40rem;\n {2}margin: 0 auto;\n {2}padding: var\(--space-8\) var\(--space-4\);/,
    );
  });
});
