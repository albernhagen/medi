import { readFileSync } from "node:fs";
import { join } from "node:path";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { signInFlow, signOutResult, type SignInDeps } from "./flow";
import {
  afterSignIn,
  emulatorHost,
  isLocalServer,
  MAX_SESSION_SECONDS,
  returnPath,
  signInHref,
  sessionCookieOptions,
  sessionSeconds,
  signInStatus,
  STATUS_MESSAGES,
  testAccountEmail,
  type MeAnswer,
} from "./session";
import { SignInView } from "./sign-in-view";

const NOW = 1_800_000_000;

/** A token shaped like the emulator's, expiring `inSeconds` from NOW. */
function token(inSeconds: number): string {
  const part = (v: object) => Buffer.from(JSON.stringify(v)).toString("base64url");
  return `${part({ alg: "none" })}.${part({ exp: NOW + inSeconds })}.`;
}

function deps(me: MeAnswer, overrides: Partial<SignInDeps> = {}): SignInDeps {
  return {
    emulatorHost: "firebase-emulators:9099",
    signInOnEmulator: async () => token(3600),
    getMe: async () => me,
    nowSeconds: NOW,
    ...overrides,
  };
}

describe("signInFlow", () => {
  it("GivenTheInvitedEmail_WhenSigningIn_ThenKeepsTheTokenAndShowsThePage", async () => {
    const calls: string[] = [];
    const result = await signInFlow(
      "  Friend@Example.com ",
      deps(
        { kind: "signed-in", email: "friend@example.com" },
        {
          signInOnEmulator: async (email, host) => {
            calls.push(`${email} ${host}`);
            return token(3600);
          },
        },
      ),
    );
    expect(calls).toEqual(["friend@example.com firebase-emulators:9099"]);
    expect(result).toEqual({ session: { token: token(3600), maxAge: 3600 }, location: "/sign-in" });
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
      ["friend@example.com", deps(me, { signInOnEmulator: async () => token(-5) }), "failed"],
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
});

describe("return path after sign-in", () => {
  const forecast = "/forecast?latitude=39.1&longitude=-107.6";

  it("GivenAForecastPathOnThisSite_WhenSigningIn_ThenGoesBackToIt", async () => {
    expect(returnPath(forecast)).toBe(forecast);
    expect(signInHref(forecast)).toBe(`/sign-in?next=${encodeURIComponent(forecast)}`);
    const result = await signInFlow(
      "friend@example.com",
      deps({ kind: "signed-in", email: "friend@example.com" }),
      forecast,
    );
    expect(result.location).toBe(forecast);
    const failed = await signInFlow("x", deps({ kind: "signed-out" }), forecast);
    expect(failed.location).toBe(
      `/sign-in?status=invalid-email&next=${encodeURIComponent(forecast)}`,
    );
  });

  it("GivenAnyOtherReturnPath_WhenSigningIn_ThenIgnoresIt", async () => {
    for (const bad of [
      "https://evil.example/forecast?x=1",
      "//evil.example/forecast?x=1",
      "/\\evil.example/forecast?",
      "/forecast",
      "/forecastx?a=1",
      "/sign-in?next=/forecast?",
      "/forecast?\nSet-Cookie:x",
      "javascript:alert(1)",
      "/forecast?" + "a".repeat(600),
      42,
      null,
    ]) {
      expect(returnPath(bad)).toBeNull();
    }
    expect(signInHref("https://evil.example/")).toBe("/sign-in");
    const result = await signInFlow(
      "friend@example.com",
      deps({ kind: "signed-in", email: "friend@example.com" }),
      "https://evil.example/forecast?x=1",
    );
    expect(result.location).toBe("/sign-in");
  });

  it("GivenTheServerIsNotLocal_ThenTheCookieIsSecureAndTheEmulatorIsNeverUsed", () => {
    const host = { FIREBASE_AUTH_EMULATOR_HOST: "firebase-emulators:9099" };
    expect(isLocalServer({ MEDI_APP_ENVIRONMENT: "local" })).toBe(true);
    expect(emulatorHost({ ...host, MEDI_APP_ENVIRONMENT: "local" })).toBe(
      "firebase-emulators:9099",
    );
    for (const env of [
      { ...host },
      { ...host, MEDI_APP_ENVIRONMENT: "prod" },
      { ...host, MEDI_APP_ENVIRONMENT: "local", K_SERVICE: "medi-web" },
    ]) {
      expect(isLocalServer(env)).toBe(false);
      expect(emulatorHost(env)).toBeUndefined();
      expect(sessionCookieOptions(60, isLocalServer(env)).secure).toBe(true);
    }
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
    emulator = true,
  ) =>
    renderToStaticMarkup(
      <SignInView me={me} status={status} emulator={emulator} signIn="/in" signOut="/out" />,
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

  it("GivenAReturnPath_WhenRendered_ThenTheFormCarriesIt", () => {
    const html = renderToStaticMarkup(
      <SignInView
        me={{ kind: "signed-out" }}
        status={null}
        emulator
        signIn="/in"
        signOut="/out"
        next="/forecast?latitude=1&amp;longitude=2"
      />,
    );
    expect(html).toContain(
      '<input type="hidden" name="next" value="/forecast?latitude=1&amp;longitude=2"/>',
    );
  });

  it("GivenNoEmulator_WhenRendered_ThenSaysSignInIsNotSetUp", () => {
    const html = render({ kind: "signed-out" }, null, false);
    expect(html).toContain("set up on this server yet");
    expect(html).not.toContain("<form");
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
