import { act } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, describe, expect, it, vi } from "vitest";
import { mountOnFakeDom } from "../areas/fake-dom";
import { signInFlow, type SignInDeps } from "./flow";
import { FLOW_COOKIES, startGoogleSignIn } from "./google-flow";
import { withSection } from "./return-section";
import {
  alertsPath,
  emulatorHost,
  forecastPath,
  isLocalServer,
  returnPath,
  signInPath,
  signInRedirect,
  type MeAnswer,
  type SignInMode,
} from "./session";
import { SignInView } from "./sign-in-view";

const BACK = "/forecast?latitude=39.1&longitude=-107.6";

function token(exp: number) {
  const part = (o: object) => Buffer.from(JSON.stringify(o)).toString("base64url");
  return `${part({ alg: "none" })}.${part({ exp })}.`;
}

const deps = (me: MeAnswer): SignInDeps => ({
  emulatorHost: "localhost:9099",
  signInOnEmulator: async () => ({ idToken: token(1_000 + 3600), refreshToken: "refresh-1" }),
  getMe: async () => me,
  nowSeconds: 1_000,
});

describe("return path after sign-in", () => {
  it("GivenAForecastAddressOnThisSite_WhenChecked_ThenItIsKept", () => {
    expect(returnPath(BACK)).toBe(BACK);
    expect(returnPath([BACK, "/x"])).toBe(BACK);
    expect(forecastPath({ latitude: "39.1", longitude: "-107.6" })).toBe(BACK);
  });

  it.each([
    "https://evil.example/forecast?x=1",
    "//evil.example/forecast?x=1",
    "/\\evil.example/forecast?x=1",
    "/forecast",
    "/forecastx?a=1",
    "/sign-in?next=/forecast?a=1",
    "/areasx",
    "/areas/../sign-in",
    "/areas?a=1 b",
    "//areas",
    "/notificationsx",
    "/notifications/../sign-in",
    "/notifications?area=a b",
    "//notifications",
    "/forecast?a=1\\@evil",
    "/forecast?a=1 b",
    "/forecast?a=\n1",
    `/forecast?${"a".repeat(600)}`,
    "",
    undefined,
    42,
  ])("GivenAnythingElse_WhenChecked_ThenItIsIgnored (%s)", (value) => {
    expect(returnPath(value)).toBeNull();
    expect(signInPath(typeof value === "string" ? value : null)).toBe("/sign-in");
  });

  it("GivenTheDashboard_WhenChecked_ThenItIsKeptWithOrWithoutAPoint", () => {
    expect(returnPath("/areas")).toBe("/areas");
    expect(returnPath("/areas?latitude=39.1&longitude=-107.6")).toBe(
      "/areas?latitude=39.1&longitude=-107.6",
    );
    expect(signInPath("/areas")).toBe("/sign-in?next=%2Fareas");
  });

  it("GivenTheAlertsPage_WhenChecked_ThenItIsKeptWithOrWithoutAnArea (MEDI-585)", () => {
    expect(returnPath("/notifications")).toBe("/notifications");
    expect(returnPath("/notifications?area=a1")).toBe("/notifications?area=a1");
    expect(signInRedirect("/notifications", "?area=a1", undefined)).toBe(
      "/sign-in?next=%2Fnotifications%3Farea%3Da1",
    );
    expect(alertsPath(null)).toBe("/notifications");
    expect(alertsPath("a1")).toBe("/notifications?area=a1");
  });

  it("GivenARequestToConnect_WhenAbout2000Characters_ThenItIsKeptWholeInOneCookie (MEDI-831)", async () => {
    const query = new URLSearchParams({
      client_id: "https://claude.ai/oauth/mcp-oauth-client-metadata",
      redirect_uri: "https://claude.ai/api/mcp/auth_callback",
      state: "s/+=".repeat(160),
    });
    const path = `/connect?${query}${"a".repeat(2_000 - query.toString().length)}`;
    expect(path.length).toBeGreaterThan(2_000);
    expect(returnPath(path)).toBe(path);
    const settings = {
      publicOrigin: "https://medi.example",
      clientId: "client",
      clientSecret: "not-a-secret",
      firebaseApiKey: "not-a-key",
    };
    const { cookies } = await startGoogleSignIn(settings, path, (bytes) => bytes);
    const next = cookies.find(({ name }) => name === FLOW_COOKIES.next)!;
    expect(next.value).toBe(path);
    // Browsers drop a longer cookie.
    const longest = `/connect?${"a".repeat(4_000 - encodeURIComponent("/connect?").length)}`;
    expect(returnPath(longest)).toBe(longest);
    expect(`${FLOW_COOKIES.next}=${encodeURIComponent(longest)}`.length).toBeLessThan(4_096);
    expect(returnPath(`${longest}a`)).toBeNull();
    // Each "/" is three characters in the cookie.
    expect(returnPath(`/connect?${"/".repeat(1_400)}`)).toBeNull();
  });

  it.each([
    "/connect",
    "/connect-claude",
    "/connect/../areas?a=1",
    "/connect?a=1 b",
    "//connect?a",
  ])("GivenNoRequestToConnect_WhenChecked_ThenItIsIgnored (%s)", (path) =>
    expect(returnPath(path)).toBeNull(),
  );

  it("GivenTheAlertsPageAsReturnPath_WhenTheFormRenders_ThenSaysItGoesToYourAlerts", () => {
    const view = (me: MeAnswer) =>
      renderToStaticMarkup(
        <SignInView
          me={me}
          status={null}
          mode="emulator"
          signIn="/x"
          signOut="/y"
          next="/notifications?area=a1"
        />,
      );
    expect(view({ kind: "signed-out" })).toContain("Sign in to see your alerts.");
    expect(view({ kind: "signed-in", email: "friend@example.com" })).toContain(
      '<a href="/notifications?area=a1">Go to your alerts</a>',
    );
  });

  it("GivenTheDashboardAsReturnPath_WhenTheFormRenders_ThenSaysItGoesToYourAreas", () => {
    const view = (next: string | null, me: MeAnswer = { kind: "signed-out" }) =>
      renderToStaticMarkup(
        <SignInView me={me} status={null} mode="emulator" signIn="/x" signOut="/y" next={next} />,
      );
    expect(view("/areas")).toContain("Sign in to see your areas.");
    const signedIn = view(null, { kind: "signed-in", email: "friend@example.com" });
    expect(signedIn).toContain('<a href="/areas">Go to your areas</a>');
  });

  it("GivenAReturnPath_WhenBuildingTheSignInAddress_ThenItCarriesItEncoded", () => {
    expect(signInPath(BACK)).toBe(`/sign-in?next=${encodeURIComponent(BACK)}`);
    expect(signInPath(BACK, "failed")).toBe(
      `/sign-in?status=failed&next=${encodeURIComponent(BACK)}`,
    );
  });

  it("GivenAReturnPath_WhenSignInSucceeds_ThenGoesBackToTheForecast", async () => {
    const result = await signInFlow(
      "friend@example.com",
      deps({ kind: "signed-in", email: "friend@example.com" }),
      BACK,
    );
    expect(result.location).toBe(BACK);
    expect(result.session).not.toBeNull();
  });

  it("GivenAnOutsideReturnPath_WhenSignInSucceeds_ThenOpensTheDashboard", async () => {
    const result = await signInFlow(
      "friend@example.com",
      deps({ kind: "signed-in", email: "friend@example.com" }),
      "https://evil.example/",
    );
    expect(result.location).toBe("/areas");
  });

  it("GivenAReturnPath_WhenSignInFails_ThenKeepsItForTheNextTry", async () => {
    const result = await signInFlow("stranger@example.com", deps({ kind: "not-invited" }), BACK);
    expect(result).toEqual({
      session: null,
      location: `/sign-in?status=not-invited&next=${encodeURIComponent(BACK)}`,
    });
  });

  it("GivenAReturnPath_WhenTheFormRenders_ThenItIsAHiddenField", () => {
    const html = renderToStaticMarkup(
      <SignInView
        me={{ kind: "signed-out" }}
        status={null}
        mode="emulator"
        signIn="/x"
        signOut="/y"
        next={BACK}
      />,
    );
    expect(html).toContain(
      '<input type="hidden" name="next" value="/forecast?latitude=39.1&amp;longitude=-107.6"/>',
    );
    expect(html).toContain("Sign in to see this forecast.");
  });

  it("GivenASignedInVisitorWithAReturnPath_WhenTheViewRenders_ThenLinksBack", () => {
    const html = renderToStaticMarkup(
      <SignInView
        me={{ kind: "signed-in", email: "friend@example.com" }}
        status={null}
        mode="emulator"
        signIn="/x"
        signOut="/y"
        next={BACK}
      />,
    );
    expect(html).toContain("Back to the forecast");
  });
});

describe("a link's section through sign-in (MEDI-547)", () => {
  afterEach(() => vi.unstubAllGlobals());

  it.each(["#avalanche", "#discussion"])(
    "GivenAForecastAddress_WhenThePageEndsIn%s_ThenItIsAddedAndTheServerKeepsIt",
    (hash) => {
      expect(withSection(BACK, hash)).toBe(`${BACK}${hash}`);
      expect(returnPath(`${BACK}${hash}`)).toBe(`${BACK}${hash}`);
    },
  );

  it.each([
    [BACK, ""],
    [BACK, "#"],
    [BACK, "#snow"],
    [BACK, "#Avalanche"],
    [BACK, "#avalanche-more"],
    ["/areas", "#avalanche"],
    ["/areas?latitude=39.1&longitude=-107.6", "#discussion"],
    ["https://evil.example/forecast?x=1", "#avalanche"],
    [`${BACK}#discussion`, "#avalanche"],
    [`${BACK}#avalanche`, "#avalanche"],
  ])("GivenNothingToAdd_WhenCombining_ThenTheAddressIsUnchanged (%s %s)", (next, hash) => {
    expect(withSection(next, hash)).toBe(next);
  });

  it("GivenASectionThatWouldPassTheLimit_WhenCombining_ThenKeepsTheForecastWithoutIt", () => {
    const fits = `/forecast?a=${"1".repeat(512 - "/forecast?a=#avalanche".length)}`;
    expect(withSection(fits, "#avalanche")).toBe(`${fits}#avalanche`);
    expect(withSection(`${fits}1`, "#avalanche")).toBe(`${fits}1`);
  });

  it.each([
    "https://evil.example/forecast?x=1#avalanche",
    "//evil.example/forecast?x=1#discussion",
    "/sign-in#avalanche",
    "/forecast#avalanche",
  ])(
    "GivenAnotherSiteOrPageWithASection_WhenSigningIn_ThenOpensTheDashboard (%s)",
    async (next) => {
      const me: MeAnswer = { kind: "signed-in", email: "friend@example.com" };
      const result = await signInFlow("friend@example.com", deps(me), next);
      expect(result.location).toBe("/areas");
    },
  );

  it("GivenASection_WhenTheEmulatorTryFailsThenSucceeds_ThenItLandsOnTheSection", async () => {
    const next = `${BACK}#discussion`;
    const failed = await signInFlow("stranger@example.com", deps({ kind: "not-invited" }), next);
    const kept = new URL(failed.location, "http://medi.invalid").searchParams.get("next");
    expect(kept).toBe(next);
    const me: MeAnswer = { kind: "signed-in", email: "friend@example.com" };
    const result = await signInFlow("friend@example.com", deps(me), kept);
    expect(result.location).toBe(next);
  });

  /** Mounts the sign-in page in a browser whose address ends in `hash`, so its effects run. */
  async function mounted(hash: string, mode: SignInMode["kind"]) {
    const { container, root } = await mountOnFakeDom();
    vi.stubGlobal("location", { hash, protocol: "http:" });
    const render = (next: string | null) =>
      act(async () =>
        root.render(
          <SignInView
            me={{ kind: "signed-out" }}
            status={null}
            mode={mode}
            signIn="/x"
            signOut="/y"
            next={next}
          />,
        ),
      );
    const field = () =>
      container.all(
        (n) => n.nodeName === "input" && (n as { name?: string }).name === "next",
      )[0] as { value?: string } | undefined;
    return { render, value: () => field()?.value, unmount: () => act(async () => root.unmount()) };
  }

  it.each(["emulator", "google"] as const)(
    "GivenASectionInTheAddress_WhenThe%sFormLoads_ThenTheHiddenFieldCarriesIt",
    async (mode) => {
      const page = await mounted("#avalanche", mode);
      await page.render(BACK);
      expect(page.value()).toBe(`${BACK}#avalanche`);
      // After a failed try the server sends the section back, and the page's address has none.
      await page.render(`${BACK}#avalanche`);
      expect(page.value()).toBe(`${BACK}#avalanche`);
      await page.unmount();
    },
  );

  it("GivenNoReturnAddress_WhenTheFormLoadsWithASection_ThenThereIsNoHiddenField", async () => {
    const page = await mounted("#avalanche", "emulator");
    await page.render(null);
    expect(page.value()).toBeUndefined();
    await page.unmount();
  });
});

describe("local server rule (the API's config.IsLocal)", () => {
  it.each([
    [{ MEDI_APP_ENVIRONMENT: "local" }, true],
    [{ MEDI_APP_ENVIRONMENT: "local", K_SERVICE: "medi-web" }, false],
    [{ MEDI_APP_ENVIRONMENT: "production" }, false],
    [{}, false],
  ])("GivenTheEnvironment_WhenChecked_ThenLocalOnlyByTheApisRule (%j)", (env, local) => {
    expect(isLocalServer(env)).toBe(local);
  });

  it("GivenTheEmulatorHostOutsideLocal_WhenSigningIn_ThenTheEmulatorIsNeverUsed", () => {
    const host = { FIREBASE_AUTH_EMULATOR_HOST: "localhost:9099" };
    expect(emulatorHost({ ...host, MEDI_APP_ENVIRONMENT: "local" })).toBe("localhost:9099");
    expect(emulatorHost(host)).toBeUndefined();
    expect(
      emulatorHost({ ...host, MEDI_APP_ENVIRONMENT: "local", K_SERVICE: "medi-web" }),
    ).toBeUndefined();
  });
});
